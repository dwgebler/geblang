package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const traceLinesLib = `module lib;
export func each(any f, any n): any {
    return [n].map(f)[0];
}
export func later(any f, any n): any {
    defer f(n);
    return 0;
}
export class Steps {
    any f;
    any n;
    bool over = false;
    func Steps(any f, any n) { this.f = f; this.n = n; }
    func __iter(): any { return this; }
    func __done(): bool { return this.over; }
    func __next(): any {
        this.over = true;
        return (this.f)(this.n);
    }
}
export func walk(any f, any n): any {
    for (x in Steps(f, n)) { return x; }
    return 0;
}
export func twoArgs(any f, any n): any {
    return f(n, n);
}
export func badType(any f, any n): any {
    return f("bad");
}
export func noArgs(any f, any n): any {
    return f();
}
export func unknownName(any f, any n): any {
    return f(n: 1, zzz: 2);
}
export func spreadThree(any f, any n): any {
    return f(...[1, 2, 3]);
}
export func throwing(any f, any n): any {
    return f(n) + missing(n);
}
func missing(any n): any {
    throw ValueError("library failure");
}
`

const traceLinesBody = `import io;
import reflect;
import lib;
class Box {
    func m(int n): any { return n; }
    static func s(int n): any { return n; }
}
class Inv { func __invoke(int n): any { return n; } }
func plain(int n): any { return n; }
func ovl(int n): any { return n; }
func ovl(int a, int b, int c, int d): any { return a; }
func report(): void {
    any subject = SUBJECT;
    for (outer in [lib.each, lib.later, lib.walk]) {
        for (target in [lib.twoArgs, lib.badType, lib.noArgs, lib.unknownName, lib.spreadThree, lib.throwing]) {
            try {
                outer(func(any n): any { return target(subject, n); }, 1);
                io.println("no error");
            } catch (Error e) {
                io.println("${e.class}: ${e.message}");
                io.println(e.stackTrace().toString());
            }
        }
    }
}
`

func TestNestedModuleTrace_ErrorInALibraryEnteredAgain_HasTheFailingLine(t *testing.T) {
	subjects := []string{"plain", "ovl", "Box().m", "Box.s", `reflect.method(Box(), "m")`, `reflect.staticMethod(Box, "s")`, `reflect.function("plain")`, "func(int n): any { return n; }"}
	for _, subject := range subjects {
		body := strings.Replace(traceLinesBody, "SUBJECT", subject, 1)
		for name, files := range map[string][2]string{
			"entry script": {"", body + "report();\n"},
			"module":       {"module home;\n" + body + "export func start(): void { report(); }\n", "import home;\nhome.start();\n"},
		} {
			dir := t.TempDir()
			for file, text := range map[string]string{"lib.gb": traceLinesLib, "home.gb": files[0]} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			ev, vm := depthLimitOutputs(t, dir, files[1], 1000)

			if !strings.Contains(ev, "at throwing (lib.gb:41)") || !strings.Contains(ev, "at <top level>") {
				t.Fatalf("%s, %s: evaluator trace lacks the failing library line: %s", name, subject, ev)
			}
			if ev != vm {
				t.Fatalf("%s, %s:\nevaluator: %s\nvm: %s", name, subject, ev, vm)
			}
		}
	}
}

const boundaryTraceLib = `module lib;
import io;
export func deco(any f): any { return func(any ...a): any { return f(...a); }; }
export func each(any f, any n): any { return [n].map(f)[0]; }
export func later(any f, any n): any { defer f(n); return 0; }
@deco
export func wrapped(any f, any n): any { return f(n); }
func fail(): void { throw ValueError("inner"); }
export class Res {
    func ~Res() { try { fail(); } catch (Error e) { io.println(e.stackTrace().toString()); } }
}
export class Loud { func ~Loud() { fail(); } }
export class Hop { func down(int n): int { return 1 + this.down(n + 1); } }
export class HopEnd { func down(int n): int { if (n == 0) { fail(); } return 1 + this.down(n - 1); } }
`

