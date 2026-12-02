package bytecode_test

import "testing"

const expressionCallArgsSource = `import io;
class Box<T> { T v; func Box(T v) { this.v = v; } }
class Wrap { func Wrap(Box<string> b) {} }
class Svc { func take(int n): int { return n; } }
func f(Box<string> b): int { return 1; }
func strs(list<string> xs): int { return 1; }
func dyn(any v): any { return v; }
func ret(any v): int { return f(dyn(v)); }
any wrong = dyn(Box<int>(1));
any ints = dyn([1]);
func show(string label, any fn): void {
    try { fn(); io.println(label + ": accepted"); } catch (Error e) { io.println(label + ": " + e.message); }
}
show("let", func(): void { let n = f(wrong); });
show("nested", func(): void { let n = Svc().take(strs(ints)); });
show("return", func(): void { ret(wrong); });
show("cond", func(): void { if (f(wrong) > 0) {} });
show("interp", func(): void { let s = "${f(wrong)}"; });
show("ctor", func(): void { let w = Wrap(wrong); });
show("ok", func(): void { let n = f(Box<string>("s")); });
io.println("${f(Box<string>("x"))}");
`

func TestParityExpressionCallArgumentsRejected(t *testing.T) {
	ev, vm := parityOutputs(t, expressionCallArgsSource)
	want := "let: f expects Box<string> for parameter 'b', got Box<int>\n" +
		"nested: strs expects list<string> for parameter 'xs', got list (element at index 0 is int)\n" +
		"return: f expects Box<string> for parameter 'b', got Box<int>\n" +
		"cond: f expects Box<string> for parameter 'b', got Box<int>\n" +
		"interp: f expects Box<string> for parameter 'b', got Box<int>\n" +
		"ctor: Wrap expects Box<string> for parameter 'b', got Box<int>\n" +
		"ok: accepted\n" +
		"1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
