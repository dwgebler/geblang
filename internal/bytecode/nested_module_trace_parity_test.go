package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nestedTraceLib = `module lib;
export func deco(any f): any { return func(any ... a): any { return f(...a); }; }
export func call(any f, any n): any { return f(n); }
export func each(any f, any n): any { return [n].map(f)[0]; }
export func again(any f, any n): any { try { return f(n); } catch (Error e) { throw e; } }
export func later(any f, any n): any { defer f(n); return 0; }
export func gen(any f, any n): generator<any> { yield f(n); }
export class W {
    any v;
    func W(any f = null, any n = null) { if (f != null) { this.v = f(n); } }
    func call(any f, any n): any { return f(n); }
    static func st(any f, any n): any { return f(n); }
}
`

const nestedTraceBody = `class Box {
    func m(int n): any { return go(n); }
    static func s(int n): any { return go(n); }
}
class Made { func Made(int n) { go(n); } }
class Invokable { func __invoke(int n): any { return go(n); } }
func plain(int n): any { return go(n); }
@deco func decorated(int n): any { return go(n); }
func go(int n): any {
    if (n == 2) { LAST }
    return VIA;
}
`

func TestNestedModuleTrace_LibraryEnteredAgain_ListsEachCallOnce(t *testing.T) {
	vias := []string{"lib.call(F, X)", "lib.each(F, X)", "lib.again(F, X)", "lib.later(F, X)", "lib.gen(F, X).next()", "lib.W().call(F, X)", "lib.W.st(F, X)", "lib.W(F, X)"}
	callbacks := []string{"plain", "decorated", "Box().m", "Box.s", "Made", "Invokable()", "func(int a): any { return go(a); }"}
	for _, via := range vias {
		for _, callback := range callbacks {
			call := func(arg string) string {
				return strings.NewReplacer("F", callback, "X", arg).Replace(via)
			}
			for _, last := range []string{`throw RuntimeError("x");`, `return ` + call(`"bad"`) + `;`} {
				if callback == "decorated" && via == "lib.W().call(F, X)" && last[0] == 'r' {
					continue // ISSUE-079
				}
				body := "import lib;\nfrom lib import deco;\n" + strings.NewReplacer("LAST", last, "VIA", call("n + 1")).Replace(nestedTraceBody)
				for name, files := range map[string][2]string{
					"entry script": {"", body + "go(0);\n"},
					"module":       {"module home;\n" + body + "export func start(): void { go(0); }\n", "import home;\nhome.start();\n"},
				} {
					dir := t.TempDir()
					for file, source := range map[string]string{"lib.gb": nestedTraceLib, "home.gb": files[0]} {
						if err := os.WriteFile(filepath.Join(dir, file), []byte(source), 0o644); err != nil {
							t.Fatal(err)
						}
					}

					ev, vm := depthLimitOutputs(t, dir, files[1], 1000)

					if !strings.Contains(ev, "at <top level>") {
						t.Fatalf("%s, %s with %s: evaluator output has no trace: %s", name, via, callback, ev)
					}
					if ev != vm {
						t.Fatalf("%s, %s with %s, %s:\nevaluator: %s\nvm: %s", name, via, callback, last, ev, vm)
					}
				}
			}
		}
	}
}
