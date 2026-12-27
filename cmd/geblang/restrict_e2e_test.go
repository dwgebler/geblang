package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runCLI runs the shared geblang binary in dir and returns its combined output and exit code.
func runCLI(t *testing.T, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	return runBinary(t, buildGeblangBinary(t, false), dir, env, args...)
}

func runBinary(t *testing.T, bin, dir string, env []string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatalf("run %s %v: %v", bin, args, err)
	}
	return string(out), cmd.ProcessState.ExitCode()
}

const restrictRoutesProgram = `module app;
import io;
import sys;
import path as p;
import async;
import helper;
import reflect;
from io import readText as rt;

func report(callable body): void {
    try { body(); io.println("NOT DENIED"); }
    catch (PermissionError e) { io.println(e.message); }
}

class Holder { callable f; func Holder(callable f) { this.f = f; } }

func apply(callable f): any { return f("secret.txt"); }

func opener(callable target, callable f): callable {
    return func(): any { return f("secret.txt"); };
}

@opener(func(string name): any { return io.readText(name); })
func decorated(): any { return "body"; }

async func inTask(): any { return io.readText("secret.txt"); }

let held = io.readText;
let items = [io.readText];
let table = {"f": io.readText};
let holder = Holder(io.readText);

export func main(): void {
    report(func(): void { io.readText("secret.txt"); });
    report(func(): void { p.abs("secret.txt"); });
    report(func(): void { rt("secret.txt"); });
    report(func(): void { held("secret.txt"); });
    report(func(): void { items[0]("secret.txt"); });
    report(func(): void { table["f"]("secret.txt"); });
    report(func(): void { let f = holder.f; f("secret.txt"); });
    report(func(): void { apply(io.readText); });
    report(func(): void { ["secret.txt"].map(io.readText); });
    report(func(): void { decorated(); });
    report(func(): void { await inTask(); });
    report(func(): void { await async.run(func(): any { return io.readText("secret.txt"); }); });
    report(func(): void { import io as other; other.readText("secret.txt"); });
    report(func(): void { helper.read(); });
    report(func(): void { let f = reflect.function("io.readText"); f("secret.txt"); });
    report(func(): void { let args = ["secret.txt"]; io.readText(...args); });
    report(func(): void { defer io.readText("secret.txt"); });
    report(func(): void { sys.getenv("HOME"); });
    report(func(): void { sys.run("id", []); });
    report(func(): void { import http; });
    report(func(): void { from http import Client; });
    report(func(): void { import db as store; });
    report(func(): void { import badmodule; });
    io.println(sys.restricted());
    io.println("${p.join("a", "b")} ${helper.twice(21)}");
}
`

const restrictHelperModule = `module helper;
import io;
export func read(): string { return io.readText("secret.txt"); }
export func twice(int n): int { return n * 2; }
`

const restrictBadModule = `module badmodule;
import io;
let content = io.readText("secret.txt");
export func get(): string { return content; }
`

func restrictRoutesProject(t *testing.T) string {
	return writeProject(t, map[string]string{
		"app.gb":       restrictRoutesProgram,
		"helper.gb":    restrictHelperModule,
		"badmodule.gb": restrictBadModule,
		"secret.txt":   "TOP SECRET",
	})
}

const denialSuffix = " is not available in restricted mode (pure)\n"

func restrictRoutesWant() string {
	read := "io.readText" + denialSuffix
	return read + "path.abs" + denialSuffix + strings.Repeat(read, 15) +
		"sys.getenv" + denialSuffix + "sys.run" + denialSuffix +
		`module "http"` + denialSuffix + `module "http"` + denialSuffix + `module "db"` + denialSuffix +
		read + "true\na/b 42\n"
}

func TestRestrictDeniesEveryRouteOnBothRuntimes(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := restrictRoutesProject(t)
	want := restrictRoutesWant()

	// The unrestricted run in between must not leave a cached program the restricted runs pick up.
	first, _ := runCLI(t, dir, nil, "run", "--restrict", "pure", "app.gb")
	open, _ := runCLI(t, dir, nil, "run", "app.gb")
	second, _ := runCLI(t, dir, nil, "run", "--restrict", "pure", "app.gb")
	eval, _ := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "app.gb")

	if first != want {
		t.Fatalf("VM output:\n%s\nwant:\n%s", first, want)
	}
	if second != want {
		t.Fatalf("VM output after a cached unrestricted run:\n%s\nwant:\n%s", second, want)
	}
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
	if strings.Contains(open, "restricted mode") || !strings.Contains(open, "false\na/b 42\n") {
		t.Fatalf("the program changed without the flag:\n%s", open)
	}
}

