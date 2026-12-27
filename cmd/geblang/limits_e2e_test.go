package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// runBounded runs bin under an address space ceiling and a deadline of the test's own, so a limit that fails cannot harm the machine.
func runBounded(t *testing.T, dir string, stdin *os.File, bin string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("needs ulimit")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	const wrapper = `ulimit -c 0; ulimit -v 6000000 2>/dev/null; exec "$0" "$@"`
	cmd := exec.CommandContext(ctx, "sh", append([]string{"-c", wrapper, bin}, args...)...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GOMEMLIMIT=") })
	if stdin != nil {
		cmd.Stdin = stdin
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exit *exec.ExitError
	if ctx.Err() != nil || err != nil && !errors.As(err, &exit) {
		t.Fatalf("%s %v: %v, context %v\n%.2000s", bin, args, err, ctx.Err(), errOut.String())
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

const spinProgram = "module app;\nexport func main(): void { while (true) {} }\n"

func TestLimitsCombineToTheLowestValue(t *testing.T) {
	isolatedBytecodeCache(t)
	const manifest = "name: app\nrestrict:\n  preset: pure\n  limits:\n    time: 400ms\n"
	const greet = "import io;\nio.println(\"hi\");\n"
	cases := []struct {
		name, manifest, program string
		flags                   []string
		want                    string
		code                    int
	}{
		{"manifest", manifest, spinProgram, nil, "geblang: time limit exceeded (400ms)\n", 120},
		{"flag cannot raise the manifest", manifest, spinProgram, []string{"--max-time", "1h"}, "geblang: time limit exceeded (400ms)\n", 120},
		{"flag lowers the manifest", manifest, spinProgram, []string{"--max-time=300ms"}, "geblang: time limit exceeded (300ms)\n", 120},
		{"lowest of two flags", "name: app\n", spinProgram, []string{"--max-time", "300ms", "--max-time", "1h"}, "geblang: time limit exceeded (300ms)\n", 120},
		{"other limits stay", manifest, "\"abc\".repeat(1025);\n", []string{"--max-value", "1K"}, "string.repeat: result exceeds 1 KiB\n", 1},
		{"all together, none reached", "name: app\n", greet, []string{"--max-time", "1m", "--max-cpu", "1m", "--max-memory", "512M", "--max-output", "3", "--max-tasks", "1", "--max-depth", "20", "--max-value", "1M"}, "hi\n", 0},

		{"zero", "name: app\n", greet, []string{"--max-time", "0s"}, "--max-time expects a duration such as 5s or 500ms, got \"0s\"\n", 2},
		{"negative", "name: app\n", greet, []string{"--max-cpu", "-1s"}, "--max-cpu expects a duration such as 5s or 500ms, got \"-1s\"\n", 2},
		{"no unit", "name: app\n", greet, []string{"--max-time", "5"}, "--max-time expects a duration such as 5s or 500ms, got \"5\"\n", 2},
		{"missing value", "name: app\n", greet, []string{"--max-memory="}, "--max-memory expects a size such as 64K, 128M or 1G, got \"\"\n", 2},
		{"bad size", "name: app\n", greet, []string{"--max-output", "10T"}, "--max-output expects a size such as 64K, 128M or 1G, got \"10T\"\n", 2},
		{"fraction", "name: app\n", greet, []string{"--max-tasks", "1.5"}, "--max-tasks expects a whole number above 0, got \"1.5\"\n", 2},
		{"depth above the engine's own", "name: app\n", greet, []string{"--max-depth", "10001"}, "--max-depth can be at most 10000, got \"10001\"\n", 2},
		{"value above the engine's own", "name: app\n", greet, []string{"--max-value", "2G"}, "--max-value can be at most 1G, got \"2G\"\n", 2},
		{"unknown limit", "name: app\n", greet, []string{"--max-threads", "2"}, "--max-threads", 1},
		{"bad manifest value", "name: app\nrestrict: {preset: pure, limits: {memory: lots}}\n", greet, nil, "restrict.limits.memory expects a size such as 64K, 128M or 1G, got \"lots\"\n", 2},
		{"unknown manifest limit", "name: app\nrestrict: {preset: pure, limits: {threads: 2}}\n", greet, nil, "unknown key restrict.limits.threads; the keys are time, cpu, memory, output, tasks, depth, value\n", 2},
		{"manifest limits not a mapping", "name: app\nrestrict: {preset: pure, limits: 5s}\n", greet, nil, "restrict.limits must be a mapping such as {time: 5s, memory: 128M}\n", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeProject(t, map[string]string{"geblang.yaml": c.manifest, "app.gb": c.program})
			for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
				stdout, stderr, code := runBounded(t, dir, nil, buildGeblangBinary(t, false), append(append([]string{"run", runtimeFlag}, c.flags...), "app.gb")...)

				if code != c.code || !strings.Contains(stdout+stderr, c.want) {
					t.Fatalf("%s: got %q (exit %d), want %q (exit %d)", runtimeFlag, stdout+stderr, code, c.want, c.code)
				}
			}
		})
	}
}

func TestLimitsApplyToEveryCommandThatRunsCode(t *testing.T) {
	isolatedBytecodeCache(t)
	const testFile = "import test;\nclass T extends test.Test {\n    @test\n    func spins(): void { while (true) {} }\n}\n"
	dir := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": spinProgram, "spin_test.gb": testFile, "input.txt": "while (true) {}\n"})
	bin := buildGeblangBinary(t, false)
	const line = "geblang: time limit exceeded (400ms)"
	cases := []struct {
		name, want string
		args       []string
		code       int
	}{
		{"script", line, []string{"--max-time", "400ms", "app.gb"}, 120},
		{"module", line, []string{"--max-time", "400ms", "-m", "app"}, 120},
		{"repl", line, []string{"repl", "--max-time", "400ms"}, 120},
		{"test", line + " in spin_test.gb", []string{"test", "--max-time", "400ms", "spin_test.gb"}, 120},
		{"check takes none", "geblang check does not run the program and takes no --max-* limits", []string{"check", "--max-time", "1s", "app.gb"}, 2},
		{"serve takes none", "geblang serve does not support limits", []string{"serve", "--max-time", "1s", "app.gb"}, 2},
		{"worker takes none", "worker: limits are not supported", []string{"worker", "--max-time", "1s", "--entry", "app"}, 2},
		{"native build takes none", "build --serve and build --native do not support restricted mode or limits", []string{"build", "--native", "--max-time", "1s", "--entry", "app", "--out", "x.bin", "."}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			input, err := os.Open(filepath.Join(dir, "input.txt"))
			if err != nil {
				t.Fatal(err)
			}
			defer input.Close()

			stdout, stderr, code := runBounded(t, dir, input, bin, c.args...)

			if code != c.code || !strings.Contains(stderr, c.want) {
				t.Fatalf("exit %d, want %d with %q\nstdout: %s\nstderr: %s", code, c.code, c.want, stdout, stderr)
			}
		})
	}
}

func TestParallelTestRunReportsTheLimitOfEachFile(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"geblang.yaml":    "name: app\n",
		"a_test.gb":       "import test;\nclass A extends test.Test {\n    @test\n    func fine(): void { this.assertTrue(true); }\n}\n",
		"b_test.gb":       "import test;\nclass B extends test.Test {\n    @test\n    func spins(): void { while (true) {} }\n}\n",
		"c_test.gb":       "import test;\nclass C extends test.Test {\n    @test\n    func fine(): void { this.assertTrue(true); }\n}\n",
		"d/flood_test.gb": "import io;\nimport test;\nclass D extends test.Test {\n    @test\n    func floods(): void { while (true) { io.println(\"noise\"); } }\n}\n",
	})
	bin := buildGeblangBinary(t, false)

	cpuOut, cpuErr, cpuCode := runBounded(t, dir, nil, bin, "test", "--jobs", "2", "--max-cpu", "1s", "a_test.gb", "b_test.gb", "c_test.gb")
	_, timeErr, timeCode := runBounded(t, dir, nil, bin, "test", "--jobs", "2", "--max-time", "1500ms", "a_test.gb", "b_test.gb", "c_test.gb")
	_, floodErr, floodCode := runBounded(t, dir, nil, bin, "test", "--jobs", "2", "--max-output", "4K", "a_test.gb", "d/flood_test.gb")

	if cpuCode != 121 || !strings.Contains(cpuErr, "b_test.gb: CPU time limit exceeded (1s)") || !strings.Contains(cpuOut, "passed=2") {
		t.Fatalf("CPU: exit %d\n%s\n%s", cpuCode, cpuOut, cpuErr)
	}
	if timeCode != 120 || !strings.Contains(timeErr, "time limit exceeded (1.5s)") {
		t.Fatalf("time: exit %d\n%s", timeCode, timeErr)
	}
	if floodCode != 123 || !strings.Contains(floodErr, "d/flood_test.gb: output limit exceeded (4K)") {
		t.Fatalf("output: exit %d\n%s", floodCode, floodErr)
	}
}

