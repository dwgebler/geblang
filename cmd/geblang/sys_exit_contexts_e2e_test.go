package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/tmpenv"
)

const sysExitContextsProgram = `module main;
import io;
import sys;
import exitdonor;

class OwnCtor { func OwnCtor() { sys.exit(31); } }
class Parent { func Parent() { sys.exit(32); } }
class ExplicitChild extends Parent { func ExplicitChild() { parent(); } }
class ImplicitChild extends Parent { func ImplicitChild() { io.print(""); } }
class InheritedChild extends Parent { }
func code33(): int { sys.exit(33); return 0; }
class FieldInit { int v = code33(); }
class Hooks {
    func __string(): string { sys.exit(34); return "h"; }
    func __add(Hooks other): Hooks { sys.exit(35); return this; }
    func __get(string name): any { sys.exit(36); return 1; }
}
class Steps { func __next(): any { sys.exit(37); return 1; } func __done(): bool { return false; } }
class Iterable { func __iter(): Steps { return Steps(); } }
class Opens { func __iter(): any { sys.exit(38); return null; } }
class Resource { func __exit(): void { sys.exit(39); } }
class Doomed { func ~Doomed() { sys.exit(40); } }
func deferring(): void { defer code33(); }
func iterate(any items): void { for (x in items) { io.println(x); } }
func withExit(): void { with (r = Resource()) { io.print(""); } }
func delete(): void { Doomed d = Doomed(); del d; }
func generating(): generator<int> { yield 1; sys.exit(41); }
func defaulted(int x = code33()): int { return x; }
class CrossChild extends exitdonor.Base { func CrossChild() { parent(); } }

export func main(list<string> args): int {
    match (args[0]) {
        case "own" => OwnCtor();
        case "explicit" => ExplicitChild();
        case "implicit" => ImplicitChild();
        case "inherited" => InheritedChild();
        case "field" => FieldInit();
        case "string" => io.println("${Hooks()}");
        case "operator" => Hooks() + Hooks();
        case "get" => io.println(Hooks().missing);
        case "next" => iterate(Iterable());
        case "iter" => iterate(Opens());
        case "with" => withExit();
        case "del" => delete();
        case "defer" => deferring();
        case "generator" => iterate(generating());
        case "default" => defaulted();
        case "crossCtor" => exitdonor.Quits();
        case "crossParent" => CrossChild();
        default => io.println("unknown");
    }
    io.println("continued");
    return 0;
}
`

// Static initialisers and decorators run when the class or function is declared, so each needs its own program.
var sysExitDeclarationPrograms = map[string]string{
	"static.gb":    "import io;\nimport sys;\nfunc code(): int { sys.exit(44); return 0; }\nclass StaticInit { static int v = code(); }\nio.println(StaticInit.v);\n",
	"decorator.gb": "import io;\nimport sys;\nfunc deco(callable fn): callable { sys.exit(45); return fn; }\n@deco\nfunc g(): void { }\nio.println(\"continued\");\n",
}

const sysExitContextsDonor = `module exitdonor;
import sys;
export class Quits { func Quits() { sys.exit(42); } }
export class Base { func Base() { sys.exit(43); } }
`

func TestSysExitEndsProgramFromEveryContext(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.gb"), []byte(sysExitContextsProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "exitdonor.gb"), []byte(sysExitContextsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(dir, "app")
	if built, err := exec.Command(bin, "build", "--entry", "main", "--out", app, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	tmp := t.TempDir()
	cases := map[string]int{
		"own": 31, "explicit": 32, "implicit": 32, "inherited": 32, "field": 33,
		"string": 34, "operator": 35, "get": 36, "next": 37, "iter": 38, "with": 39, "del": 40,
		"defer": 33, "generator": 41, "default": 33, "crossCtor": 42, "crossParent": 43,
	}
	for file, want := range map[string]int{"static.gb": 44, "decorator.gb": 45} {
		path := filepath.Join(dir, file)
		if err := os.WriteFile(path, []byte(sysExitDeclarationPrograms[file]), 0o644); err != nil {
			t.Fatal(err)
		}
		for lane, args := range map[string][]string{"vm": {"run", path}, "evaluator": {"run", "--disable-vm", path}} {
			out, err := exec.Command(bin, args...).CombinedOutput()
			if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != want || len(out) != 0 {
				t.Errorf("%s %s: %v, want exit %d; output %q", file, lane, err, want, out)
			}
		}
	}
	wantOutput := map[string]string{"generator": "1"}
	mainFile := filepath.Join(dir, "main.gb")
	for name, want := range cases {
		lanes := map[string][]string{
			"vm":        {bin, "run", mainFile, name},
			"vm cached": {bin, "run", mainFile, name},
			"evaluator": {bin, "run", "--disable-vm", mainFile, name},
			"built":     {app, name},
		}
		for _, lane := range []string{"vm", "vm cached", "evaluator", "built"} {
			args := lanes[lane]
			cmd := exec.Command(args[0], args[1:]...)
			cmd.Dir = dir
			cmd.Env = tmpenv.With(os.Environ(), tmp)
			out, err := cmd.CombinedOutput()
			code := 0
			if exit, ok := err.(*exec.ExitError); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatalf("%s %s: %v", name, lane, err)
			}
			if code != want || strings.TrimSpace(string(out)) != wantOutput[name] {
				t.Errorf("%s %s: exit %d, want %d; output %q", name, lane, code, want, out)
			}
		}
	}
}