func TestRestrictDeniesInBuiltBinary(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"geblang.yaml": "name: app\n",
		"app.gb":       restrictRoutesProgram,
		"helper.gb":    restrictHelperModule,
		"badmodule.gb": restrictBadModule,
		"secret.txt":   "TOP SECRET",
	})
	out := filepath.Join(dir, "app.bin")
	if msg, code := runCLI(t, dir, nil, "build", "--entry", "app", "--out", out, "--restrict", "pure", "."); code != 0 {
		t.Fatalf("build: %s", msg)
	}

	first, _ := runBinary(t, out, dir, nil)
	second, _ := runBinary(t, out, dir, nil)

	if want := restrictRoutesWant(); first != want || second != want {
		t.Fatalf("built binary:\n%s\nsecond run:\n%s\nwant:\n%s", first, second, want)
	}
}

func TestBuiltBinaryPolicyCanOnlyBeTightened(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"geblang.yaml": "name: app\npermissions:\n  processControl: true\n",
		"app.gb": `module app;
import io;
import sys;
export func main(): void {
    try { sys.getenv("HOME"); io.print("env "); } catch (PermissionError e) { io.print("no-env "); }
    try { io.exists("x"); io.print("fs "); } catch (PermissionError e) { io.print("no-fs "); }
    io.println(sys.restricted());
}
`,
	})
	build := func(name string, flags ...string) string {
		out := filepath.Join(dir, name)
		if msg, code := runCLI(t, dir, nil, append([]string{"build", "--entry", "app", "--out", out}, append(flags, ".")...)...); code != 0 {
			t.Fatalf("build %s: %s", name, msg)
		}
		return out
	}
	open, granted := build("open.bin"), build("granted.bin", "--restrict", "pure", "--grant", "env")
	// A manifest beside the binary, or one that travels with the code, is not consulted.
	writePermFile(t, filepath.Join(dir, "geblang.yaml"), "name: app\nrestrict:\n  preset: pure\n")

	cases := []struct {
		name, bin string
		env       []string
		want      string
		code      int
	}{
		{"open", open, nil, "env fs false\n", 0},
		{"open tightened", open, []string{"GEBLANG_RESTRICT=pure"}, "no-env no-fs true\n", 0},
		{"granted", granted, nil, "env no-fs true\n", 0},
		{"granted tightened", granted, []string{"GEBLANG_RESTRICT=pure"}, "no-env no-fs true\n", 0},
		{"granted, unknown preset", granted, []string{"GEBLANG_RESTRICT=none"}, "geblang: GEBLANG_RESTRICT: unknown restrict preset \"none\" (available: pure)\n", 2},
		{"granted, empty preset", granted, []string{"GEBLANG_RESTRICT="}, "geblang: GEBLANG_RESTRICT: unknown restrict preset \"\" (available: pure)\n", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, code := runBinary(t, c.bin, dir, c.env)
			if !strings.HasSuffix(out, c.want) || code != c.code {
				t.Fatalf("got %q (exit %d), want %q (exit %d)", out, code, c.want, c.code)
			}
		})
	}
}

