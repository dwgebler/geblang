package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityNarrowedValueUsedAsItsTestedType(t *testing.T) {
	source := `import io;
class Dog { func bark(): string { return "woof"; } }
class Box<T> {
    T value;
    func Box(T v) { this.value = v; }
}
type Row = dict<string, any>;
class Reader {
    func row(dict<string, any> x): int { return x.length(); }
    func dogs(list<Dog> x): string { return x[0].bark(); }
    func box(Box<int> b): int { return b.value; }
}
func rows(any v): dict<string, any> {
    if (!(v instanceof Row)) { return {}; }
    return v;
}
func describe(any v): void {
    if (v instanceof dict<string, any>) { io.println("row " + (Reader().row(v) as string)); }
    if (v instanceof list<Dog>) { io.println(Reader().dogs(v)); }
    if (v instanceof Box<int>) { Box<int> b = v; io.println(Reader().box(b)); }
    if (v instanceof set<int>) { set<int> s = v; io.println(s.length()); }
    list<int> ints = v instanceof list<int> ? v : [];
    io.println(ints);
}
describe({"a": 1});
describe([Dog()]);
describe(Box<int>(7));
describe({1, 2});
describe([3]);
io.println(rows({"k": "v"}));
io.println(rows(1));
any open = [1];
if (open instanceof list<int>) {
    io.println(open.map((n) => n * 2));
    open.push("x");
    io.println(open);
}
`

	ev, vm := parityOutputs(t, source)

	want := "row 1\n[]\nwoof\n[]\n7\n[]\n2\n[]\n[3]\n{\"k\": \"v\"}\n{}\n[2]\n[1, \"x\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityNarrowedValueUsedAsImportedType(t *testing.T) {
	dir := t.TempDir()
	module := `module depot;
export class Part { string name; func Part(string n) { this.name = n; } }
export class Box<T> { T value; func Box(T v) { this.value = v; } }
export type Row = dict<string, any>;
export func names(list<Part> parts): string { return parts[0].name; }
export func open(Box<int> b): int { return b.value; }
export func size(Row r): int { return r.length(); }
`
	if err := os.WriteFile(filepath.Join(dir, "depot.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import depot;
from depot import Part, Box as Crate;
func show(any v): void {
    if (v instanceof list<depot.Part>) { list<Part> parts = v; io.println(depot.names(parts)); io.println(depot.names(v)); io.println(v.map((p) => p.name)); }
    if (v instanceof Crate<int>) { depot.Box<int> b = v; io.println(depot.open(v)); }
    if (v instanceof depot.Row) { dict<string, any> d = v; io.println(depot.size(v)); }
}
show([Part("bolt")]);
show(Crate<int>(4));
show({"a": 1, "b": 2});
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	want := "bolt\nbolt\n[\"bolt\"]\n4\n2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