func TestLimitEndsProgramNobodyReads(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"app.gb": "import io;\nwhile (true) { io.println(\"noise\"); io.stderrWrite(\"noise\\n\"); }\n"})
	cmd := exec.Command(buildGeblangBinary(t, false), "--max-time", "300ms", "app.gb")
	cmd.Dir = dir
	// The pipes stay open and full, so every write in the program blocks.
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stdout.Close()
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() }).Stop()

	state, err := cmd.Process.Wait()

	if err != nil || state.ExitCode() != 120 {
		t.Fatalf("exit %d (%v), want 120", state.ExitCode(), err)
	}
}

func TestLimitEndsProgramWaitingForInput(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"app.gb": "import io;\nwhile (true) { try { io.stdinReadLine(); } catch (any e) {} }\n"})
	for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}

		_, stderr, code := runBounded(t, dir, read, buildGeblangBinary(t, false), runtimeFlag, "--max-time", "300ms", "app.gb")
		read.Close()
		write.Close()

		if code != 120 || stderr != "geblang: time limit exceeded (300ms)\n" {
			t.Fatalf("%s: exit %d, %q", runtimeFlag, code, stderr)
		}
	}
}

func TestKernelBacksUpLimitsOnLinux(t *testing.T) {
	if goruntime.GOOS != "linux" {
		t.Skip("reads /proc")
	}
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"app.gb": `import io;
for (line in io.readText("/proc/self/limits").split("\n")) {
    if (line.startsWith("Max cpu time") || line.startsWith("Max data size")) {
        io.println(line.contains("unlimited"));
    }
}
`})
	limitFlags := []string{"--max-cpu", "30s", "--max-memory", "64M"}
	cases := []struct {
		name  string
		flags []string
		want  string
	}{
		{"no limits", nil, "true\ntrue\n"},
		{"restricted", append([]string{"--restrict", "pure", "--grant", "fs"}, limitFlags...), "false\nfalse\n"},
		// A child process would inherit the memory ceiling, so a program that can start one gets none.
		{"may start processes", append([]string{"--restrict", "pure", "--grant", "fs", "--grant", "process"}, limitFlags...), "false\ntrue\n"},
		{"not restricted", limitFlags, "false\ntrue\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, code := runBounded(t, dir, nil, buildGeblangBinary(t, false), append(c.flags, "app.gb")...)

			if stdout != c.want || code != 0 {
				t.Fatalf("got %q (exit %d) %s, want %q", stdout, code, stderr, c.want)
			}
		})
	}
}

