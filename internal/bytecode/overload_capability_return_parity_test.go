package bytecode_test

import (
	"fmt"
	"testing"
)

const capabilityReturnTypes = `import io;
class Other {}
class Call { func __invoke(int a): int { return a + 1; } }
class SubCall extends Call {}
class Loop { func __iter(): any { return [1, 2]; } }
class SubLoop extends Loop {}
class Step { int at = 0; func __next(): int { this.at++; return this.at; } func __done(): bool { return this.at > 2; } }
interface Callee { func __invoke(int a): int; }
class CalleeImpl implements Callee { func __invoke(int a): int { return a + 2; } }
type Loops = iterable;
`

func TestOverloadReturningIterableOrCallable_IsChosenByExpectedType(t *testing.T) {
	for _, tc := range []struct{ expected, declared, value, use, want string }{
		{"iterable", "dict<string, int>", `{"a": 1}`, "typeof(r)", "dict"},
		{"iterable", "list<int>", "[1]", "typeof(r)", "list"},
		{"iterable<int>", "list<int>", "[1]", "typeof(r)", "list"},
		{"iterable", "set<int>", "{1}", "typeof(r)", "set"},
		{"iterable", "string", `"ab"`, "typeof(r)", "string"},
		{"iterable", "range", "0..2", "typeof(r)", "range"},
		{"iterable", "Loop", "Loop()", "typeof(r)", "Loop"},
		{"iterable", "SubLoop", "SubLoop()", "typeof(r)", "SubLoop"},
		{"iterable", "Step", "Step()", "typeof(r)", "Step"},
		{"?iterable", "?dict<string, int>", `{"a": 1}`, "typeof(r)", "dict"},
		{"iterable|int", "list<int>", "[1]", "typeof(r)", "list"},
		{"Loops", "list<int>", "[1]", "typeof(r)", "list"},
		{"callable", "Call", "Call()", "r(1)", "2"},
		{"func", "SubCall", "SubCall()", "r(1)", "2"},
		{"?callable", "Call", "Call()", "r(1)", "2"},
		{"func(int): int", "Call", "Call()", "r(1)", "2"},
		{"callable", "Callee", "CalleeImpl()", "r(1)", "3"},
		{"callable", "any", "func(int a): int { return a; }", "r(1)", "1"},
		{"float", "int", "1", "r + 0.5f", "1.5"},
		{"decimal", "int", "1", "r + 0.5", "1.5"},
	} {
		source := capabilityReturnTypes + fmt.Sprintf(`func k(int a): %s { return %s; }
func k(string a): Other { return Other(); }
%s r = k(1);
io.println("${%s}");
`, tc.declared, tc.value, tc.expected, tc.use)
		eval, vm := parityOutputs(t, source)

		if want := tc.want + "\n"; eval != want || vm != want {
			t.Fatalf("%s from an overload returning %s: evaluator %q, vm %q, want %q", tc.expected, tc.declared, eval, vm, want)
		}
	}
}

func TestOverloadReturningCallableObject_IsChosenOverAnUnrelatedReturnType(t *testing.T) {
	eval, vm := parityOutputs(t, capabilityReturnTypes+`func k(int a): Other { return Other(); }
func k(int a): Call { return Call(); }
callable c = k(1);
?func(int): int s = k(1);
Other o = k(1);
func hand(callable f): int { return f(5); }
io.println("${c(1)} ${typeof(s)} ${typeof(o)} ${hand(k(1))}");
`)

	const want = "2 Call Other 6\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestOverloadTakingTheArgumentAsItIs_WinsOverAnExactReturnType(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class Base {}
class Sub extends Base {}
func k(int a): Sub { io.println("int"); return Sub(); }
func k(float a): Base { io.println("float"); return Base(); }
any one = 1;
Base literal = k(1);
Base dynamic = k(one);
Base real = k(1.5f);
`)

	const want = "int\nint\nfloat\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestImportedOverloadTypes_AreJudgedByTheirOwnModule(t *testing.T) {
	eval, vm := parityModuleOutputs(t, map[string]string{
		"kit.gb": `module kit;
export class Call { func __invoke(int a): int { return a * 10; } }
export class Loop { func __iter(): any { return [7]; } }
`,
	}, `import io;
import kit;
class Other {}
func call(int a): kit.Call { return kit.Call(); }
func call(string a): Other { return Other(); }
func loop(int a): kit.Loop { return kit.Loop(); }
func loop(string a): Other { return Other(); }
callable c = call(1);
iterable l = loop(1);
io.println("${c(2)}");
for (any x in l) { io.println("${x}"); }
`)

	const want = "20\n7\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}
