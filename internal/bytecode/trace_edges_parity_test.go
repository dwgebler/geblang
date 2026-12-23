package bytecode_test

import (
	"strings"
	"testing"
)

const traceEdgesCaught = `import io;
import errors;
func boom(int x): int { throw ValueError("b"); }
func gen(): generator<int> {
  yield boom(1);
}
func outerGen(): generator<int> {
  for (v in gen()) { yield v; }
}
func lazyZero(): generator<int> {
  any z = 0;
  yield 1 / z;
}
async func task(): int { return boom(2); }
func inFunc(): void {
  for (y in gen()) {}
}
func show(string l, Error e): void { io.println("${l} ${errors.frames(e)}"); }
try { for (y in gen()) {} } catch (ValueError e) { show("loop", e); }
try { inFunc(); } catch (ValueError e) { show("func", e); }
try { for (y in outerGen()) {} } catch (ValueError e) { show("nested", e); }
try { for (y in lazyZero()) {} } catch (Error e) { show("fault", e); }
try { any g = gen(); g.next(); } catch (ValueError e) { show("next", e); }
try { let l = [x for x in gen()]; } catch (ValueError e) { show("comp", e); }
try { await task(); } catch (ValueError e) { show("await", e); }
any z = 0;
try {
  let q = 1 +
    10 / z;
} catch (Error e) { io.println("top ${errors.frames(e)} ${errors.hasStackTrace(e)} [${e.stackTrace().toString()}]"); }
try { throw ValueError("t"); } catch (Error e) { show("throw", e); }
let fresh = ValueError("fresh");
io.println("fresh ${errors.hasStackTrace(fresh)} ${errors.frames(fresh)}");
`

func TestTraceEdgesParity(t *testing.T) {
	ev, vm := parityOutputs(t, traceEdgesCaught)
	if ev != vm {
		t.Fatalf("trace edges diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		`loop [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "gen", "line": 5, "module": "", "file": null}, {"function": "<top level>", "line": 19, "module": "", "file": null}]`,
		`func [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "gen", "line": 5, "module": "", "file": null}, {"function": "inFunc", "line": 16, "module": "", "file": null}, {"function": "<top level>", "line": 20, "module": "", "file": null}]`,
		`nested [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "gen", "line": 5, "module": "", "file": null}, {"function": "outerGen", "line": 8, "module": "", "file": null}, {"function": "<top level>", "line": 21, "module": "", "file": null}]`,
		`fault [{"function": "lazyZero", "line": 12, "module": "", "file": null}, {"function": "<top level>", "line": 22, "module": "", "file": null}]`,
		`next [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "gen", "line": 5, "module": "", "file": null}, {"function": "<top level>", "line": 23, "module": "", "file": null}]`,
		`comp [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "gen", "line": 5, "module": "", "file": null}, {"function": "<top level>", "line": 24, "module": "", "file": null}]`,
		`await [{"function": "boom", "line": 3, "module": "", "file": null}, {"function": "task", "line": 14, "module": "", "file": null}, {"function": "<top level>", "line": 25, "module": "", "file": null}]`,
		`top [{"function": "<top level>", "line": 29, "module": "", "file": null}] true [  at <top level> (line 29)]`,
		`throw [{"function": "<top level>", "line": 31, "module": "", "file": null}]`,
		`fresh false []`,
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

func TestTraceEdgesUncaughtParity(t *testing.T) {
	cases := map[string]string{
		"generator loop": "func boom(int x): int { throw ValueError(\"b\"); }\nfunc gen(): generator<int> {\n  yield boom(1);\n}\nfor (y in gen()) {}\n",
		"task await":     "func boom(int x): int { throw ValueError(\"b\"); }\nasync func task(): int { return boom(2); }\nfunc run(): void {\n  await task();\n}\nrun();\n",
	}
	wants := map[string]string{
		"generator loop": "  at boom (line 1)\n  at gen (line 3)\n  at <top level> (line 5)",
		"task await":     "  at boom (line 1)\n  at task (line 2)\n  at run (line 4)\n  at <top level> (line 6)",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			ev, vm := uncaughtOnBothBackends(t, source)
			if ev != vm {
				t.Fatalf("uncaught render diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
			}
			if !strings.HasSuffix(vm, wants[name]) {
				t.Fatalf("render:\n%s\nwant suffix:\n%s", vm, wants[name])
			}
		})
	}
}

func TestTraceEdgesCrossModuleParity(t *testing.T) {
	modules := map[string]string{
		"gens": `module gens;
func boom(int x): int {
    throw ValueError("donor");
}
export func values(): generator<int> {
    yield boom(1);
}
export async func later(): int {
    return boom(2);
}
export class Feed {
    func items(): generator<int> {
        yield boom(3);
    }
}
`,
	}
	for name, main := range map[string]string{
		"function": "import gens;\nfor (v in gens.values()) {}\n",
		"method":   "import gens;\nclass Sub extends gens.Feed {}\nfunc drain(): void {\n  for (v in Sub().items()) {}\n}\ndrain();\n",
		"task":     "import gens;\nawait gens.later();\n",
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, main)
			if ev != vm {
				t.Fatalf("cross-module trace diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
			}
			if strings.Contains(vm, "at <top level>\n") || strings.HasSuffix(vm, "at <top level>") {
				t.Fatalf("top level lost its line:\n%s", vm)
			}
		})
	}
}
