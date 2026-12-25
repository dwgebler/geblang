package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const deferFormsLib = `module dforms;
import io;
export func a(int n): int { io.println("arg ${n}"); return n; }
export func f(int x, int y = 9): void { io.println("f ${x} ${y}"); }
export func over(int x, int y = 9): void { io.println("over int ${x} ${y}"); }
export func over(string x): void { io.println("over string ${x}"); }
export func rest(int x, int ...more): void { io.println("rest ${x} ${more}"); }
export class Base {
    callable held = func(int x, int y = 9): void { io.println("held ${x} ${y}"); };
    func Base(int x, int y = 9) { io.println("Base ${x} ${y}"); }
    func m(int x, int y = 9): void { io.println("m ${x} ${y}"); }
    func o(int x, int y = 9): void { io.println("o int ${x} ${y}"); }
    func o(string x): void { io.println("o string ${x}"); }
    static func s(int x, int y = 9): void { io.println("s ${x} ${y}"); }
}
export class Sub extends Base { func Sub(int x, int y = 9) { parent(0, 0); io.println("Sub ${x} ${y}"); } }
export func recv(Base b): Base { io.println("receiver"); return b; }
export func maybe(?Base b): ?Base { io.println("receiver"); return b; }
`

// deferForms lists callee spellings that all take (int x, int y = 9), with what they print before the call and the call's own label.
var deferForms = []struct{ callee, before, after string }{
	{"f", "", "f"},
	{"(f)", "", "f"},
	{"over", "", "over int"},
	{"L.f", "", "f"},
	{"L.over", "", "over int"},
	{"rebound", "", "f"},
	{"recv(b).m", "receiver\n", "m"},
	{"recv(b).o", "receiver\n", "o int"},
	{"(recv(b).held)", "receiver\n", "held"},
	{"(recv(b).m)", "receiver\n", "m"},
	{"maybe(b)?.m", "receiver\n", "m"},
	{"(maybe(b)?.held)", "receiver\n", "held"},
	{"Base.s", "", "s"},
	{"L.Sub.s", "", "s"},
	{"Base", "", "Base"},
	{"L.Sub", "", "Base 0 0\nSub"},
	{"(func(int x, int y = 9): void { io.println(\"lit ${x} ${y}\"); })", "", "lit"},
}

var deferArguments = []struct{ args, before, after string }{
	{"a(1)", "arg 1\n", " 1 9\n"},
	{"a(1), a(2)", "arg 1\narg 2\n", " 1 2\n"},
	{"x: a(1), y: a(2)", "arg 1\narg 2\n", " 1 2\n"},
	{"y: a(2), x: a(1)", "arg 2\narg 1\n", " 1 2\n"},
	{"...[a(1), a(2)]", "arg 1\narg 2\n", " 1 2\n"},
	{"a(1), ...[a(2)]", "arg 1\narg 2\n", " 1 2\n"},
	{"...{\"y\": a(2), \"x\": a(1)}", "arg 2\narg 1\n", " 1 2\n"},
	{"a(1), ...{\"y\": a(2)}", "arg 1\narg 2\n", " 1 2\n"},
}

var deferPlaces = []struct{ name, open, close string }{
	{"function", "func run(): void {", "}\nrun();"},
	{"method", "class P { func run(): void {", "} }\nclass C extends P {}\nC().run();"},
	{"literal", "let run = func(): void {", "};\nrun();"},
	{"arrow", "let run = () => {", "};\nrun();"},
	{"static", "class P { static func run(): void {", "} }\nP.run();"},
	{"nested", "func outer(): void { func run(): void {", "}\nrun(); }\nouter();"},
	{"field", "class P { any v = (func(): int {", "return 1; })(); }\nP();"},
}

func deferFormsProgram(open, statement, close string) string {
	return "import io;\nimport dforms as L;\nfrom dforms import a, f, over, recv, maybe, Base;\nlet b = L.Sub(0, 0);\nlet rebound = f;\nio.println(\"--\");\n" +
		open + "\n    " + statement + "\n    io.println(\"body\");\n" + close + "\n"
}

func TestParityDeferCalleeAndArgumentForms(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dforms.gb"), []byte(deferFormsLib), 0o644); err != nil {
		t.Fatal(err)
	}
	for i, form := range deferForms {
		for j, args := range deferArguments {
			place := deferPlaces[(i+j)%len(deferPlaces)]
			call := form.callee + "(" + args.args + ")"
			ev, vm := parityOutputsModulesDir(t, dir, deferFormsProgram(place.open, "defer "+call+";", place.close))
			_, ev, _ = strings.Cut(ev, "--\n")
			_, vm, _ = strings.Cut(vm, "--\n")
			if want := form.before + args.before + "body\n" + form.after + args.after; ev != want || vm != want {
				t.Fatalf("defer %s in a %s\nevaluator %q\nvm        %q\nwant      %q", call, place.name, ev, vm, want)
			}
			ev, vm = parityOutputsModulesDir(t, dir, deferFormsProgram(place.open, call+";", place.close))
			_, ev, _ = strings.Cut(ev, "--\n")
			_, vm, _ = strings.Cut(vm, "--\n")
			if want := form.before + args.before + form.after + args.after + "body\n"; ev != want || vm != want {
				t.Fatalf("%s in a %s\nevaluator %q\nvm        %q\nwant      %q", call, place.name, ev, vm, want)
			}
		}
	}
}

