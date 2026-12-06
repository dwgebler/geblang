package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBridgedFunctionNamedArgsParity(t *testing.T) {
	src := `import io;
import store;
func top(int x, int y = 10): int { return x + y; }
func vari(string p, int ... rest): string { return "${p}${rest}"; }
func ov(int a): string { return "int ${a}"; }
func ov(string a, string b = "z"): string { return "str ${a}${b}"; }
func twice(callable f): callable {
  return func(int x, int y = 10): int { return f(x, y: y) * 2; };
}
@twice
func dec(int x, int y = 10): int { return x + y; }
class K {
  int n;
  func K(int n) { this.n = n; }
  func m(int a, int b = 3): int { return this.n + a * b; }
  static func s(int a, int b = 4): int { return a * b; }
}
func outer(): int {
  func inner(int a, int b = 7): int { return a - b; }
  let st = store.Store();
  st.set("i", inner);
  return st.get("i")(10, b: 1);
}
let s = store.Store();
let cap = 100;
s.set("top", top);
s.set("anon", func(int a, int b = 5): int { return a * b; });
s.set("clo", func(int a, int b = 1): int { return cap + a + b; });
s.set("vari", vari);
s.set("ov", ov);
s.set("dec", dec);
s.set("bm", K(2).m);
s.set("sm", K.s);
s.set("d", {"f": top});
s.set("l", [top]);
io.println(s.get("top")(1, y: 2));
io.println(s.get("top")(y: 2, x: 1));
io.println(s.get("top")(1));
io.println(s.get("anon")(2, b: 3));
io.println(s.get("clo")(1, b: 2));
io.println(s.get("vari")("p", 1, 2));
io.println(s.get("vari")(p: "q"));
let nums = [4, 5];
io.println(s.get("vari")("r", ...nums));
io.println(s.get("ov")("a", b: "c"));
io.println(s.get("dec")(1, y: 2));
io.println(s.get("bm")(1, b: 10));
io.println(s.get("sm")(2, b: 5));
io.println(s.get("d")["f"](1, y: 3));
io.println(s.get("l")[0](1, y: 4));
io.println(outer());
io.println(s.update("top", func(any old): any { return old; })(2, y: 2));
let named = {"y": 9};
io.println(s.get("top")(1, ...named));
try {
  s.get("top")(1, z: 2);
} catch (Error e) {
  io.println(e.message);
}
try {
  s.get("top")("no");
} catch (Error e) {
  io.println(e.message);
}
io.println(s.get("top") == top);
`
	want := "3\n3\n11\n6\n103\np[1, 2]\nq[]\nr[4, 5]\nstr ac\n6\n12\n10\n4\n5\n9\n4\n10\ntop has no parameter z\ntop expects int for parameter 'x', got string\ntrue\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestBridgedFunctionNamedArgsCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"bridgelib.gb": `module bridgelib;
export func add(int x, int y = 10): int { return x + y; }
export func ov(int a): string { return "int ${a}"; }
export func ov(string a, string b = "z"): string { return "str ${a}${b}"; }
export class Box {
  int n;
  func Box(int n) { this.n = n; }
  func scale(int k = 2, int plus = 0): int { return this.n * k + plus; }
  static func make(int a, int b = 1): int { return a - b; }
}
export func counter(int start): callable {
  let c = start;
  return func(int step = 1): int { c = c + step; return c; };
}
`,
		"bridgeholder.gb": `module bridgeholder;
import store;
let shared = store.Store();
func own(int x, int y = 100): int { return x * y; }
export func keep(string key, callable f) {
  shared.set(key, f);
}
export func keepOwn() {
  shared.set("own", own);
}
export func callNamed(string key): any {
  return shared.get(key)(1, y: 5);
}
export func fetch(string key): callable {
  return shared.get(key);
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := `import io;
import store;
import bridgelib;
import bridgeholder;
func top(int x, int y = 10): int { return x + y; }
let s = store.Store();
s.set("add", bridgelib.add);
s.set("ov", bridgelib.ov);
s.set("bm", bridgelib.Box(3).scale);
s.set("sm", bridgelib.Box.make);
s.set("clo", bridgelib.counter(5));
io.println(s.get("add")(1, y: 2));
io.println(s.get("ov")("x", b: "y"));
io.println(s.get("bm")(plus: 1));
io.println(s.get("sm")(5, b: 2));
io.println(s.get("clo")(step: 10));
bridgeholder.keep("top", top);
io.println(bridgeholder.callNamed("top"));
io.println(bridgeholder.fetch("top")(2, y: 2));
bridgeholder.keep("add", bridgelib.add);
io.println(bridgeholder.callNamed("add"));
io.println(bridgeholder.fetch("add")(x: 3));
let base = 50;
bridgeholder.keep("anon", func(int x, int y = 0): int { return base + x + y; });
io.println(bridgeholder.callNamed("anon"));
io.println(bridgeholder.fetch("anon")(y: 1, x: 1));
bridgeholder.keepOwn();
io.println(bridgeholder.callNamed("own"));
io.println(bridgeholder.fetch("own")(2));
io.println(bridgeholder.fetch("own")(y: 3, x: 2));
try {
  bridgeholder.fetch("top")(1, z: 1);
} catch (Error e) {
  io.println(e.message);
}
`
	want := "3\nstr xy\n7\n3\n15\n6\n4\n6\n13\n56\n52\n5\n200\n6\ntop has no parameter z\n"
	ev, vm := parityOutputsModulesDir(t, dir, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestBridgedHandlerRoundTripKeepsIsolationParity(t *testing.T) {
	src := `import io;
import http;
import store;
let st = store.Store();
func line(string tag, int n, string sep = ":"): string { return "${tag}${sep}${n}"; }
st.set("fmt", line);
func makeHandler(string prefix): any {
  int n = 0;
  return func(Request q): Response {
    n++;
    return http.response(st.get("fmt")(prefix, n, sep: "="));
  };
}
func fetchTwice(any handler, dict<string, any> opts): void {
  let s = http.listen("127.0.0.1:0", handler, opts);
  let base = "http://" + http.serverAddr(s);
  io.println(http.get(base + "/a").text());
  io.println(http.get(base + "/b").text());
  http.close(s);
}
st.set("iso", makeHandler("iso"));
fetchTwice(st.get("iso"), {});
st.set("shared", makeHandler("shared"));
fetchTwice(st.get("shared"), {"shareHandler": true});
`
	want := "iso=1\niso=1\nshared=1\nshared=2\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
