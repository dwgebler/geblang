package bytecode_test

import "testing"

const builtinNamedClassTypesSource = `import io;
class Set { string tag = "user set"; }
class List { int n = 3; }
class Int {}
class Callable {}
class Dict<T> {
    T v;
    func Dict(T v) { this.v = v; }
}
class Box {
    Set s;
    ?List l;
    static Set shared = Set();
    func Box(Set s) { this.s = s; }
}
func m(Set s): int { return 2; }
func ret(): Set { return Set(); }
func retList(): List { return List(); }
func nullable(?Set s): string { return s == null ? "null" : s.tag; }
func union(Set|int v): string { return "${typeof(v)}"; }
func many(list<Set> xs): int { return xs.length(); }
func keyed(dict<string, Set> d): int { return d.length(); }
func generic(Dict<int> d): int { return d.v; }
func intClass(Int v): string { return "Int"; }
func builtinSet(set<int> s): int { return s.length(); }
func callable(Callable c): string { return "called"; }
Box b = Box(Set());
b.l = List();
Set local = Set();
list<Set> typed = [];
typed.push(Set());
io.println(m(Set()));
io.println("${ret().tag} ${retList().n} ${nullable(null)} ${nullable(Set())}");
io.println("${union(Set())} ${union(2)} ${many([Set(), Set()])} ${keyed({"a": Set()})}");
io.println("${generic(Dict(7))} ${intClass(Int())} ${builtinSet({1, 2})} ${typed.length()}");
io.println("${(local as Set).tag} ${local instanceof Set} ${b.s.tag} ${b.l.n} ${Box.shared.tag}");
try {
    list<any> ints = [1];
    many(ints);
} catch (TypeError e) {
    io.println("list<Set> rejects int");
}
io.println(callable(Callable()));
try {
    any fn = func(): void {};
    callable(fn);
} catch (TypeError e) {
    io.println("Callable names the class");
}
`

func TestParityClassesNamedLikeBuiltinTypes(t *testing.T) {
	ev, vm := parityOutputs(t, builtinNamedClassTypesSource)
	want := "2\nuser set 3 null user set\nSet int 2 1\n7 Int 2 1\nuser set true user set 3 user set\nlist<Set> rejects int\ncalled\nCallable names the class\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedClassesNamedLikeBuiltinTypes(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"builtinnamed.gb": `module builtinnamed;
export class Set { string tag = "donor"; }
export class List { int n = 2; }
export func make(): Set { return Set(); }
export func take(Set s): string { return s.tag; }
`,
	})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import builtinnamed;
from builtinnamed import List;
func viaModule(builtinnamed.Set s): string { return s.tag; }
func viaFrom(List l): int { return l.n; }
io.println("${viaModule(builtinnamed.make())} ${viaFrom(List())} ${builtinnamed.take(builtinnamed.Set())}");
`)
	want := "donor 2 donor\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
