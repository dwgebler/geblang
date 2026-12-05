package bytecode_test

import "testing"

const averageByDecimalSource = `import io;
import collections;
func probe(string label, any value) {
    io.println("${label}: ${value} ${typeof(value)}");
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
list<int> whole = [1, 3];
list<int> part = [1, 2];
list<decimal> decimals = [0.5, 1.5];
list<float> floats = [0.1f, 0.2f];
list<int> none = [];
probe("whole", whole.averageBy(func(int x): int { return x; }));
probe("part", part.averageBy(func(int x): int { return x; }));
probe("decimals", decimals.averageBy(func(decimal x): decimal { return x; }));
probe("floats", floats.averageBy(func(float x): float { return x; }));
probe("mixed", [1, 2.5].averageBy(func(any x): any { return x; }));
probe("empty", none.averageBy(func(int x): int { return x; }));
probe("module", collections.averageBy(whole, func(int x): int { return x; }));
probe("big", [9223372036854775807, 9223372036854775807].averageBy(func(int x): int { return x; }));
decimal typed = whole.averageBy(func(int x): int { return x; });
probe("typed", typed);
io.println(attempt(func(): any { return ["a"].averageBy(func(any x): any { return x; }); }));
io.println(attempt(func(): any { return [1.0f].averageBy(func(float x): float { return x / 0.0f; }); }));
`

func TestParityAverageByAlwaysReturnsDecimal(t *testing.T) {
	ev, vm := parityOutputs(t, averageByDecimalSource)
	want := "whole: 2.0 decimal\n" +
		"part: 1.5 decimal\n" +
		"decimals: 1.0 decimal\n" +
		"floats: 0.15 decimal\n" +
		"mixed: 1.75 decimal\n" +
		"empty: null null\n" +
		"module: 2.0 decimal\n" +
		"big: 9223372036854775807.0 decimal\n" +
		"typed: 2.0 decimal\n" +
		"list.averageBy: selector must return a number, got string\n" +
		"list.averageBy: selector returned +Inf, which has no decimal value\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
