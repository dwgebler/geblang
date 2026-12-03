package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fromImportIfaceDonor = `module shapes;

export interface Shape {
    func area(): int;
    func describe(): string { return "shape ${this.area()}"; }
}
export interface Box<T> {
    func get(): T;
}
export interface Named {}
export class Base {}
export class Failure extends Error {}
`

func TestParityFromImportedInterfaceParents(t *testing.T) {
	main := `import io;
import reflect;
from shapes import Shape, Box, Named, Base, Failure;
from shapes import Shape as Outline, Box as Crate, Failure as Fault;

interface Square extends Shape {}
interface Tagged extends Outline, Named {}
interface TextCrate extends Crate<string> {}
class Tile extends Base implements Square {
    func area(): int { return 3; }
}
class Badge implements Tagged {
    func area(): int { return 5; }
}
class Label implements TextCrate {
    func get(): string { return "label"; }
}
class SquareFault extends Fault implements Square {
    func area(): int { return 9; }
}
class OutlineFault extends Failure implements Outline {
    func area(): int { return 1; }
}

io.println(reflect.interfaceParents(Square));
io.println(reflect.interfaceParents(Tagged).sorted());
io.println(reflect.interfaceParents(TextCrate));
io.println(reflect.interfaces(Tile));
io.println("${Tile() instanceof Outline} ${Badge() instanceof Named} ${Label() instanceof Box}");
io.println("${Tile().describe()} ${Badge().describe()} ${Label().get()}");
try { throw SquareFault("a"); } catch (Outline e) { io.println("outline ${e.area()}"); }
try { throw OutlineFault("b"); } catch (Outline e) { io.println("direct ${e.area()}"); }
try { throw Fault("c"); } catch (Fault e) { io.println("fault"); }
try { throw SquareFault("d"); } catch (ValueError | Outline e) { io.println("union"); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"shapes.gb": fromImportIfaceDonor}, main)
	want := `["Shape"]
["Named", "Shape"]
["Box"]
["Square"]
true true true
shape 3 shape 5 label
outline 9
direct 1
fault
union
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestParityInterfaceExtendsImportedClassRejected(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shapes.gb"), []byte(fromImportIfaceDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	rejected := map[string]string{
		"from shapes import Base;\ninterface I extends Base {}\n":   `"Base" is not an interface`,
		"from shapes import Base as B;\ninterface I extends B {}\n": `"B" is not an interface`,
		"import shapes as s;\ninterface I extends s.Base {}\n":      `"s.Base" is not an interface`,
	}
	for src, want := range rejected {
		ev, vm := unexportedLinkErrors(t, dir, "import io;\n"+src+"io.println(\"LINKED\");\n")
		if !strings.Contains(ev, want) || strings.Contains(ev, "LINKED") {
			t.Fatalf("%q evaluator: got %q, want %q", src, ev, want)
		}
		if !strings.Contains(vm, want) || strings.Contains(vm, "LINKED") {
			t.Fatalf("%q vm: got %q, want %q", src, vm, want)
		}
	}
}
