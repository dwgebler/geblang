package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const leanFrameModule = `module leanmod;

export func twice(int x): int { return x * 2; }

export func fail(int x): int {
    if (x > 1) { throw ValueError("mod ${x}"); }
    return x;
}

export class Counter {
    int n = 0;
    func bump(int step): int { this.n = this.n + step; return this.n; }
}

export class Sub extends Counter {
    func bump(int step): int { return parent.bump(step * 10); }
}
`

const leanFrameSource = `import io;
import errors;
import leanmod;

func plain(int a, int b): int { return a + b; }
func ident<T>(T x): T { return x; }
func firstOf<T>(list<T> xs): T { return xs[0]; }
func sumList(list<int> xs): int { int t = 0; for (x in xs) { t = t + x; } return t; }
func keys(dict<string, int> d): int { return d.length(); }
func gen(int n) { for (int i = 0; i < n; i++) { yield i; } }
async func later(int x): int { return x + 1; }
func withDefer(int x): int {
    defer io.println("deferred ${x}");
    return x * 3;
}
func withFinally(int x): int {
    try {
        if (x > 0) { throw ValueError("v${x}"); }
        return 0;
    } catch (ValueError e) {
        return x;
    } finally {
        io.println("finally ${x}");
    }
}
func outer(int x): int {
    func inner(int y): int { return x + y; }
    return inner(5);
}
func makeAdder(int base): callable {
    return func(int y): int { return base + y; };
}
func down(int n): int {
    if (n == 0) { throw RuntimeError("bottom"); }
    return down(n - 1);
}
func deep(int n): int {
    if (n == 0) { return 0; }
    return 1 + deep(n - 1);
}
func names(Error e): string {
    return errors.frames(e).map(func(any f): string { return "${f["function"]}@${f["line"]}"; }).join(",");
}

class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
    func get(): T { return this.item; }
    func swap(T next): T { T old = this.item; this.item = next; return old; }
}

@immutable
class Point {
    int x;
    func Point(int x) { this.x = x; }
    func shifted(int step): Point { return Point(this.x + step); }
}

interface Priced { func price(): int; }
class Book implements Priced { func price(): int { return 10; } }
class Pair<B, A implements Priced> {
    A a;
    B b;
    func Pair(A a, B b) { this.a = a; this.b = b; }
}

class Num {
    int v;
    func Num(int v) { this.v = v; }
    func __eq(Num other): bool { return this.v == other.v; }
}

io.println(plain(1, 2));
io.println(ident(4));
io.println(ident("s"));
io.println(firstOf([7, 8]));
io.println(sumList([1, 2, 3]));
io.println(keys({"a": 1}));
list<int> got = [];
for (v in gen(3)) { got.push(v); }
io.println(got);
io.println(await later(1));
io.println(withDefer(2));
io.println(withFinally(4));
io.println(withFinally(0));
io.println(outer(1));
io.println(makeAdder(10)(5));
io.println(deep(200));
Box<int> b = Box(1);
io.println(b.get());
io.println(b.swap(2));
callable bound = b.get;
io.println(bound());
Point p = Point(1).shifted(2);
io.println(p.x);
try { p.x = 9; } catch (Error e) { io.println(e.class); }
let pr = Pair(Book(), "x");
io.println(pr.b);
io.println(pr.a.price());
io.println(Num(1) != Num(2));
io.println(Num(1) == Num(1));
io.println(leanmod.twice(4));
leanmod.Counter c = leanmod.Counter();
callable cb = c.bump;
io.println(cb(2));
io.println(leanmod.Sub().bump(1));
io.println([1, 2].map(c.bump));
try { leanmod.fail(5); } catch (ValueError e) { io.println(names(e)); }
try { down(3); } catch (RuntimeError e) { io.println(names(e)); }
try { ident<int>("no"); } catch (Error e) { io.println(e.class); }
try { sumList(["x"]); } catch (Error e) { io.println(e.class); }
`

func TestLeanFrameEntryParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "leanmod.gb"), []byte(leanFrameModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, leanFrameSource)
	if ev != vm {
		t.Fatalf("divergence\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "3\n4\ns\n7\n6\n1\n[0, 1, 2]\n2\ndeferred 2\n6\nfinally 4\n4\nfinally 0\n0\n6\n15\n200\n1\n1\n2\n3\nImmutableError\nx\n10\ntrue\ntrue\n8\n2\n10\n[3, 5]\nfail@6,<top level>@108\ndown@34,down@35,down@35,down@35,<top level>@109\nTypeError\nTypeError\n"; vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
