package bytecode_test

import (
	"strings"
	"testing"
)

const planShapes = `
export interface Sized { func size(int a, int b): int; func size(string a, int b): int; func half(int a): int { return a // 2; } }
export class Base implements Sized {
	int z = 0;
	func size(int a, int b): int { return a * 100 + b; }
	func size(string a, int b): int { return -b; }
	func put(int a, int b): string { return "int ${a} ${b}"; }
	func put(string a, int b): string { return "string ${a} ${b}"; }
	func put(float a, int b): string { return "float ${a} ${b}"; }
	func put(Base a, int b): string { return "base ${b}"; }
	func one(int first, any second): string { return "${first} ${second}"; }
	func rest(int a, int b = 7): string { return "${a} ${b}"; }
	func rest(string a, list<int> b = [1]): string { b.push(2); return "${a} ${b}"; }
	func fails(int a, int b): int { throw ValueError("no ${a} ${b}"); }
	func fails(string a, int b): int { return b; }
	func grow(int a, list<int> b = []): string { b.push(a); return "${b}"; }
	func grow(string a, list<int> b = []): string { b.push(0); return "${b}"; }
	func scale(float a, int b): string { return "${a * 2} ${typeof(a)}"; }
	func scale(string a, int b): string { return a; }
	static func made(int a, int b): string { return "int ${a} ${b}"; }
	static func made(string a, int b): string { return "string ${a} ${b}"; }
	static func only(int a, float b): string { return "${a} ${typeof(b)}"; }
}
export class Child extends Base {
	func put(int a, int b): string { return "child ${a} ${b}"; }
	func up(any a, int b): string { return parent.put(b: b, a: a); }
	func upAll(dict<string, any> given): string { return parent.put(...given); }
}
export class Holder<T> {
	T held;
	func Holder(T held) { this.held = held; }
	func swap(T a, int b): string { return "held ${typeof(a)} ${b}"; }
	func swap(string a, int b, int c): string { return "three ${a} ${b} ${c}"; }
	func filled(int a, T b = 3): string { return "${a} ${b}"; }
	func same<U>(U a, T b): string { return "${typeof(a)} ${typeof(b)}"; }
}
export enum Mode {
	On, Off;
	func pick(int a, int b): string { return "int ${a} ${b}"; }
	func pick(string a, int b): string { return "string ${a} ${b}"; }
}
export func free(int a, int b): string { return "int ${a} ${b}"; }
export func free(string a, int b): string { return "string ${a} ${b}"; }
`

