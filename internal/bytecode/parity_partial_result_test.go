package bytecode_test

import "testing"

const partialResultPrelude = `import io;

type MaybeInt = ?int;
type IntOrStr = int | string;

func f(): ?int { return null; }
func h(): int|string { return "s"; }
func fa(): MaybeInt { return f(); }
func ha(): IntOrStr { return "t"; }
func some(): ?int { return 4; }
func named(int a = 0): ?int { return null; }

class Box {
    int n = 0;
    static func make(): ?int { return null; }
    static func mix(): int|string { return "m"; }
    func get(): ?int { return null; }
    func setN(): void { this.n = f(); }
}

int g1 = 1;

func takes(int v): int { return v; }

func show(string label, callable body): void {
    try {
        body();
        io.println("${label}: ok");
    } catch (Error e) {
        io.println("${label}: ${e.message}");
    }
}
`

func TestParityPartialResultAssignmentsAreChecked(t *testing.T) {
	source := partialResultPrelude + `
show("nullable", func(): void { int y = 2; y = f(); io.println(y); });
show("union", func(): void { int y = 2; y = h(); io.println(y); });
show("nullable alias", func(): void { int y = 2; y = fa(); io.println(y); });
show("union alias", func(): void { int y = 2; y = ha(); io.println(y); });
show("static", func(): void { int y = 2; y = Box.make(); io.println(y); });
show("static union", func(): void { int y = 2; y = Box.mix(); io.println(y); });
show("method", func(): void { Box b = Box(); int y = 2; y = b.get(); io.println(y); });
show("global", func(): void { g1 = f(); io.println(g1); });
show("named args", func(): void { int y = 2; y = named(a: 1); io.println(y); });
show("declaration", func(): void { int y = f(); io.println(y); });
show("declaration union", func(): void { int y = h(); io.println(y); });
show("field", func(): void { Box b = Box(); b.n = f(); io.println(b.n); });
show("field this", func(): void { Box b = Box(); b.setN(); io.println(b.n); });
show("argument", func(): void { io.println(takes(f())); });
show("list element", func(): void { list<int> xs = [1]; xs[0] = f(); io.println(xs); });
show("dict element", func(): void { dict<string, int> d = {"a": 1}; d["a"] = h(); io.println(d); });
show("nullable target", func(): void { ?int y = 2; y = f(); io.println(y); });
show("union target", func(): void { IntOrStr y = 2; y = h(); io.println(y); });
show("present value", func(): void { ?int y = 2; y = some(); io.println(y); });
func inFunction(): void {
    int y = 2;
    y = f();
    io.println(y);
}
show("function", inFunction);
func fromParams(?int p, any q): void {
    int y = 2;
    try { y = p; io.println(y); } catch (Error e) { io.println("nullable param: ${e.message}"); }
    IntOrStr u = 1;
    u = q;
    try { y = u; io.println(y); } catch (Error e) { io.println("union local: ${e.message}"); }
}
fromParams(null, "s");
int top = 1;
try {
    top = h();
    io.println(top);
} catch (Error e) {
    io.println("top level: ${e.message}");
}
`
	want := `nullable: type error: cannot assign null to int
union: type error: cannot assign string to int
nullable alias: type error: cannot assign null to int
union alias: type error: cannot assign string to int
static: type error: cannot assign null to int
static union: type error: cannot assign string to int
method: type error: cannot assign null to int
global: type error: cannot assign null to int
named args: type error: cannot assign null to int
declaration: type error: cannot assign null to int
declaration union: type error: cannot assign string to int
field: cannot assign null to int field Box.n
field this: cannot assign null to int field Box.n
argument: takes expects int for parameter 'v', got null
list element: cannot assign null to list<int>
dict element: cannot assign string to dict<string, int>
null
nullable target: ok
s
union target: ok
4
present value: ok
function: type error: cannot assign null to int
nullable param: type error: cannot assign null to int
union local: type error: cannot assign string to int
top level: type error: cannot assign string to int
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityPartialResultAssignmentsAcrossModules(t *testing.T) {
	donor := `module partial_donor;
import io;

export func maybe(): ?int { return null; }
export func either(): int|string { return "d"; }
`
	main := `import io;
import partial_donor;

int y = 2;
try {
    y = partial_donor.maybe();
    io.println(y);
} catch (Error e) {
    io.println(e.message);
}
try {
    y = partial_donor.either();
    io.println(y);
} catch (Error e) {
    io.println(e.message);
}
`
	want := `type error: cannot assign null to int
type error: cannot assign string to int
`
	ev, vm := parityModuleOutputs(t, map[string]string{"partial_donor.gb": donor}, main)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
