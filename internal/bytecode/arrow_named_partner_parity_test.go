package bytecode_test

import (
	"strings"
	"testing"
)

func TestArrowTypedFromNamedPartnerArgumentParity(t *testing.T) {
	ev, vm, evErr, vmErr := arrowOutputs(t, `import io;

list<int> xs = [1, 2, 3];
io.println(xs.reduce(combine: (a, b) => a + b, initial: 0));
io.println(xs.reduce(initial: 10, combine: (a, b) => a + b));
io.println(xs.reduce((a, b) => a + b, initial: 0));
io.println(xs.reduce(combine: (acc, n) => acc + "${n}", initial: ""));
io.println(xs.scan(initial: 0, combine: (a, b) => a + b));
io.println(xs.zipWith(other: ["a", "b", "c"], combine: (n, s) => s.repeat(n)));
io.println(xs.zipWith(combine: (n, s) => "${s}${n}", other: ["x", "y", "z"]));

func total(list<int> values): int {
    return values.reduce(combine: (a, b) => a + b, initial: 0);
}
io.println(total([4, 5]));

class Basket {
    list<int> prices = [3, 4];
    func sum(): int {
        return this.prices.reduce(initial: 0, combine: (a, p) => a + p);
    }
    func labels(): list<string> {
        return this.prices.zipWith(other: ["a", "b"], combine: (p, s) => s + "${p}");
    }
}
let b = Basket();
io.println(b.sum());
io.println(b.labels());
`)
	if evErr != nil || vmErr != nil {
		t.Fatalf("evaluator error: %v\nvm error: %v", evErr, vmErr)
	}
	want := "6\n16\n6\n123\n[0, 1, 3, 6]\n[\"a\", \"bb\", \"ccc\"]\n[\"x1\", \"y2\", \"z3\"]\n9\n7\n[\"a3\", \"b4\"]\n"
	if ev != want || vm != want {
		t.Fatalf("output mismatch\nwant:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}

func TestArrowTypedFromNamedPartnerIsEnforcedParity(t *testing.T) {
	_, _, evErr, vmErr := arrowOutputs(t, `list<int> xs = [1, 2];
xs.reduce(combine: (a, b) => a.upper(), initial: 0);
`)
	if evErr == nil || vmErr == nil {
		t.Fatalf("expected both backends to reject a.upper() on an int accumulator; evaluator: %v vm: %v", evErr, vmErr)
	}
	if !strings.Contains(evErr.Error(), "upper") || !strings.Contains(vmErr.Error(), "upper") {
		t.Fatalf("errors should name the missing method\nevaluator: %v\nvm: %v", evErr, vmErr)
	}
}