func TestBuiltBinaryKeepsItsLimits(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": spinProgram})
	bin := buildGeblangBinary(t, false)
	out := filepath.Join(dir, "app.bin")
	if stdout, stderr, code := runBounded(t, dir, nil, bin, "build", "--entry", "app", "--out", out, "--max-time", "400ms", "."); code != 0 {
		t.Fatalf("build: %s%s", stdout, stderr)
	}

	_, stderr, code := runBounded(t, dir, nil, out, "--max-time", "1h")

	if code != 120 || stderr != "geblang: time limit exceeded (400ms)\n" {
		t.Fatalf("exit %d, %q", code, stderr)
	}
}

func TestBuildRefusesRuntimeWithoutRestrictionOrLimits(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": spinProgram, "old-geblang": "a runtime from before restricted mode"})
	cases := []struct {
		name, want string
		flags      []string
	}{
		{"restrict", "does not support restricted mode", []string{"--restrict", "pure"}},
		{"limits", "does not support limits", []string{"--max-time", "5s"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args := append([]string{"build", "--runtime", filepath.Join(dir, "old-geblang"), "--entry", "app", "--out", filepath.Join(dir, "app.bin")}, c.flags...)

			out, code := runCLI(t, dir, nil, append(args, ".")...)

			_, statErr := os.Stat(filepath.Join(dir, "app.bin"))
			if code != 1 || !strings.Contains(out, c.want) || !os.IsNotExist(statErr) {
				t.Fatalf("exit %d, output %q, binary written: %v", code, out, statErr == nil)
			}
		})
	}
}

