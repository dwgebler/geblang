package bytecode_test

import "testing"

func TestParityGenericNativeArgsAsyncTasksAndStringBounds(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import math;
import net;
func gen<T>(T x): any { return math.abs(x); }
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func mag(): any { return math.abs(this.v); }
}
async func work(int v): int { return v * 2; }
async func work(string v): string { return v + "!"; }
Task<int> a = work(2);
Task<string> b = work("x");
Task c = work(3);
io.println([gen<int>(-4), gen<decimal>(-4.5), Box<int>(-3).mag(), await a, await b, await c]);
io.println([math.max("a", "b"), math.min("b", "a", "c"), math.clamp("m", "a", "k"), net.joinHostPort("::1", 8080)]);
`)
	want := "[4, 4.5, 3, 4, \"x!\", 6]\n[\"b\", \"a\", \"k\", \"[::1]:8080\"]\n"
	if ev != want || vm != want {
		t.Fatalf("generic native args, async tasks, string bounds:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
