package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// hostileProgram is one file in testdata/hostile; its first lines give the limits it runs under and the exit code and text it must end with, on the evaluator too if they differ there.
type hostileProgram struct {
	name, source string
	flags        []string
	vm, eval     hostileEnd
}

type hostileEnd struct {
	code int
	text string
}

var hostileHeader = regexp.MustCompile(`^# limits: (.+)\n# want: (\d+) (.+)\n(?:# evaluator: (\d+) (.+)\n)?`)

func hostilePrograms(t *testing.T) []hostileProgram {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "hostile", "*.gb"))
	if err != nil || len(files) < 50 {
		t.Fatalf("found %d hostile programs: %v", len(files), err)
	}
	var programs []hostileProgram
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		header := hostileHeader.FindStringSubmatch(string(data))
		if header == nil {
			t.Fatalf("%s has no limits and want lines", file)
		}
		program := hostileProgram{name: strings.TrimSuffix(filepath.Base(file), ".gb"), source: string(data), flags: strings.Fields(header[1])}
		program.vm.code, _ = strconv.Atoi(header[2])
		program.vm.text = header[3]
		program.eval = program.vm
		if header[4] != "" {
			program.eval.code, _ = strconv.Atoi(header[4])
			program.eval.text = header[5]
		}
		programs = append(programs, program)
	}
	return programs
}

// fault says how a run broke its required outcome, or "".
func (p hostileEnd) fault(stdout, stderr string, code int) string {
	output := stdout + stderr
	for _, mark := range []string{"goroutine ", "fatal error", "internal error", "panic:"} {
		if strings.Contains(output, mark) {
			return fmt.Sprintf("the engine crashed (%q, exit %d)", mark, code)
		}
	}
	if code != p.code || !strings.Contains(output, p.text) {
		return fmt.Sprintf("exit %d, want %d with %q", code, p.code, p.text)
	}
	if code >= 120 && stderr != "geblang: "+p.text+"\n" && !strings.HasSuffix(stderr, "\ngeblang: "+p.text+"\n") {
		return "the limit's line is not alone and last on standard error"
	}
	return ""
}

func TestHostileProgramsEndAsRequiredOnBothRuntimes(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	slots := make(chan struct{}, 3)
	for _, program := range hostilePrograms(t) {
		for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
			want := program.vm
			if runtimeFlag == "--disable-vm" {
				want = program.eval
			}
			t.Run(program.name+runtimeFlag, func(t *testing.T) {
				t.Parallel()
				slots <- struct{}{}
				defer func() { <-slots }()
				dir := writeProject(t, map[string]string{program.name + ".gb": program.source})
				args := append([]string{"run", runtimeFlag, "--restrict", "pure"}, program.flags...)

				stdout, stderr, code := runBounded(t, dir, nil, bin, append(args, program.name+".gb")...)

				if fault := want.fault(stdout, stderr, code); fault != "" {
					t.Fatalf("%s\nstdout: %.500s\nstderr: %.1500s", fault, stdout, stderr)
				}
			})
		}
	}
}

func TestHostileProgramsEndAsRequiredInBuiltBinaries(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	byFlags := map[string][]hostileProgram{}
	for _, program := range hostilePrograms(t) {
		key := strings.Join(program.flags, " ")
		byFlags[key] = append(byFlags[key], program)
	}
	for flags, programs := range byFlags {
		t.Run(flags, func(t *testing.T) {
			// One binary holds every program that shares these limits; its argument picks one.
			files := map[string]string{"geblang.yaml": "name: hostile\n"}
			var imports, cases strings.Builder
			for _, program := range programs {
				files[program.name+".gb"] = program.source
				fmt.Fprintf(&imports, "import %s;\n", program.name)
				fmt.Fprintf(&cases, "    if (args[0] == %q) { %s.main(); }\n", program.name, program.name)
			}
			files["app.gb"] = "module app;\n" + imports.String() + "export func main(list<string> args): void {\n" + cases.String() + "}\n"
			dir := writeProject(t, files)
			out := filepath.Join(dir, "app.bin")
			args := append([]string{"build", "--entry", "app", "--out", out, "--restrict", "pure"}, strings.Fields(flags)...)
			if stdout, stderr, code := runBounded(t, dir, nil, bin, append(args, ".")...); code != 0 {
				t.Fatalf("build: %s%s", stdout, stderr)
			}
			for _, program := range programs {
				stdout, stderr, code := runBounded(t, dir, nil, out, program.name)

				if fault := program.vm.fault(stdout, stderr, code); fault != "" {
					t.Fatalf("%s: %s\nstdout: %.500s\nstderr: %.1500s", program.name, fault, stdout, stderr)
				}
			}
			_ = os.Remove(out)
		})
	}
}
