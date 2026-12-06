package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const cloneEnumBody = `
class Box {
    int v = 0;
    func Box() {}
}
func items(Shape s): list<int> {
    return match (s) {
        case Shape.Circle(list<int> r) => r;
        default => [];
    };
}
func box(Shape s): Box {
    return match (s) {
        case Shape.Holder(Box b) => b;
        default => Box();
    };
}
let xs = [1];
let s = Shape.Circle(xs);
let s2 = clone.deep(s);
items(s2).push(2);
io.println("${xs} ${s2}");
let b = Box();
let h = [Shape.Holder(b), b, Shape.Holder(b)].deepCopy();
box(h[0]).v = 5;
io.println("${b.v} ${h[1].v} ${box(h[2]).v}");
let d = {"s": Shape.Circle([3])}.deepCopy();
items(d["s"]).push(4);
io.println(d["s"]);
io.println(clone.deep(Shape.Empty) == Shape.Empty);
io.println(clone.deep(Shape.Circle([1])) == Shape.Circle([1]));
io.println(clone.deep(Shape.Circle([1])) instanceof Shape);
`

const cloneEnumDecl = `
enum Shape {
    Circle(list<int>),
    Holder(any),
    Empty
}
`

const cloneEnumWant = "[1] Shape.Circle([1, 2])\n0 5 5\nShape.Circle([3, 4])\ntrue\ntrue\ntrue\n"

func TestParityCloneDeepCopiesEnumPayloads(t *testing.T) {
	source := "import io;\nimport clone;\n" + cloneEnumDecl + cloneEnumBody
	ev, vm := parityOutputsStdlib(t, source)
	if ev != cloneEnumWant || vm != cloneEnumWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneEnumWant)
	}
}

func TestParityCloneDeepCopiesEnumPayloadsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "cloneenum"), 0o755); err != nil {
		t.Fatal(err)
	}
	module := "module cloneenum.shapes;\n\nexport" + cloneEnumDecl
	if err := os.WriteFile(filepath.Join(dir, "cloneenum", "shapes.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport clone;\nfrom cloneenum.shapes import Shape;\n" + cloneEnumBody
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != cloneEnumWant || vm != cloneEnumWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneEnumWant)
	}
}
