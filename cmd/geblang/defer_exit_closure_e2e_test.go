package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/tmpenv"
)

const deferExitClosureProgram = `module main;
import io;
import sys;
import deferdonor;

class C { func stop(int code): void { io.println("stop"); sys.exit(code); } }
func closure(): void { let g = func(): void { io.println("g"); sys.exit(61); }; defer g(); io.println("body"); }
func bound(): void { let m = C().stop; defer m(62); io.println("body"); }
func imported(): void { let g = deferdonor.bail; defer g(63); io.println("body"); }
func twice(): void { defer (func(): void { sys.exit(64); })(); defer (func(): void { sys.exit(65); })(); sys.exit(60); }

export func main(list<string> args): int {
    defer io.println("main defer");
    match (args[0]) {
        case "closure" => closure();
        case "bound" => bound();
        case "imported" => imported();
        case "twice" => twice();
        default => io.println("unknown");
    }
    io.println("continued");
    return 0;
}
`

const deferExitClosureDonor = `module deferdonor;
import io;
import sys;
export func bail(int code): void { io.println("bail"); sys.exit(code); }
`

// exitLanes runs one case on the VM, the cached VM, the evaluator and a built binary, expecting the same exit and output.
func exitLanes(t *testing.T, bin, dir, app, mainFile string, args []string, want int, wantOut string) {
	t.Helper()
	tmp := t.TempDir()
	lanes := map[string][]string{
		"vm":        append([]string{bin, "run", mainFile}, args...),
		"vm cached": append([]string{bin, "run", mainFile}, args...),
		"evaluator": append([]string{bin, "run", "--disable-vm", mainFile}, args...),
		"built":     append([]string{app}, args...),
	}
	for _, lane := range []string{"vm", "vm cached", "evaluator", "built"} {
		cmdArgs := lanes[lane]
		cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
		cmd.Dir = dir
		cmd.Env = tmpenv.With(os.Environ(), tmp)
		out, err := cmd.CombinedOutput()
		code := 0
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatalf("%v %s: %v", args, lane, err)
		}
		if code != want || strings.TrimSpace(string(out)) != wantOut {
			t.Errorf("%v %s: exit %d, want %d; output %q, want %q", args, lane, code, want, out, wantOut)
		}
	}
}

// buildExitApp writes main.gb plus extra files into a fresh dir and builds it.
func buildExitApp(t *testing.T, bin, program string, extra map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"main.gb": program}
	for name, body := range extra {
		files[name] = body
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(dir, "app")
	if built, err := exec.Command(bin, "build", "--entry", "main", "--out", app, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	return dir, app
}

func TestDeferredClosureExitEndsProgram(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, app := buildExitApp(t, bin, deferExitClosureProgram, map[string]string{"deferdonor.gb": deferExitClosureDonor})
	mainFile := filepath.Join(dir, "main.gb")
	cases := []struct {
		name, out string
		code      int
	}{
		{"closure", "body\ng\nmain defer", 61},
		{"bound", "body\nstop\nmain defer", 62},
		{"imported", "body\nbail\nmain defer", 63},
		{"twice", "main defer", 64},
	}
	for _, c := range cases {
		exitLanes(t, bin, dir, app, mainFile, []string{c.name}, c.code, c.out)
	}
}