func TestParityDeferNullSafeReceiverSkipsTheCall(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
class P { callable held = func(int n): void { io.println("held ${n}"); }; func m(int n): void { io.println("m ${n}"); } }
func a(int n): int { io.println("arg ${n}"); return n; }
func run(?P p): void { defer p?.m(a(1)); defer p?.m(n: a(2)); defer p?.m(...[a(3)]); io.println("body"); }
run(null);
run(P());
`)
	want := "body\narg 1\narg 2\narg 3\nbody\nm 3\nm 2\nm 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityDeferOperandErrorsSurfaceAtTheStatement(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
class P { func P(string s) {} func m(any x): void { io.println("never"); } static func s(any x): void { io.println("never"); } }
func bad(string s): any { throw ValueError(s); }
func f(any x): void { io.println("never"); }
func attempt(callable c): void { try { c(); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); } }
attempt(func(): void { defer io.println("released"); defer f(bad("arg")); io.println("body"); });
attempt(func(): void { defer bad("receiver").m(1); io.println("body"); });
attempt(func(): void { defer P("x").m(bad("method arg")); io.println("body"); });
attempt(func(): void { defer P(bad("ctor arg")).m(1); io.println("body"); });
attempt(func(): void { defer P.s(x: bad("static arg")); io.println("body"); });
attempt(func(): void { defer P(...[bad("spread")]); io.println("body"); });
attempt(func(): void { P p = P("x"); defer (p.nothing)(1); io.println("body"); });
`)
	want := "released\nValueError arg\nValueError receiver\nValueError method arg\nValueError ctor arg\nValueError static arg\nValueError spread\n"
	if !strings.HasPrefix(ev, want) || strings.Contains(ev, "body") || ev != vm {
		t.Fatalf("evaluator %q\nvm        %q\nwant prefix %q", ev, vm, want)
	}
}

func TestParityDeferTraceNamesTheDeferStatement(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
class P {
    func m(string s): void { throw ValueError(s); }
}
func run(callable held): void {
    defer
        held("literal");
    defer P()
        .m(
            "method");
    io.println("body");
}
func attempt(callable c): void {
    try { c(func(string s): void { throw ValueError(s); }); } catch (Error e) { io.println(e.message + " " + ["${f.function()}:${f.line()}" for f in e.stackTrace().frames()].join(" ")); }
}
attempt(run);
attempt(func(callable held): void {
    defer
        held("x");
    io.println("body");
});
`)
	want := "body\nmethod P.m:4 run:9 attempt:15 <top level>:17\nbody\nx <closure>:15 <closure>:19 attempt:15 <top level>:18\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityDeferInModuleInitBlockRunsWhenTheBlockEnds(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dinit.gb"), []byte("module dinit;\nimport io;\ninit { defer io.println(\"init defer\"); io.println(\"init\"); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, "import io;\ndefer io.println(\"main defer\");\nimport dinit;\nio.println(\"main\");\n")
	if want := "init\ninit defer\nmain\nmain defer\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityNamedArgumentsRunInSourceOrder(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
func a(int n): int { io.println("arg ${n}"); return n; }
func f(int x, int y, int z = 7): void { io.println("f ${x} ${y} ${z}"); }
class P {
    int x; int y;
    func P(int x, int y) { this.x = x; this.y = y; }
    func m(int x, int y): void { io.println("m ${x} ${y}"); }
    static func s(int x, int y): void { io.println("s ${x} ${y}"); }
}
class C extends P { func C() { parent(y: a(1), x: a(2)); io.println("C ${this.x} ${this.y}"); } }
f(y: a(1), x: a(2));
f(a(1), z: a(2), y: a(3));
C().m(y: a(1), x: a(2));
P.s(y: a(1), x: a(2));
io.println("${P(y: a(1), x: a(2)).x}");
for (i in 1..2) { f(y: a(i), x: f2(n: a(i + 1), m: a(i + 2))); }
func f2(int m, int n): int { return m * 10 + n; }
func tail(int n): void { if (n > 0) { return tail2(y: a(n), x: a(n - 1)); } }
func tail2(int x, int y): void { io.println("tail ${x} ${y}"); }
tail(3);
`)
	want := "arg 1\narg 2\nf 2 1 7\narg 1\narg 2\narg 3\nf 1 3 2\narg 1\narg 2\nC 2 1\narg 1\narg 2\nm 2 1\narg 1\narg 2\ns 2 1\narg 1\narg 2\n2\n" +
		"arg 1\narg 2\narg 3\nf 32 1 7\narg 2\narg 3\narg 4\nf 43 2 7\narg 3\narg 2\ntail 2 3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityDictSpreadConstructionMatchesTheEvaluator(t *testing.T) {
	ev, vm := parityOutputs(t, `
import io;
class None_ {}
class Empty { func Empty() { io.println("Empty"); } }
class One { func One(int a, string b = "q") { io.println("One ${a} ${b}"); } }
class Sub extends One { func Sub() { parent(...{"a": "s"}); } }
func attempt(callable c): void { try { c(); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); } }
dict<string, any> d = {"a": 1, "k": 2};
attempt(func(): void { Empty(...d); });
attempt(func(): void { One(...d); });
attempt(func(): void { None_(...d); });
attempt(func(): void { One(...[1], zz: 2); });
attempt(func(): void { One(...{"a": "s"}); });
attempt(func(): void { One(...{"b": "s"}); });
attempt(func(): void { Sub(); });
attempt(func(): void { defer Empty(...d); io.println("body"); });
`)
	if ev != vm || !strings.HasPrefix(ev, "Empty\nOne 1 q\n") || !strings.HasSuffix(ev, "body\nEmpty\n") {
		t.Fatalf("evaluator %q\nvm        %q", ev, vm)
	}
}