func TestCallSites_KeepChoosingByReceiverAndArguments(t *testing.T) {
	modules := map[string]string{"shapes.gb": "module shapes;\n" + planShapes}
	const imported = "import io;\nfrom shapes import Sized, Base, Child, Holder, Mode, free;\n"
	local := "import io;\n" + strings.ReplaceAll(planShapes, "export ", "")
	const values = "list<any> values = [1, \"s\", 2.5f, Base(), 3, 9007199254740993, \"t\"];\nlist<Base> objects = [Base(), Child()];\n"
	const loop = "for (o in objects) { for (v in values) { io.println(o.put(%)); } }"
	const chosen = `int 1 2
string s 2
float 2.5 2
base 2
int 3 2
int 9007199254740993 2
string t 2
child 1 2
string s 2
float 2.5 2
base 2
child 3 2
child 9007199254740993 2
string t 2
`
	for name, tc := range map[string]struct{ body, want string }{
		"method by position":   {strings.Replace(loop, "%", "v, 2", 1), chosen},
		"method by name":       {strings.Replace(loop, "%", "b: 2, a: v", 1), chosen},
		"method by list":       {strings.Replace(loop, "%", "...[v, 2]", 1), chosen},
		"method by dict":       {strings.Replace(loop, "%", `...{"b": 2, "a": v}`, 1), chosen},
		"names in other cases": {`for (v in [1, "s"]) { io.println(Base().put(B: 2, A: v)); }`, "int 1 2\nstring s 2\n"},
		"parent": {`let c = Child(); for (v in [1, "s", 2.5f]) { io.println(c.up(v, 4)); io.println(c.upAll({"b": 5, "a": v})); }`,
			"int 1 4\nint 1 5\nstring s 4\nstring s 5\nfloat 2.5 4\nfloat 2.5 5\n"},
		"static": {`for (v in [1, "s", 2]) { io.println(Base.made(v, 1)); io.println(Base.made(b: 2, a: v)); io.println(Child.made(...[v, 3])); io.println(Child.made(...{"b": 4, "a": v})); }`,
			"int 1 1\nint 1 2\nint 1 3\nint 1 4\nstring s 1\nstring s 2\nstring s 3\nstring s 4\nint 2 1\nint 2 2\nint 2 3\nint 2 4\n"},
		"a literal still widens": {`for (i in [1, 2]) { io.println(Base.only(i, 3)); io.println(Base.only(b: 4, a: i)); }`, "1 float\n1 float\n2 float\n2 float\n"},
		"interface": {`for (s in objects) { Sized z = s; for (v in [1, "s"]) { io.println(z.size(b: 2, a: v)); io.println(z.size(v, 3)); io.println(z.half(...{"a": 9})); } }`,
			"102\n103\n4\n-2\n-3\n4\n102\n103\n4\n-2\n-3\n4\n"},
		"default values": {`for (v in [1, "s", 2, "t"]) { io.println(Base().rest(a: v)); io.println(Base().rest(...{"a": v})); }`,
			"1 7\n1 7\ns [1, 2]\ns [1, 2]\n2 7\n2 7\nt [1, 2]\nt [1, 2]\n"},
		"empty list as a default": {`for (v in [1, "s", 2]) { io.println(Base().grow(a: v)); io.println(Base().grow(...{"a": v})); }`,
			"[1]\n[1]\n[0]\n[0]\n[2]\n[2]\n"},
		"literals that take turns": {`for (first in [true, false, true]) { io.println(Base().scale(first ? 1 : 2, 3)); io.println(Base().scale(b: 3, a: first ? 1 : 2)); }`,
			"2 float\n2 float\n4 float\n4 float\n2 float\n2 float\n"},
		"default of the wrong type": {`for (h in [Holder<int>(1), Holder<string>("s"), Holder<int>(1)] as list<any>) { try { io.println(h.filled(a: 1)); } catch (Error e) { io.println(e.message); } }`,
			"1 3\nHolder.filled expects string for parameter 'b', got int as its default value\n1 3\n"},
		"enum": {`for (m in [Mode.On, Mode.Off]) { for (v in [1, "s"]) { io.println(m.pick(v, 1)); io.println(m.pick(b: 2, a: v)); io.println(m.pick(...{"b": 3, "a": v})); } }`,
			strings.Repeat("int 1 1\nint 1 2\nint 1 3\nstring s 1\nstring s 2\nstring s 3\n", 2)},
		"function": {`for (v in [1, "s", 2]) { io.println(free(v, 1)); io.println(free(b: 2, a: v)); io.println(free(...{"b": 3, "a": v})); }`,
			"int 1 1\nint 1 2\nint 1 3\nstring s 1\nstring s 2\nstring s 3\nint 2 1\nint 2 2\nint 2 3\n"},
		"generic class": {`Holder<int> h = Holder<int>(1); Holder<float> f = Holder<float>(1.5f); for (i in [1, 2]) { io.println(h.swap(b: 2, a: i)); io.println(h.swap(i, 2)); io.println(f.swap(b: 2, a: 1.5f)); io.println(h.same("x", i)); io.println(h.same(b: i, a: "x")); }`,
			strings.Repeat("held int 2\nheld int 2\nheld float 2\nstring int\nstring int\n", 2)},
		"generic class keeps checking": {`Holder<int> h = Holder<int>(1); for (v in [1, "s"] as list<any>) { try { io.println(h.swap(b: 2, a: v)); } catch (Error e) { io.println("refused"); } }`,
			"held int 2\nrefused\n"},
		"method value": {`for (o in objects) { let put = o.put; for (v in [1, "s"]) { io.println(put(v, 1)); io.println(put(b: 2, a: v)); io.println(put(...{"b": 3, "a": v})); } }`,
			"int 1 1\nint 1 2\nint 1 3\nstring s 1\nstring s 2\nstring s 3\nchild 1 1\nchild 1 2\nchild 1 3\nstring s 1\nstring s 2\nstring s 3\n"},
		"errors after a good call": {`for (v in ["s", 1, "t"]) { try { io.println("${Base().fails(b: 2, a: v)}"); } catch (Error e) { io.println(e.message); } } for (v in [1, true, 2] as list<any>) { try { io.println(free(b: 2, a: v)); } catch (Error e) { io.println("refused"); } }`,
			"2\nno 1 2\n2\nint 1 2\nrefused\nint 2 2\n"},
		"an argument every overload types alike": {`for (v in [1, "s", 2] as list<any>) { try { io.println(free(b: v, a: 1)); } catch (Error e) { io.println("refused"); } }`,
			"int 1 1\nrefused\nint 1 2\n"},
	} {
		for form, prelude := range map[string]string{"local": local, "imported": imported} {
			t.Run(name+"/"+form, func(t *testing.T) {
				evaluated, compiled := parityModuleOutputs(t, modules, prelude+values+tc.body)
				if evaluated != tc.want {
					t.Fatalf("evaluator printed %q, want %q", evaluated, tc.want)
				}
				if compiled != tc.want {
					t.Fatalf("vm printed %q, want %q", compiled, tc.want)
				}
			})
		}
	}
}