func TestRestrictPolicyCombination(t *testing.T) {
	isolatedBytecodeCache(t)
	program := `import io;
import sys;
try { sys.getenv("HOME"); io.print("env "); } catch (PermissionError e) { io.print("no-env "); }
try { io.exists("x"); io.print("fs "); } catch (PermissionError e) { io.print("no-fs "); }
io.println(sys.restricted());
`
	const open, pure, env = "env fs false\n", "no-env no-fs true\n", "env no-fs true\n"
	const restrictYAML = "name: app\nrestrict:\n  preset: pure\n"
	cases := []struct {
		name     string
		manifest string
		env      []string
		flags    []string
		want     string
		code     int
	}{
		{"nothing asked", "name: app\n", nil, nil, open, 0},
		{"flag", "name: app\n", nil, []string{"--restrict", "pure"}, pure, 0},
		{"flag with equals", "name: app\n", nil, []string{"--restrict=pure", "--grant=env"}, env, 0},
		{"two grants", "name: app\n", nil, []string{"--restrict", "pure", "--grant", "env", "--grant", "fs"}, "env fs true\n", 0},
		{"manifest", restrictYAML, nil, nil, pure, 0},
		{"manifest takes grants back", restrictYAML, nil, []string{"--restrict", "pure", "--grant", "env"}, pure, 0},
		{"environment", "name: app\n", []string{"GEBLANG_RESTRICT=pure"}, nil, pure, 0},
		{"environment takes grants back", "name: app\n", []string{"GEBLANG_RESTRICT=pure"}, []string{"--restrict", "pure", "--grant", "env"}, pure, 0},
		{"json manifest syntax", `{"name": "app", "restrict": {"preset": "pure"}}`, nil, nil, pure, 0},

		{"unknown preset flag", "name: app\n", nil, []string{"--restrict", "strict"}, "unknown restrict preset \"strict\" (available: pure)\n", 2},
		{"unknown group", "name: app\n", nil, []string{"--restrict", "pure", "--grant", "tasks"}, "unknown restrict group \"tasks\" (available: env, fs, host-info, net, process, stdin)\n", 2},
		{"grant alone", "name: app\n", nil, []string{"--grant", "env"}, "--grant needs --restrict\n", 2},
		{"grant alone with a manifest", restrictYAML, nil, []string{"--grant", "env"}, "--grant needs --restrict\n", 2},
		{"missing preset", "name: app\n", nil, []string{"--restrict", "--grant"}, "--restrict expects a preset (pure)\n", 2},
		{"unknown preset environment", "name: app\n", []string{"GEBLANG_RESTRICT=off"}, nil, "GEBLANG_RESTRICT: unknown restrict preset \"off\" (available: pure)\n", 2},
		{"empty environment", "name: app\n", []string{"GEBLANG_RESTRICT="}, []string{"--restrict", "pure"}, "GEBLANG_RESTRICT: unknown restrict preset \"\" (available: pure)\n", 2},
		{"unknown preset manifest", "name: app\nrestrict:\n  preset: none\n", nil, nil, "restrict.preset: unknown restrict preset \"none\" (available: pure)\n", 2},
		{"manifest without preset", "name: app\nrestrict: {}\n", nil, nil, "restrict.preset: unknown restrict preset \"\" (available: pure)\n", 2},
		{"empty manifest block", "name: app\nrestrict:\n", nil, nil, "restrict must be a mapping such as {preset: pure}\n", 2},
		{"scalar manifest block", "name: app\nrestrict: pure\n", nil, nil, "restrict must be a mapping such as {preset: pure}\n", 2},
		{"manifest limits", restrictYAML + "  limits:\n    time: 1m\n", nil, nil, pure, 0},
		{"manifest grant", restrictYAML + "  grant: [env]\n", nil, nil, "restrict.grant is not allowed in a manifest; grants are given with --grant on the command line\n", 2},
		{"manifest unknown key", restrictYAML + "  mode: off\n", nil, nil, "unknown key restrict.mode; the keys are preset and limits\n", 2},
		{"allow flag", "name: app\n", nil, []string{"--restrict", "pure", "--allow-onnx"}, "--allow-onnx cannot be used with --restrict\n", 2},
		{"allow flag first", "name: app\n", nil, []string{"--allow-ffi", "*", "--restrict", "pure"}, "--allow-ffi cannot be used with --restrict\n", 2},
		{"allow flag against the environment", "name: app\n", []string{"GEBLANG_RESTRICT=pure"}, []string{"--allow-process-control"}, "--allow-process-control cannot be used in restricted mode, which GEBLANG_RESTRICT asks for\n", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := writeProject(t, map[string]string{"geblang.yaml": c.manifest, "main.gb": program})
			for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
				args := append([]string{"run", runtimeFlag}, append(c.flags, "main.gb")...)
				out, code := runCLI(t, dir, c.env, args...)
				if !strings.HasSuffix(out, c.want) || code != c.code {
					t.Fatalf("%s: got %q (exit %d), want %q (exit %d)", runtimeFlag, out, code, c.want, c.code)
				}
				if c.code != 0 && strings.Contains(out, "env ") && strings.Contains(out, "fs ") && !strings.Contains(out, "available:") {
					t.Fatalf("the program ran: %q", out)
				}
			}
		})
	}
}