const boundaryTraceBody = `import io;
import lib;
class Inv { func __invoke(int n): any { return go(n); } }
class Mine extends lib.Res {}
class Own extends lib.Res { func ~Own() { parent(); } }
class Bad extends lib.Loud {}
class Sub extends lib.Hop {}
class SubEnd extends lib.HopEnd {}
func plain(int n): any { return go(n); }
func ovl(int n): any { return go(n); }
func ovl(string s, int k): any { return s; }
func go(int n): any { VIA }
func kill(any o): void { del o; }
func start(): void {
    try { io.println(RUN); } catch (Error e) { io.println(e.message); io.println(e.stackTrace().toString()); }
}
`

func TestModuleBoundaryTrace_EveryEntry_ListsEachCallOnce(t *testing.T) {
	down := func(via string) string {
		return `if (n == 0) { throw ValueError("bottom"); } return ` + via + `;`
	}
	units := []struct {
		name, via, run string
		limit          int
		want           string
	}{
		{"overloaded in map", down("lib.each(ovl, n - 1)"), "go(3)", 1000, "at each (lib.gb:4)"},
		{"overloaded in defer", down("lib.later(ovl, n - 1)"), "go(3)", 1000, "at later (lib.gb:5)"},
		{"no matching overload in map", `return lib.each(ovl, true);`, "go(3)", 1000, "at each (lib.gb:4)"},
		{"no matching overload in defer", `return lib.later(ovl, true);`, "go(3)", 1000, "at later (lib.gb:5)"},
		{"decorated function", down("lib.wrapped(plain, n - 1)"), "go(3)", 1000, "at wrapped (lib.gb:7)"},
		{"foreign destructor", "return 0;", "kill(lib.Res())", 1000, "at kill (line 13)"},
		{"inherited foreign destructor", "return 0;", "kill(Mine())", 1000, "at kill (line 13)"},
		{"explicit parent destructor", "return 0;", "kill(Own())", 1000, "at Own.~Own (line 5)"},
		{"failing foreign destructor", "return 0;", "kill(Bad())", 1000, "at kill (line 13)"},
		{"depth limit through a decorated function", "return lib.wrapped(plain, n + 1);", "go(0)", 41, "at wrapped (lib.gb:7)"},
		{"depth limit through map", "return lib.each(plain, n + 1);", "go(0)", 41, "at each (lib.gb:4)"},
		{"depth limit through an object in map", "return lib.each(Inv(), n + 1);", "go(0)", 41, "at each (lib.gb:4)"},
		{"depth limit through an overloaded map", "return lib.each(ovl, n + 1);", "go(0)", 41, "at each (lib.gb:4)"},
		{"depth limit through an inherited method", "return Sub().down(0);", "go(0)", 41, "at Hop.down (lib.gb:13)"},
		{"error through an inherited method", "return SubEnd().down(5);", "go(0)", 1000, "at HopEnd.down (lib.gb:14)"},
	}
	for _, unit := range units {
		body := strings.NewReplacer("VIA", unit.via, "RUN", unit.run).Replace(boundaryTraceBody)
		for name, files := range map[string][2]string{
			"entry script": {"", body + "start();\n"},
			"module":       {"module home;\n" + strings.Replace(body, "func start", "export func start", 1), "import home;\nhome.start();\n"},
		} {
			limits := []int{unit.limit}
			if unit.limit < 100 {
				limits = []int{unit.limit, unit.limit + 1, unit.limit + 2, unit.limit + 3}
			}
			for _, limit := range limits {
				dir := t.TempDir()
				for file, text := range map[string]string{"lib.gb": boundaryTraceLib, "home.gb": files[0]} {
					if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
						t.Fatal(err)
					}
				}

				ev, vm := depthLimitOutputs(t, dir, files[1], limit)

				if name == "entry script" && !strings.Contains(ev, unit.want) {
					t.Fatalf("%s: evaluator lacks %q: %s", unit.name, unit.want, ev)
				}
				if ev != vm {
					t.Errorf("%s, %s, limit %d:\nevaluator: %s\nvm: %s", name, unit.name, limit, ev, vm)
				}
			}
		}
	}
}