func TestCallSites_LeaveAnIntegerToTheImportedAncestorThatTakesIt(t *testing.T) {
	modules := map[string]string{"far.gb": `module far;
export class Far {
	func take(int a, int b): string { return "far int ${a} ${b}"; }
	static func made(int a, int b): string { return "far int ${a} ${b}"; }
}
`}
	const source = `import io;
from far import Far;
class Near extends Far {
	func take(float a, int b): string { return "near float ${a} ${b}"; }
	static func made(float a, int b): string { return "near float ${a} ${b}"; }
}
class Last extends Near { func up(any a): string { return parent.take(b: 3, a: a); } }
for (v in [1, 2.5f, 2] as list<any>) {
	io.println(Near().take(v, 1));
	io.println(Near().take(b: 2, a: v));
	io.println(Near().take(...{"b": 3, "a": v}));
	io.println(Last().up(v));
	io.println(Near.made(v, 1));
	io.println(Last.made(b: 2, a: v));
}
for (i in [1, 2]) { io.println(Near().take(5, i)); io.println(Near().take(b: i, a: 5)); }
`
	const want = `far int 1 1
far int 1 2
far int 1 3
far int 1 3
far int 1 1
far int 1 2
near float 2.5 1
near float 2.5 2
near float 2.5 3
near float 2.5 3
near float 2.5 1
near float 2.5 2
far int 2 1
far int 2 2
far int 2 3
far int 2 3
far int 2 1
far int 2 2
far int 5 1
far int 5 1
far int 5 2
far int 5 2
`
	evaluated, compiled := parityModuleOutputs(t, modules, source)
	if evaluated != want {
		t.Fatalf("evaluator printed %q, want %q", evaluated, want)
	}
	if compiled != want {
		t.Fatalf("vm printed %q, want %q", compiled, want)
	}
}

func TestCallSites_FailWithTheSameTraceOnEveryCall(t *testing.T) {
	modules := map[string]string{"far.gb": `module far;
export class Far {
	func fail(int a, int b): int {
		throw ValueError("far ${a}");
	}
	func fail(string a, int b): int { return b; }
}
`}
	const source = `import io;
from far import Far;
class Near {
	func fail(int a, int b): int {
		throw ValueError("near ${a}");
	}
	func fail(string a, int b): int { return b; }
}
func lines(any host, any v, int form): list<int> {
	try {
		if (form == 0) { host.fail(v, 1); }
		if (form == 1) { host.fail(b: 1, a: v); }
		if (form == 2) { host.fail(...{"b": 1, "a": v}); }
	} catch (Error e) {
		list<int> found = [];
		for (frame in e.stackTrace().frames()) { found.push(frame.line()); }
		return found;
	}
	return [];
}
for (host in [Near(), Far()]) {
	for (form in [0, 1, 2]) {
		for (v in [1, "s", 2] as list<any>) { io.println(lines(host, v, form)); }
	}
}
`
	evaluated, compiled := parityModuleOutputs(t, modules, source)
	if evaluated != compiled {
		t.Fatalf("evaluator printed %q, vm printed %q", evaluated, compiled)
	}
	if want := 18; strings.Count(compiled, "\n") != want || strings.Count(compiled, "[]") != 6 {
		t.Fatalf("vm printed %q, want %d traces of which 6 are empty", compiled, want)
	}
}

func TestCallSites_ApplyTheTypeArgumentsWrittenAtEachCall(t *testing.T) {
	modules := map[string]string{"far.gb": `module far;
export class Far {
	func name<T>(any a, int b): string { return "${T} ${a instanceof T} ${b}"; }
	func held<T>(T a, int b): string { return "${typeof(a)} ${T} ${b}"; }
	func held<T>(T a, string b): string { return "text ${T}"; }
}
`}
	const source = `import io;
from far import Far;
class Near {
	func name<T>(any a, int b): string { return "${T} ${a instanceof T} ${b}"; }
	func held<T>(T a, int b): string { return "${typeof(a)} ${T} ${b}"; }
	func held<T>(T a, string b): string { return "text ${T}"; }
}
func ask<U>(any host, any v): string {
	try {
		return "${host.name<U>(v, 1)}, ${host.name<U>(...[v, 2])}, ${host.name<U>(b: 3, a: v)}, ${host.held<U>(v, 4)}, ${host.held<U>(...{"b": 5, "a": v})}, ${host.held<U>(v, "x")}";
	} catch (Error e) { return e.message; }
}
for (host in [Near(), Far()]) {
	for (round in [1, 2]) {
		io.println(ask<int>(host, round));
		io.println(ask<string>(host, round));
		io.println(ask<string>(host, "s"));
		io.println(ask<float>(host, 2.5f));
	}
}
`
	want := ""
	for _, host := range []string{"Near", "Far"} {
		for range 2 {
			want += "int true 1, int true 2, int true 3, int int 4, int int 5, text int\n" +
				host + ".held expects string for parameter 'a', got int\n" +
				"string true 1, string true 2, string true 3, string string 4, string string 5, text string\n" +
				"float true 1, float true 2, float true 3, float float 4, float float 5, text float\n"
		}
	}
	evaluated, compiled := parityModuleOutputs(t, modules, source)
	if evaluated != want {
		t.Fatalf("evaluator printed %q, want %q", evaluated, want)
	}
	if compiled != want {
		t.Fatalf("vm printed %q, want %q", compiled, want)
	}
}
