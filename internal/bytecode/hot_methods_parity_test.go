package bytecode_test

import "testing"

func TestParityHotMethodsOnBuiltinsAndClasses(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import async;
import freeze;
class Stack {
    list<int> items = [];
    dict<string, int> counts = {};
    dict<string, int> filled = {"a": 1};
    func push(int x): Stack { this.items.push(x * 10); return this; }
    func hasKey(string k): bool { return this.counts.hasKey(k); }
    func startsWith(string k): string { return "own " + k; }
}
class Tall extends Stack {
    int a = 1; int b = 2; int c = 3; int d = 4; int e = 5; int f = 6;
    func push(int x): Stack { parent.push(x); this.counts["n"] = this.items.length(); return this; }
}
func attempt(callable f): void {
    try { io.println(f()); } catch (Error e) { io.println(e.class + ": " + e.message); }
}
for (s in [Stack(), Tall(), Stack()] as list<Stack>) {
    s.push(1).push(2);
    s.filled["b"] = 2;
    io.println("${s.items} ${s.counts} ${s.filled} ${s.hasKey("n")} ${s.startsWith("x")}");
}
let ints = [] as list<int>;
ints.push(1).push(9223372036854775807 + 1).push(3);
io.println(ints);
let texts = [] as list<string>;
texts.push("a");
let floats = [] as list<float>;
let mixed = [] as list<any>;
let nested = [] as list<list<int>>;
mixed.push(1).push("x").push(null).push(mixed.length());
nested.push([1]).push(ints);
io.println("${texts} ${mixed} ${nested}");
attempt(func(): any { return ints.push("no"); });
attempt(func(): any { return texts.push(1); });
attempt(func(): any { return floats.push("no"); });
attempt(func(): any { return floats.push(1.5f); });
attempt(func(): any { return nested.push(["no"]); });
attempt(func(): any { return freeze.shallow([1, 2]).push(3); });
attempt(func(): any { any s = "text"; return s.push("x"); });
attempt(func(): any { any d = {"a": null, 1: 2}; return [d.hasKey("a"), d.hasKey(1), d.hasKey("1"), d.hasKey("b")]; });
attempt(func(): any { any s = [1]; return s.hasKey(0); });
attempt(func(): any { return ["abc".startsWith("ab"), "abc".startsWith(""), "abc".startsWith("b")]; });
attempt(func(): any { any n = 1; return "abc".startsWith(n); });
attempt(func(): any { any n = 5; return n.startsWith("5"); });
let shared = [] as list<int>;
let tasks = [] as list<any>;
for (int i = 0; i < 8; i++) {
    tasks.push(async.run(func(): void { for (int k = 0; k < 200; k++) { shared.push(k); } }));
}
for (task in tasks) { await task; }
io.println(shared.length());
`)
	if ev != vm {
		t.Fatalf("outputs differ\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
}
