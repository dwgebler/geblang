package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityClassUseBeforeDeclaration(t *testing.T) {
	dir := t.TempDir()
	donor := `module ubd_donor;

export func call(any f): any { return f(); }
`
	if err := os.WriteFile(filepath.Join(dir, "ubd_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import ubd_donor;

func construct(): any { return Box(1); }
func asValue(): any { return Box; }
func staticRead(): any { return Box.count; }
func staticWrite(): any { Box.count = 5; return Box.count; }
func staticCall(): any { return Box.make().v; }
func spreadConstruct(): any { return Box(...[2]).v; }
func subclass(): any { return Child(3).v; }
func isBox(any v): bool { return v instanceof Box; }
func enumValue(): any { return Color.Red; }
func viaModule(): any { return ubd_donor.call(construct).v; }

func peek(any target): any {
    try {
        io.println("decorator sees ${Box}");
    } catch (RuntimeError e) {
        io.println("decorator: ${e.message}");
    }
    return target;
}

func run(string label, any f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (RuntimeError e) {
        io.println("${label}: ${e.message}");
    }
}

func runAll(): void {
    run("construct", func(): any { return construct().v; });
    run("value", asValue);
    run("staticRead", staticRead);
    run("staticWrite", staticWrite);
    run("staticCall", staticCall);
    run("spread", spreadConstruct);
    run("subclass", subclass);
    run("instanceof", func(): any { return isBox(1); });
    run("enum", enumValue);
    run("viaModule", viaModule);
}

runAll();

@peek
class Box {
    static int count = 0;
    int v;
    func Box(int v) { this.v = v; }
    static func make(): Box { return Box(7); }
}

class Child extends Box {
    func Child(int v) { parent(v); }
}

enum Color { Red, Green }

runAll();
`)
	want := `construct: "Box" is not declared
value: "Box" is not declared
staticRead: "Box" is not declared
staticWrite: "Box" is not declared
staticCall: "Box" is not declared
spread: "Box" is not declared
subclass: "Child" is not declared
instanceof: false
enum: "Color" is not declared
viaModule: "Box" is not declared
decorator: "Box" is not declared
construct: 1
value: <class Box>
staticRead: 0
staticWrite: 5
staticCall: 7
spread: 2
subclass: 3
instanceof: false
enum: Color.Red
viaModule: 1
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