func TestTaskLimitCountsBodiesThatAreRunning(t *testing.T) {
	isolatedBytecodeCache(t)
	const prelude = `import async;
import async.channel as ch;
import async.tasks as tasks;
import io;
import helper;
let gate = ch.Channel<int>(8);
func pass(any next): any { return next; }
class Base { async func hold(): int { return gate.recv(); } }
class Sub extends Base {}
async func hold(): int { return gate.recv(); }
@pass
async func decorated(): int { return gate.recv(); }
func outcome(any task): string {
    try { return "ran ${await task}"; } catch (RuntimeError e) { return "${e instanceof LimitError} ${e.message}"; }
}
`
	const refused = "true task limit reached (2)\n"
	cases := []struct{ name, body, want string }{
		{"function", "let a = hold(); let b = hold(); io.println(outcome(hold())); gate.send(1); gate.send(2); await a; await b; gate.send(3); io.println(outcome(hold()));", refused + "ran 3\n"},
		{"inherited method", "let a = Sub().hold(); let b = Sub().hold(); io.println(outcome(Sub().hold()));", refused},
		{"decorated", "let a = decorated(); let b = decorated(); io.println(outcome(decorated()));", refused},
		{"async.run", "let a = hold(); let b = hold(); io.println(outcome(async.run(func(): int { return 1; })));", refused},
		{"another module", "let a = helper.hold(gate); let b = helper.hold(gate); io.println(outcome(helper.hold(gate)));", refused},
		{"async.sleep is no body", "let s = [async.sleep(1), async.sleep(1), async.sleep(1)]; await async.all(s); gate.send(4); io.println(outcome(hold()));", "ran 4\n"},
		{"cancelled but still running", "let g = ch.Channel<int>(0); async func deaf(): void { while (true) {} } let a = deaf(); let b = deaf(); async.cancel(a); async.cancel(b); io.println(outcome(hold()));", refused},
		{"one after another", "for (i in 1..50) { gate.send(i); await hold(); } io.println(\"fifty\");", "fifty\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeProject(t, map[string]string{
				"app.gb":    "module app;\n" + prelude + "export func main(): void { " + c.body + " sys.exit(0); }\nimport sys;\n",
				"helper.gb": "module helper;\nexport async func hold(any gate): int { return gate.recv(); }\n",
			})
			for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
				stdout, stderr, code := runBounded(t, dir, nil, buildGeblangBinary(t, false), runtimeFlag, "--max-tasks", "2", "--max-time", "30s", "app.gb")

				if stdout != c.want || code != 0 {
					t.Fatalf("%s: got %q (exit %d) %s, want %q", runtimeFlag, stdout, code, stderr, c.want)
				}
			}
		})
	}
}
