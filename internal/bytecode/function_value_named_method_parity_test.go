package bytecode_test

import "testing"

const functionValueNamedMethodModule = `module fvlib;
export func g(int a): int { return a; }
export func h(int a): int { return a; }
export func h(string a): string { return a; }
export class K { func m(int a): int { return a; } }
export func mk(): func(int): int { return func(int a): int { return a; }; }
`

const functionValueNamedMethodProgram = `import io;
import math;
import fvlib;
func run(string label, func(): void body): void {
    try {
        body();
    } catch (RuntimeError e) {
        io.println("${label}: ${e.message}");
    }
}
func side(string tag): int {
    io.println("eval ${tag}");
    return 1;
}
func deco(func fn): func { return fn; }
@deco
func decorated(int a): int { return a; }
func f(int a): int { return a; }
func o(int a): int { return a; }
func o(string a): string { return a; }
class C { func m(int a): int { return a; } }
dict<string, any> cases = {
    "function": f,
    "overloaded": o,
    "bound method": C().m,
    "closure": func(int a): int { return a; },
    "native": math.abs,
    "decorated": decorated,
    "module function": fvlib.g,
    "module overloaded": fvlib.h,
    "module bound method": fvlib.K().m,
    "module closure": fvlib.mk()
};
for (string label in cases.keys()) {
    any value = cases[label];
    run("${label} positional", func(): void { value.nosuch(side("p")); });
    run("${label} named", func(): void { value.nosuch(a: side("n")); });
}
`

func TestNamedMethodCallOnFunctionValueIsUnknownMethodParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"fvlib.gb": functionValueNamedMethodModule}, functionValueNamedMethodProgram)
	want := ""
	for _, label := range []string{"function", "overloaded", "bound method", "closure", "native", "decorated", "module function", "module overloaded", "module bound method", "module closure"} {
		want += "eval p\n" + label + " positional: unknown method func.nosuch\n"
		want += "eval n\n" + label + " named: unknown method func.nosuch\n"
	}
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
