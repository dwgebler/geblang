package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const genericIfaceCollectionDonor = `module gcd;
export interface Holder<T> { func get(): T; }
`

const genericIfaceCollectionSource = `import io;
import gcd as M;
interface Holder<T> { func get(): T; }
interface Sub<T> extends Holder<T> {}
class Foo {}
class IntH implements Holder<int> { func get(): int { return 1; } }
class Kid extends IntH {}
class SubH implements Sub<int> { func get(): int { return 3; } }
class FooH implements Holder<Foo> { func get(): Foo { return Foo(); } }
class RawH implements Holder { func get(): any { return 0; } }
class Box<T> implements Holder<T> { T v; func Box(T v) { this.v = v; } func get(): T { return this.v; } }
class RemH implements M.Holder<int> { func get(): int { return 4; } }
enum E implements Holder<int> { A; func get(): int { return 2; } }
enum SE implements Sub<string> { B; func get(): string { return "b"; } }
type IntHolders = list<Holder<int>>;
func dyn(any v): any { return v; }
func show(string label, any fn): void {
    try { fn(); io.println(label + ": accepted"); } catch (Error e) { io.println(label + ": " + e.message); }
}
func takes(list<Holder<int>> xs): int { return xs.length(); }
func gives(): list<Holder<int>> { return [Kid(), E.A]; }
class Keep { list<Holder<int>> items = []; }
show("list", func(): void { list<Holder<int>> xs = [IntH(), Kid(), SubH(), E.A]; });
show("enum mismatch", func(): void { list<Holder<string>> xs = dyn([E.A]); });
show("class mismatch", func(): void { list<Holder<string>> xs = dyn([IntH()]); });
show("sub list", func(): void { list<Sub<int>> s = [SubH()]; list<Holder<int>> xs = s; });
show("sub list mismatch", func(): void { list<Sub<int>> s = [SubH()]; list<Holder<string>> xs = dyn(s); });
show("class arg", func(): void { list<Holder<Foo>> xs = [FooH()]; });
show("raw", func(): void { list<Holder<string>> xs = [RawH()]; });
show("any", func(): void { list<Holder<any>> xs = [IntH(), FooH()]; });
show("generic class", func(): void { list<Holder<int>> xs = [Box<int>(1)]; });
show("generic class mismatch", func(): void { list<Holder<string>> xs = dyn([Box<int>(1)]); });
show("remote", func(): void { list<M.Holder<int>> xs = [RemH()]; });
show("remote mismatch", func(): void { list<M.Holder<string>> xs = dyn([RemH()]); });
show("enum sub", func(): void { list<Holder<string>> xs = [SE.B]; });
show("typealias", func(): void { IntHolders xs = [IntH(), E.A]; });
show("param", func(): void { io.println(takes([IntH(), E.A])); });
show("return", func(): void { io.println(gives().length()); });
show("field", func(): void { Keep k = Keep(); k.items = [IntH()]; k.items.push(E.A); io.println(k.items.length()); });
show("field mismatch", func(): void { Keep k = Keep(); k.items.push(dyn(FooH())); });
show("cast", func(): void { any v = [IntH()]; let xs = v as list<Holder<int>>; });
show("cast mismatch", func(): void { any v = [FooH()]; let xs = v as list<Holder<int>>; });
show("array", func(): void { Holder<int>[] a = [IntH(), E.A]; });
show("dict", func(): void { dict<string, Holder<int>> d = {"a": E.A}; d["b"] = SubH(); });
show("dict mismatch", func(): void { dict<string, Holder<int>> d = {}; d["c"] = dyn(FooH()); });
show("set", func(): void { set<Holder<int>> s = {IntH(), E.A}; });
show("nested", func(): void { list<dict<string, Holder<int>>> n = [{"a": IntH()}]; });
show("nested mismatch", func(): void { list<dict<string, Holder<int>>> n = dyn([{"a": FooH()}]); });
any raw = [IntH(), E.A];
io.println(raw instanceof list<Holder<int>>);
io.println(raw instanceof list<Holder<string>>);
io.println(match (raw) { case list<Holder<string>> s => "str"; case list<Holder<int>> i => "int"; default => "none"; });
`

func TestParityCollectionElementsHonourGenericInterfaceArguments(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gcd.gb"), []byte(genericIfaceCollectionDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, genericIfaceCollectionSource)
	want := "list: accepted\n" +
		"enum mismatch: type error: cannot assign list to list<Holder<string>> (element at index 0 is E)\n" +
		"class mismatch: type error: cannot assign list to list<Holder<string>> (element at index 0 is IntH)\n" +
		"sub list: accepted\n" +
		"sub list mismatch: type error: cannot assign list to list<Holder<string>> (element at index 0 is SubH)\n" +
		"class arg: accepted\n" +
		"raw: accepted\n" +
		"any: accepted\n" +
		"generic class: accepted\n" +
		"generic class mismatch: type error: cannot assign list to list<Holder<string>> (element at index 0 is Box)\n" +
		"remote: accepted\n" +
		"remote mismatch: type error: cannot assign list to list<M.Holder<string>> (element at index 0 is RemH)\n" +
		"enum sub: accepted\n" +
		"typealias: accepted\n" +
		"2\nparam: accepted\n" +
		"2\nreturn: accepted\n" +
		"2\nfield: accepted\n" +
		"field mismatch: cannot push FooH to list<Holder<int>>\n" +
		"cast: accepted\n" +
		"cast mismatch: cannot cast list to list<Holder<int>>: [0] is FooH, not Holder<int>\n" +
		"array: accepted\n" +
		"dict: accepted\n" +
		"dict mismatch: cannot assign FooH to dict<string, Holder<int>>\n" +
		"set: accepted\n" +
		"nested: accepted\n" +
		"nested mismatch: type error: cannot assign list to list<dict<string, Holder<int>>> (element at index 0 is dict)\n" +
		"true\nfalse\nint\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
