package bytecode_test

import "testing"

func TestCallAboveItsFunction_TakesAnAliasedParameter(t *testing.T) {
	const source = `import io;
type Item = int;
type Items = list<Item>;
type Either = Item | string;
type Change = func(Item): Item;
@memoize func square(Item n): Item { io.print("run "); return n * n; }
@memoize func size(Items items): Item { return items.length(); }
@memoize func same(Either value): Either { return value; }
@memoize func count(Item ...n): Item { return n.length(); }
@memoize func plus(Item n, Item m = 2): Item { return n + m; }
@memoize func apply(Change f): Item { return f(2); }
io.println(square(3));
io.println(square(3));
io.println(size([1, 2]));
io.println(same("x"));
io.println(count(1, 2));
io.println(plus(1, m: 5));
io.println(apply(func(int a): int { return a + 1; }));
func early(): string { return later(3) + pick("a") + pick(2); }
class Box { static func open(Item n): string { return later(n); } }
func later(Item n): string { return "later "; }
func pick(Item n): string { return "int "; }
func pick(string n): string { return "string "; }
io.println(early() + Box.open(1));
`
	const want = "run 9\n9\n2\nx\n2\n6\n3\nlater string int later \n"

	ev, vm := parityOutputs(t, source)

	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