func TestUntrustedManifestStillRestricts(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"real.yaml": "name: app\npermissions:\n  processControl: true\nrestrict:\n  preset: pure\n",
		"main.gb":   "import io;\nimport sys;\nio.println(sys.restricted());\n",
	})
	// A manifest that is a symbolic link has its permissions ignored.
	if err := os.Symlink("real.yaml", filepath.Join(dir, "geblang.yaml")); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}

	out, code := runCLI(t, dir, nil, "main.gb")

	if code != 0 || !strings.HasSuffix(out, "true\n") {
		t.Fatalf("got %q (exit %d)", out, code)
	}
	if strings.Count(out, "warning: ignoring the permissions block of ") != 1 || !strings.Contains(out, "restricted mode is on") {
		t.Fatalf("want one permissions warning, got %q", out)
	}
}

func TestBrokenManifestThatAsksForRestrictionStopsTheRun(t *testing.T) {
	isolatedBytecodeCache(t)
	program := "import io;\nio.println(\"ran\");\n"
	asks := writeProject(t, map[string]string{"geblang.yaml": "name: [x\nrestrict:\n  preset: pure\n", "main.gb": program})
	silent := writeProject(t, map[string]string{"geblang.yaml": "name: [x\n", "main.gb": program})

	asksOut, asksCode := runCLI(t, asks, nil, "main.gb")
	silentOut, silentCode := runCLI(t, silent, nil, "main.gb")

	if asksCode != 2 || strings.Contains(asksOut, "ran\n") {
		t.Fatalf("a broken manifest with a restrict block ran the program: %q (exit %d)", asksOut, asksCode)
	}
	if silentCode != 0 || silentOut != "ran\n" {
		t.Fatalf("a broken manifest without one changed behaviour: %q (exit %d)", silentOut, silentCode)
	}
}

func TestRestrictAppliesToEveryCommandThatRunsCode(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"app.gb":       "module app;\nimport io;\nimport sys;\nexport func main(): void { io.println(sys.restricted()); sys.getenv(\"HOME\"); }\n",
		"serveme.gb":   "import http;\nexport func handle(http.Request r): http.Response { return http.Response(200); }\n",
		"plain.gb":     "import io;\nio.println(1);\n",
		"some_test.gb": "import test;\nimport sys;\nclass T extends test.Test {\n    @test\n    func denied(): void {\n        this.assertTrue(sys.restricted());\n        this.assertThrows(func(): void { sys.getenv(\"HOME\"); });\n        this.assertThrows(func(): void { test.mock(\"sys\", {\"getenv\": func(string n): string { return n; }}); });\n        test.mock(\"sys\", {\"arch\": func(): string { return \"mocked\"; }});\n        this.assertEquals(\"mocked\", sys.arch());\n    }\n}\n",
	})
	pure := []string{"GEBLANG_RESTRICT=pure"}
	const denied = "sys.getenv is not available in restricted mode (pure)"
	cases := []struct {
		name string
		env  []string
		args []string
		want string
		code int
	}{
		{"module flag", nil, []string{"--restrict", "pure", "-m", "app"}, denied, 1},
		{"module environment", pure, []string{"-m", "app"}, denied, 1},
		{"test", nil, []string{"test", "--restrict", "pure", "some_test.gb"}, "failed=0 passed=1", 0},
		{"test evaluator", nil, []string{"test", "--runtime", "evaluator", "--restrict", "pure", "some_test.gb"}, "failed=0 passed=1", 0},
		{"test workers", nil, []string{"test", "--jobs", "2", "--restrict", "pure", "some_test.gb"}, "failed=0 passed=1", 0},
		{"test environment", pure, []string{"test", "--jobs", "2", "some_test.gb"}, "failed=0 passed=1", 0},
		{"test with allow flag", nil, []string{"test", "--restrict", "pure", "--allow-browser", "some_test.gb"}, "--allow-browser cannot be used with --restrict", 2},
		{"serve flag", nil, []string{"serve", "--restrict", "pure", "serveme.gb"}, "geblang serve does not support restricted mode", 2},
		{"serve flag with equals", nil, []string{"serve", "--restrict=pure", "serveme.gb"}, "geblang serve does not support restricted mode", 2},
		{"serve environment", pure, []string{"serve", "serveme.gb"}, "geblang serve does not support restricted mode, which GEBLANG_RESTRICT asks for", 2},
		{"serve folder environment", pure, []string{"serve", "."}, "geblang serve does not support restricted mode", 2},
		{"worker flag", nil, []string{"worker", "--entry", "app", "--restrict", "pure"}, "worker: restricted mode is not supported", 2},
		{"worker environment", pure, []string{"worker", "--entry", "app"}, "worker does not support restricted mode", 2},
		{"build native", nil, []string{"build", "--entry", "app", "--out", "x.bin", "--native", "--restrict", "pure", "."}, "do not support restricted mode", 2},
		{"build serve environment", pure, []string{"build", "--entry", "serveme", "--serve", "--out", "x.bin", "."}, "do not support restricted mode", 2},
		{"check", nil, []string{"check", "--restrict", "pure", "app.gb"}, "error[restricted]: " + denied, 1},
		{"check environment", pure, []string{"check", "app.gb"}, "error[restricted]: " + denied, 1},
		{"check test file", nil, []string{"check", "--restrict", "pure", "some_test.gb"}, "sys.getenv is not available", 1},
		{"check without", nil, []string{"check", "app.gb"}, "checked 1 file(s)", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, code := runCLI(t, dir, c.env, c.args...)
			if !strings.Contains(out, c.want) || code != c.code {
				t.Fatalf("got %q (exit %d), want %q (exit %d)", out, code, c.want, c.code)
			}
			if c.name == "check test file" && strings.Contains(out, `module "test"`) {
				t.Fatalf("a test file may import test: %q", out)
			}
		})
	}
}

