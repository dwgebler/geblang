package bytecode_test

import "testing"

const functionValueInvokeModule = `module fvinv;
export func g(int a): int { return a + 1; }
export func h(int a): int { return a + 2; }
export func h(string a): string { return a; }
export class K { func m(int a): int { return a + 3; } }
export func mk(): func(int): int { return func(int a): int { return a + 4; }; }
`

const functionValueInvokeProgram = `import io;
import math;
import fvinv;
func run(string label, func(): any body): void {
    try {
        io.println("${label}: ${body()}");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
func deco(func fn): func { return fn; }
@deco
func decorated(int a): int { return a + 5; }
func f(int a, int b = 10): int { return a + b; }
func o(int a): int { return a + 7; }
func o(string a): string { return a; }
class C { func m(int a): int { return a + 8; } }
dict<string, any> cases = {
    "function": f,
    "overloaded": o,
    "bound method": C().m,
    "closure": func(int a): int { return a + 9; },
    "native": math.abs,
    "decorated": decorated,
    "module function": fvinv.g,
    "module overloaded": fvinv.h,
    "module bound method": fvinv.K().m,
    "module closure": fvinv.mk()
};
for (string label in cases.keys()) {
    any value = cases[label];
    run("${label} positional", func(): any { return value.__invoke(-2); });
    run("${label} named", func(): any { return value.__invoke(a: -2); });
}
any fa = f;
run("default", func(): any { return fa.__invoke(1); });
run("named default", func(): any { return fa.__invoke(1, b: 5); });
run("bad type", func(): any { return fa.__invoke("x"); });
run("unknown named", func(): any { return fa.__invoke(1, z: 3); });
run("spread", func(): any { return fa.__invoke(...[3, 4]); });
`

func TestInvokeOnFunctionValueCallsItParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"fvinv.gb": functionValueInvokeModule}, functionValueInvokeProgram)
	want := `function positional: 8
function named: 8
overloaded positional: 5
overloaded named: 5
bound method positional: 6
bound method named: 6
closure positional: 7
closure named: 7
native positional: 2
native named: RuntimeError abs has no parameter a
decorated positional: 3
decorated named: 3
module function positional: -1
module function named: -1
module overloaded positional: 0
module overloaded named: 0
module bound method positional: 1
module bound method named: 1
module closure positional: 2
module closure named: 2
default: 11
named default: 6
bad type: TypeError f expects int for parameter 'a', got string
unknown named: RuntimeError f has no parameter z
spread: 7
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
