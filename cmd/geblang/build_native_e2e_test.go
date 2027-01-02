package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// nativeBuildEnv keeps Go from downloading anything.
func nativeBuildEnv() []string {
	return append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
}

// TestBuildNativeMatchesInterpreter compares a native program with the bundled build of the same source.
func TestBuildNativeMatchesInterpreter(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	bin := geblangWithSource(t)

	dir := t.TempDir()
	src := `import io;

class Counter {
    int value;

    func Counter(int start) {
        this.value = start;
    }

    func bump(int amount): int {
        this.value = this.value + amount;
        return this.value;
    }
}

export func main(): int {
    let c = Counter(10);
    let nums = [1, 2, 3, 4];
    let total = 0;
    for (n in nums) {
        total = total + n;
    }
    io.println("total: " + (total as string));
    io.println("bumped: " + (c.bump(total) as string));
    let info = {"name": "geb", "n": 3};
    io.println(info);
    return 0;
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.gb"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	bundleOut := filepath.Join(dir, "bundle")
	bundleBuild := exec.Command(bin, "build", "--entry", "main", "--out", bundleOut, ".")
	bundleBuild.Dir = dir
	if combined, err := bundleBuild.CombinedOutput(); err != nil {
		t.Fatalf("bundle build failed: %v\n%s", err, combined)
	}
	wantOut, err := exec.Command(bundleOut).Output()
	if err != nil {
		t.Fatalf("run bundle binary: %v", err)
	}

	out := filepath.Join(dir, "app")
	build := exec.Command(bin, "build", "--native", "--entry", "main", "--out", out, ".")
	build.Dir = dir
	build.Env = nativeBuildEnv()
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("native build failed: %v\n%s", err, combined)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("native build produced no binary: %v", err)
	}

	run := exec.Command(out)
	run.Dir = t.TempDir() // clean cwd: no source tree, no module
	gotOut, err := run.Output()
	if err != nil {
		t.Fatalf("run native binary: %v", err)
	}
	if string(gotOut) != string(wantOut) {
		t.Fatalf("native output != bundle\n--- want ---\n%q\n--- got ---\n%q", wantOut, gotOut)
	}
}

// writeEntryPkg writes a single-module package with the given entry source and
// returns the package dir. The module is named "app".
func writeEntryPkg(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "geblang.yaml"), []byte("name: app\nsource: src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "app.gb"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func cmdExitCode(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	return -1
}

// TestBuildRequiresExportedMain asserts the unified entry convention: an entry
// module without an exported main is a build error on BOTH the bundle and the
// --native path, exits non-zero, names the expected signature, and writes no
// output binary.
func TestBuildRequiresExportedMain(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build e2e in -short mode")
	}
	bin := geblangWithSource(t)

	src := `module app;
import io;
io.println("top level only, no exported main");
`
	for _, native := range []bool{false, true} {
		name := "bundle"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			dir := writeEntryPkg(t, src)
			out := filepath.Join(dir, "outbin", "app")
			var a []string
			if native {
				a = []string{"build", "--native", "--entry", "app", "--out", out, "."}
			} else {
				a = []string{"build", "--entry", "app", "--out", out, "."}
			}
			cmd := exec.Command(bin, a...)
			cmd.Dir = dir
			cmd.Env = nativeBuildEnv()
			combined, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("expected non-zero exit on missing main, got success\n%s", combined)
			}
			msg := string(combined)
			for _, want := range []string{
				`entry module "app" does not export a main function`,
				"export func main(list<string> args)",
			} {
				if !strings.Contains(msg, want) {
					t.Errorf("error output missing %q\noutput: %s", want, msg)
				}
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Errorf("missing-main build should produce no binary, but %s exists", out)
			}
		})
	}
}

// TestBuildEntryMainArgsAndExitCode proves the args-taking, int-returning entry
// main builds and runs on both the bundle and native paths, receives the
// process args, and surfaces its int return as the exit code.
func TestBuildEntryMainArgsAndExitCode(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build e2e in -short mode")
	}
	bin := geblangWithSource(t)

	src := `module app;
import io;
export func main(list<string> args): int {
    io.println("argc=" + (args.length() as string));
    if (args.length() > 0) {
        io.println("arg0=" + args[0]);
    }
    return 7;
}
`
	for _, native := range []bool{false, true} {
		name := "bundle"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			dir := writeEntryPkg(t, src)
			out := filepath.Join(dir, "outbin", "app")
			var a []string
			if native {
				a = []string{"build", "--native", "--entry", "app", "--out", out, "."}
			} else {
				a = []string{"build", "--entry", "app", "--out", out, "."}
			}
			build := exec.Command(bin, a...)
			build.Dir = dir
			build.Env = nativeBuildEnv()
			if combined, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build failed: %v\n%s", err, combined)
			}
			run := exec.Command(out, "hello", "world")
			run.Dir = t.TempDir()
			combined, err := run.CombinedOutput()
			if code := cmdExitCode(err); code != 7 {
				t.Fatalf("exit code = %d, want 7\noutput: %s", code, combined)
			}
			got := string(combined)
			for _, want := range []string{"argc=2", "arg0=hello"} {
				if !strings.Contains(got, want) {
					t.Errorf("output missing %q\noutput: %s", want, got)
				}
			}
		})
	}
}

// TestBuildEntryMainZeroArg proves a zero-parameter exported main builds and
// runs on both paths (the launcher calls main() with no args).
func TestBuildEntryMainZeroArg(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping build e2e in -short mode")
	}
	bin := geblangWithSource(t)

	src := `module app;
import io;
export func main() {
    io.println("zero-arg main ran");
}
`
	for _, native := range []bool{false, true} {
		name := "bundle"
		if native {
			name = "native"
		}
		t.Run(name, func(t *testing.T) {
			dir := writeEntryPkg(t, src)
			out := filepath.Join(dir, "outbin", "app")
			var a []string
			if native {
				a = []string{"build", "--native", "--entry", "app", "--out", out, "."}
			} else {
				a = []string{"build", "--entry", "app", "--out", out, "."}
			}
			build := exec.Command(bin, a...)
			build.Dir = dir
			build.Env = nativeBuildEnv()
			if combined, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build failed: %v\n%s", err, combined)
			}
			run := exec.Command(out)
			run.Dir = t.TempDir()
			combined, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("run failed: %v\n%s", err, combined)
			}
			if !strings.Contains(string(combined), "zero-arg main ran") {
				t.Errorf("output missing zero-arg main marker\noutput: %s", combined)
			}
		})
	}
}
