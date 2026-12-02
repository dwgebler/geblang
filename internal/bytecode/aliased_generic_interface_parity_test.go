package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAliasedGenericInterface_ArgumentsCheckedInEveryContext(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gcd.gb"), []byte("module gcd;\nexport interface Holder<T> {\n    func get(): T;\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
from gcd import Holder as RH;
class AlH implements RH<string> {
    func AlH() {}
    func get(): string { return "s"; }
}
class SubH extends AlH {
    func SubH() { parent(); }
}
enum E implements RH<int> {
    A;
    func get(): int { return 1; }
}
class Box {
    RH<int> field;
    static RH<int> shared;
    func Box() {}
}
func dyn(any v): any { return v; }
func takesInt(RH<int> h): string { return "accepted"; }
func retInt(): RH<int> { return dyn(AlH()); }
func show(string tag, any f): void {
    try { io.println(tag + ": ${f()}"); } catch (Error e) { io.println(tag + ": " + e.class); }
}
show("instanceof string", () => AlH() instanceof RH<string>);
show("instanceof int", () => AlH() instanceof RH<int>);
show("sub instanceof string", () => SubH() instanceof RH<string>);
show("enum instanceof int", () => E.A instanceof RH<int>);
show("enum instanceof string", () => E.A instanceof RH<string>);
show("decl", () => { RH<int> h = dyn(AlH()); return "accepted"; });
show("enum decl", () => { RH<string> h = dyn(E.A); return "accepted"; });
show("param", () => takesInt(dyn(SubH())));
show("return", () => retInt());
show("field", () => { Box().field = dyn(AlH()); return "accepted"; });
show("static field", () => { Box.shared = dyn(AlH()); return "accepted"; });
show("cast", () => { any x = dyn(AlH()) as RH<int>; return "accepted"; });
show("match", () => match (dyn(AlH())) { case RH<int> h => "int"; case RH<string> h => "string"; default => "none"; });
show("list", () => { list<RH<int>> xs = [dyn(AlH())]; return "accepted"; });
show("ok decl", () => { RH<string> h = dyn(SubH()); return "accepted"; });
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := `instanceof string: true
instanceof int: false
sub instanceof string: true
enum instanceof int: true
enum instanceof string: false
decl: TypeError
enum decl: TypeError
param: TypeError
return: TypeError
field: TypeError
static field: TypeError
cast: TypeError
match: string
list: TypeError
ok decl: accepted
`
	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
