package bytecode_test

import (
	"strings"
	"testing"
)

const nullReceiverDonor = `module null_receiver_donor;

export class Node {
    int v = 3;
    ?Node next = null;
    func value(): int { return this.v; }
    func nextValue(): int { return this.next.value(); }
}

export func missing(): ?Node { return null; }
export func nothing(): any { return null; }
`

const nullReceiverMain = `import io;
import null_receiver_donor as donor;

class Box {
    int v = 1;
    ?Box inner = null;
    func get(): int { return this.v; }
    func viaField(): int { return this.inner.get(); }
}

class Sub extends donor.Node {
    func sub(): int { return this.next.value(); }
}

func probe(string label, callable f): void {
    try {
        any r = f();
        io.println("${label}: ok ${r}");
    } catch (Error e) {
        io.println("${label}: ${e.class} ${e.message}");
    }
}

dict<string, int> d = {};
any n = null;
?Box b = null;
?string s = null;
?list<int> xs = null;
list<int> args = [1, 2];
list<int> calls = [];
func mark(): int { calls.push(1); return 1; }
probe("toString", func(): any { return d["x"].toString(); });
probe("toInt", func(): any { return n.toInt(); });
probe("toBool", func(): any { return n.toBool(); });
probe("toDecimal", func(): any { return n.toDecimal(2); });
probe("toFloat", func(): any { return n.toFloat(); });
probe("toIntOrNull", func(): any { return n.toIntOrNull(); });
probe("length", func(): any { return n.length(); });
probe("isEmpty", func(): any { return s.isEmpty(); });
probe("upper", func(): any { return s.upper(); });
probe("get", func(): any { return xs.get(0); });
probe("contains", func(): any { return xs.contains(1); });
probe("push", func(): any { return n.push(1); });
probe("map", func(): any { return n.map(func(any x): any { return x; }); });
probe("keys", func(): any { return n.keys(); });
probe("unknown", func(): any { return n.frobnicate(); });
probe("user", func(): any { return b.get(); });
probe("field", func(): any { return Box().viaField(); });
probe("named", func(): any { return n.toString(base: 2); });
probe("namedUser", func(): any { return b.get(x: 2); });
probe("spread", func(): any { return xs.slice(...args); });
probe("argsFirst", func(): any { return xs.slice(mark(), mark()); });
io.println("calls ${calls.length()}");
probe("value", func(): any { any f = n.toString; return f(); });
probe("valueUser", func(): any { any f = b.get; return f(); });
probe("crossReturn", func(): any { return donor.missing().value(); });
probe("crossAny", func(): any { return donor.nothing().toString(); });
probe("crossField", func(): any { return donor.Node().nextValue(); });
probe("crossSub", func(): any { return Sub().sub(); });
probe("safe", func(): any { return n?.toString(); });
probe("cast", func(): any { return n as string; });
`

func TestParityNullReceiverMethodCalls(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"null_receiver_donor.gb": nullReceiverDonor}, nullReceiverMain)
	if ev != vm {
		t.Fatalf("vm diverged from evaluator:\nvm:\n%s\nevaluator:\n%s", vm, ev)
	}
	for _, want := range []string{
		"toString: RuntimeError cannot call method toString on null",
		"toInt: RuntimeError cannot call method toInt on null",
		"toBool: RuntimeError cannot call method toBool on null",
		"toDecimal: RuntimeError cannot call method toDecimal on null",
		"toFloat: RuntimeError cannot call method toFloat on null",
		"toIntOrNull: RuntimeError cannot call method toIntOrNull on null",
		"length: RuntimeError cannot call method length on null",
		"isEmpty: RuntimeError cannot call method isEmpty on null",
		"upper: RuntimeError cannot call method upper on null",
		"get: RuntimeError cannot call method get on null",
		"contains: RuntimeError cannot call method contains on null",
		"push: RuntimeError cannot call method push on null",
		"map: RuntimeError cannot call method map on null",
		"keys: RuntimeError cannot call method keys on null",
		"unknown: RuntimeError cannot call method frobnicate on null",
		"user: RuntimeError cannot call method get on null",
		"field: RuntimeError cannot call method get on null",
		"named: RuntimeError cannot call method toString on null",
		"namedUser: RuntimeError cannot call method get on null",
		"spread: RuntimeError cannot call method slice on null",
		"argsFirst: RuntimeError cannot call method slice on null",
		"calls 2",
		"value: RuntimeError null has no field toString",
		"valueUser: RuntimeError null has no field get",
		"crossReturn: RuntimeError cannot call method value on null",
		"crossAny: RuntimeError cannot call method toString on null",
		"crossField: RuntimeError cannot call method value on null",
		"crossSub: RuntimeError cannot call method value on null",
		"safe: ok null",
		"cast: ok null",
	} {
		if !strings.Contains(ev, want) {
			t.Fatalf("missing %q in:\n%s", want, ev)
		}
	}
}