func TestLanguageTestFilePassesInRestrictedMode(t *testing.T) {
	isolatedBytecodeCache(t)
	file, err := filepath.Abs(filepath.Join("..", "..", "tests", "stdlib", "sys_restricted_test.gb"))
	if err != nil {
		t.Fatal(err)
	}

	for _, runtimeName := range []string{"vm", "evaluator"} {
		out, code := runCLI(t, t.TempDir(), nil, "test", "--runtime", runtimeName, "--restrict", "pure", file)
		if code != 0 || !strings.Contains(out, "failed=0 passed=3 skipped=0") {
			t.Fatalf("%s: %s (exit %d)", runtimeName, out, code)
		}
	}
}

func TestServeRefusesManifestRestriction(t *testing.T) {
	dir := writeProject(t, map[string]string{
		"geblang.yaml": "name: app\nrestrict:\n  preset: pure\n",
		"app.gb":       "import http;\nexport func handle(http.Request r): http.Response { return http.Response(200); }\n",
	})

	out, code := runCLI(t, dir, nil, "serve", "app.gb")

	if code != 2 || !strings.Contains(out, "geblang serve does not support restricted mode, which ") {
		t.Fatalf("got %q (exit %d)", out, code)
	}
}

func TestRestrictedREPL(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		cmd := exec.Command(buildGeblangBinary(t, false), args...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader("import sys;\nsys.restricted()\nsys.getenv(\"HOME\")\nimport http;\n")
		out, _ := cmd.CombinedOutput()
		return string(out)
	}

	restricted, open := run("repl", "--restrict", "pure"), run("repl")

	for _, want := range []string{"true", "sys.getenv is not available in restricted mode (pure)", `module "http" is not available in restricted mode (pure)`} {
		if !strings.Contains(restricted, want) {
			t.Fatalf("restricted REPL output lacks %q:\n%s", want, restricted)
		}
	}
	if strings.Contains(open, "restricted mode") {
		t.Fatalf("the REPL is restricted without the flag:\n%s", open)
	}
}

