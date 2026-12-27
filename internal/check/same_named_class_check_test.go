package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"geblang/internal/modules"
)

// one and two declare types of the same names with different members; facade re-exports one's.
var sameNamedModules = map[string]string{
	"one.gb": `module one;
export interface Shape {
    func area(int scale): string;
    func label(string prefix): string { return prefix; }
}
export enum Colour { Red; func shade(int amount): string { return "one"; } }
export class Base<T> {
    T held;
    func Base(T held) { this.held = held; }
    func inherited(string key): string { return key; }
}
export class Request extends Base<int> implements Shape {
    string name = "one";
    func Request(string name = "one") { parent(7); this.name = name; }
    func query(string key): string { return key; }
    func area(int scale): string { return "area"; }
    func self(): Request { return this; }
    static func build(string name): Request { return Request(name); }
}
export class Box<T> { T item; func Box(T item) { this.item = item; } func get(string why): T { return this.item; } }
`,
	"two.gb": `module two;
export interface Shape { func area(): int; }
export enum Colour { Blue; func shade(): int { return 2; } }
export class Base { func other(): int { return 1; } }
export class Request {
    int name = 2;
    func query(): int { return 1; }
    func self(): int { return 3; }
    static func build(int n): int { return n; }
}
export class Box { func get(): int { return 5; } }
export class Square implements Shape { func area(): int { return 9; } }
export class Maker {
    Shape kept = Square();
    func shape(): Shape { return Square(); }
    func shapes(): list<Shape> { return [Square()]; }
    func colour(): Colour { return Colour.Blue; }
    func square(): Square { return Square(); }
    func take(Shape s): int { return s.area(); }
}
export func shape(): Shape { return Square(); }
export func takes(Shape s): int { return s.area(); }
`,
	"facade.gb": `module facade;
import one;
export type Request = one.Request;
export type Shape = one.Shape;
export type Colour = one.Colour;
export type Box = one.Box;
export func make(): one.Request { return one.Request(); }
`,
	"deep.gb": `module deep;
import facade;
export type Request = facade.Request;
`,
}

func sameNamedErrors(t *testing.T, source string) []string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range sameNamedModules {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), source, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true})
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, fmt.Sprintf("%d: %s", d.Line, d.Message))
		}
	}
	return out
}

func TestSameNamedClass_ValidUseIsAccepted(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"methods, fields and ancestors of an aliased class", `import facade;
import two;
func use(facade.Request r): string { string n = r.name; return r.query("x") + n + r.inherited("y") + r.label("z") + r.self().query("s"); }
func other(two.Request r): int { return r.query() + r.name + r.self(); }
`},
		{"alias of an alias", `import deep;
import two;
func use(deep.Request r): string { return r.query("x") + r.inherited("y"); }
`},
		{"import alias spelled like the declaring module", `import facade;
import two as one;
func use(facade.Request r, one.Request o): string { return r.query("x") + "${o.query()}"; }
`},
		{"from-imports", `from facade import Request, Shape;
from two import Request as Second;
func use(Request r, Second o): string { return r.query("x") + "${o.query()}"; }
func shape(Shape s): string { return s.area(1) + s.label("p"); }
`},
		{"interface, enum and generic class", `import facade;
import two;
func shape(facade.Shape s): string { return s.area(3) + s.label("p"); }
func colour(facade.Colour c): string { return c.shade(1); }
func box(facade.Box<int> b): int { return b.get("why") + b.item; }
`},
		{"constructors and statics", `import facade;
import two;
func use(): string { return facade.Request("made").query("x") + facade.Request.build("b").query("y"); }
func other(): int { return two.Request.build(4); }
`},
		{"instanceof, cast and nullable", `import facade;
import two;
func inst(any v): string { if (v instanceof facade.Request) { return v.query("x"); } return ""; }
func cast(any v): string { return (v as facade.Request).query("x"); }
func nullable(?facade.Request r): string { return r?.query("x") ?? ""; }
`},
		{"subclass and implementer", `import facade;
import two;
class Mine extends facade.Request { func Mine() { parent("m"); } func go(): string { return this.query("a") + this.inherited("b") + this.name; } }
class Impl implements facade.Shape { func area(int scale): string { return "i"; } }
func use(Mine m, Impl i): string { return m.query("x") + i.label("y"); }
`},
		{"overloads that differ by the class", `import facade;
import two;
func pick(facade.Request r): string { return r.query("x"); }
func pick(two.Request r): string { return "${r.query()}"; }
string first = pick(facade.make());
string second = pick(two.Request());
`},
		{"class of the same name in this file", `import facade;
class Request { func query(): int { return 1; } func only(): int { return 2; } }
class Base {}
interface Shape { func area(): int; }
func use(facade.Request r): string { return r.query("x") + r.inherited("y"); }
func own(Request r): int { return r.query() + r.only(); }
func shape(facade.Shape s): string { return s.area(1); }
`},
		{"another kind of the same name in this file", `import two;
class Shape { func corner(): string { return ""; } }
class Colour { func paint(): string { return ""; } }
interface Square { func side(): int; }
let m = two.Maker();
int a = m.shape().area() + m.kept.area() + m.shapes()[0].area() + m.colour().shade() + m.square().area();
int b = m.take(two.Square()) + two.takes(two.Square()) + two.shape().area();
string c = Shape().corner() + Colour().paint();
`},
		{"alias of the same name in this file", `import two;
import facade;
type Shape = facade.Shape;
type Square = facade.Request;
let m = two.Maker();
int a = m.shape().area() + m.kept.area() + m.shapes()[0].area() + m.square().area() + two.shape().area();
int b = m.take(m.shape()) + two.takes(m.square());
func use(Shape s, Square q): string { return s.area(1) + q.query("x"); }
`},
	} {
		if got := sameNamedErrors(t, tc.source); len(got) != 0 {
			t.Errorf("%s: unexpected %q", tc.name, got)
		}
	}
}

func TestSameNamedClass_MistakesAreReportedAgainstTheRightClass(t *testing.T) {
	got := sameNamedErrors(t, `import facade;
import two;
func a(facade.Request r): string { return r.query(true); }
func b(facade.Request r): string { return r.missing("x"); }
func c(facade.Request r): int { int n = r.name; return n; }
func d(two.Request r): int { return r.query("x"); }
func e(two.Request r): string { return r.inherited("x"); }
func f(facade.Shape s): string { return s.area(); }
func g(facade.Box<int> b): int { return b.get(); }
func h(): facade.Request { return two.Request(); }
func i(facade.Colour c): string { return c.shade(); }
func j(facade.Request r): string { return r.inherited(5); }
class Mine extends facade.Request { func Mine() { parent("m"); } func go(): string { return this.query(true); } }
class Request { func own(): int { return 1; } }
func k(Request r): int { return r.query("x"); }
`)

	want := []string{
		"3: one.Request.query expects string for parameter 'key', got bool",
		"4: one.Request has no method missing",
		"5: cannot assign string to int n",
		"6: no matching overload for two.Request.query: got (string)",
		"7: two.Request has no method inherited",
		"8: no matching overload for one.Shape.area: got ()",
		"9: no matching overload for one.Box.get: got ()",
		"10: cannot return two.Request from h returning facade.Request",
		"11: no matching overload for one.Colour.shade: got ()",
		"12: one.Request.inherited expects string for parameter 'key', got int",
		"13: Mine.query expects string for parameter 'key', got bool",
		"15: Request has no method query",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