func TestRestrictRefusesEmbedAndModulePath(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"embed.gb":         "import io;\nio.println(embed(\"secret.txt\"));\n",
		"outside.gb":       "import elsewhere;\nimport io;\nio.println(elsewhere.name());\n",
		"lib/elsewhere.gb": "module elsewhere;\nexport func name(): string { return \"outside\"; }\n",
		"secret.txt":       "TOP SECRET",
	})
	modulePath := []string{"GEBLANG_PATH=" + filepath.Join(dir, "lib")}
	const denied = "embed is not available in restricted mode (pure)"

	for _, runtimeFlag := range []string{"--vm-strict", "--disable-vm"} {
		// The unrestricted runs fill the cache first.
		if out, code := runCLI(t, dir, nil, runtimeFlag, "embed.gb"); code != 0 || out != "TOP SECRET\n" {
			t.Fatalf("%s: unrestricted embed: %q (exit %d)", runtimeFlag, out, code)
		}
		if out, code := runCLI(t, dir, modulePath, runtimeFlag, "outside.gb"); code != 0 || out != "outside\n" {
			t.Fatalf("%s: unrestricted GEBLANG_PATH: %q (exit %d)", runtimeFlag, out, code)
		}
		if out, code := runCLI(t, dir, nil, "run", runtimeFlag, "--restrict", "pure", "embed.gb"); code != 1 || !strings.Contains(out, denied) || strings.Contains(out, "TOP SECRET") {
			t.Fatalf("%s: restricted embed: %q (exit %d)", runtimeFlag, out, code)
		}
		if out, code := runCLI(t, dir, nil, "run", runtimeFlag, "--restrict", "pure", "--grant", "fs", "embed.gb"); code != 0 || out != "TOP SECRET\n" {
			t.Fatalf("%s: embed with fs granted: %q (exit %d)", runtimeFlag, out, code)
		}
		if out, code := runCLI(t, dir, modulePath, "run", runtimeFlag, "--restrict", "pure", "outside.gb"); code != 1 || strings.Contains(out, "outside\n") {
			t.Fatalf("%s: restricted GEBLANG_PATH: %q (exit %d)", runtimeFlag, out, code)
		}
	}
	entry := writeProject(t, map[string]string{
		"geblang.yaml": "name: app\n",
		"app.gb":       "module app;\nimport io;\nexport func main(): void { io.println(embed(\"secret.txt\")); }\n",
		"secret.txt":   "TOP SECRET",
	})
	bin := filepath.Join(entry, "app.bin")
	if out, code := runCLI(t, entry, nil, "build", "--entry", "app", "--out", bin, "--restrict", "pure", "."); code != 1 || !strings.Contains(out, denied) {
		t.Fatalf("restricted build: %q (exit %d)", out, code)
	}
	if out, code := runCLI(t, entry, nil, "build", "--entry", "app", "--out", bin, "--restrict", "pure", "--grant", "fs", "."); code != 0 {
		t.Fatalf("build with fs granted: %q (exit %d)", out, code)
	}
	if out, code := runBinary(t, bin, t.TempDir(), nil); code != 0 || out != "TOP SECRET\n" {
		t.Fatalf("binary with fs granted: %q (exit %d)", out, code)
	}
	if out, code := runCLI(t, dir, nil, "check", "--restrict", "pure", "embed.gb"); code != 1 || !strings.Contains(out, denied) {
		t.Fatalf("check: %q (exit %d)", out, code)
	}
}

func TestRestrictLeavesBytecodeCacheAlone(t *testing.T) {
	cache := isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"main.gb": "import io;\nimport helper;\nio.println(helper.twice(2));\n", "helper.gb": restrictHelperModule})

	out, code := runCLI(t, dir, nil, "run", "--restrict", "pure", "main.gb")

	if code != 0 || out != "4\n" {
		t.Fatalf("got %q (exit %d)", out, code)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("a restricted run created %s", cache)
	}
}

func TestGrantedNetworkFunctionsStillNeedFilesystemGrantForFiles(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"secret.txt": "TOP SECRET",
		"main.gb": `import io;
import http;
import smtp;
import web;
func report(callable body): void {
    try { body(); io.println("NOT DENIED"); }
    catch (PermissionError e) { io.println(e.message); }
}
report(func(): void { http.build("http://127.0.0.1:1/").withMethod("POST").withBodyFile("secret.txt").send(); });
report(func(): void { smtp.message({"from": "a@b.c", "to": ["a@b.c"], "subject": "s", "text": "t", "attachments": [{"path": "secret.txt"}]}); });
report(func(): void { web.serveFileMarker({"path": "secret.txt"}); });
report(func(): void { http.listen("127.0.0.1:0", func(http.Request r): http.Response { return http.Response(200); }, {"tls": {"autoCert": "example.com"}}); });
`,
	})
	want := "http.Builder.withBodyFile" + denialSuffix + "smtp.message attachment.path" + denialSuffix + "web.serveFileMarker" + denialSuffix + "tls.autoCert" + denialSuffix

	vm, _ := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "--grant", "net", "main.gb")
	eval, _ := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "--grant", "net", "main.gb")

	if vm != want {
		t.Fatalf("VM output:\n%s\nwant:\n%s", vm, want)
	}
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
}
