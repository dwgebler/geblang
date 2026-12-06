package bytecode_test

import "testing"

func TestNamedNestedServerHandlerParity(t *testing.T) {
	src := `import io;
import http;
func makeHandler(string prefix): any {
  int n = 0;
  func handler(Request q): Response {
    n++;
    return http.response("${prefix}${q.path}:${n}");
  }
  return handler;
}
func fetchTwice(any handler, dict<string, any> opts): void {
  let s = http.listen("127.0.0.1:0", handler, opts);
  let base = "http://" + http.serverAddr(s);
  io.println(http.get(base + "/a").text());
  io.println(http.get(base + "/b").text());
  http.close(s);
}
fetchTwice(makeHandler("iso"), {});
fetchTwice(makeHandler("shared"), {"shareHandler": true});
any stored = makeHandler("stored");
dict<string, any> holder = {"h": stored};
fetchTwice(holder["h"], {"shareHandler": true});
`
	want := "iso/a:1\niso/b:1\nshared/a:1\nshared/b:2\nstored/a:1\nstored/b:2\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNamedNestedCallbackNativesParity(t *testing.T) {
	src := `import io;
import http;
import net;
import sys;
import store;
import websocket;
import async;
let state = store.Store();
state.set("sig", "none");
func makeConn(): any {
  string greet = "hi";
  func onConn(dict<string, any> sock): void { net.write(sock["handle"], greet); }
  return onConn;
}
func makeSignal(): any {
  string tag = "got";
  func onSig(string name): void { state.set("sig", "${tag} ${name}"); }
  return onSig;
}
func makeThunk(): any {
  string v = "thunk";
  func t(): string { return v; }
  return t;
}
func makeLog(): any {
  string tag = "log";
  func onError(string msg): void { io.println(tag); }
  return onError;
}
let ns = net.serve("127.0.0.1", 0, makeConn());
let c = net.connectTcp(ns["localAddr"] as string);
net.setDeadline(c, 2000);
io.println(net.read(c, 2).length());
net.close(c);
net.closeListener(ns["handle"]);
sys.onSignal("SIGUSR1", makeSignal());
sys.raise("SIGUSR1");
for (int i = 0; i < 100 && state.get("sig") == "none"; i++) {
  await async.sleep(10);
}
io.println(state.get("sig"));
sys.clearSignal("SIGUSR1");
io.println(typeof(http.stream(makeThunk())));
io.println(typeof(websocket.upgrade(makeThunk())));
let s = http.listen("127.0.0.1:0", func(Request q): Response { return http.response("ok"); }, {"onError": makeLog()});
http.close(s);
io.println(await async.run(makeThunk()));
`
	want := "2\ngot SIGUSR1\ndict\ndict\nthunk\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNamedNestedCallableValueContextsParity(t *testing.T) {
	src := `import io;
import store;
func makeAdder(int k): any {
  func add(int x, int y = 0): int { return x + k + y; }
  return add;
}
func takes(callable f, int x): any { return f(x); }
class Box {
  func make(): any {
    int base = 10;
    func m(int x): int { return x + base; }
    return m;
  }
}
func gen(): any {
  int c = 0;
  func step(int x): int { c++; return x * c; }
  yield step;
}
async func inTask(): int {
  int z = 100;
  func g(int x): int { return x + z; }
  return [1, 2].map(g).reduce(func(int a, int b): int { return a + b; }, 0);
}
any add = makeAdder(5);
let s = store.Store();
s.set("f", add);
any back = s.get("f");
io.println(back(1, y: 2));
io.println(back(x: 1, y: 3));
io.println([1, 2].map(add));
io.println(typeof(back));
io.println(back instanceof callable);
io.println(takes(back, 3));
io.println(Box().make()(1));
for (any st in gen()) { io.println(st(3)); }
io.println(await inTask());
`
	want := "8\n9\n[6, 7]\nfunc\ntrue\n8\n11\n3\n203\n"
	ev, vm := parityOutputsStdlib(t, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNamedNestedHandlerCrossModuleParity(t *testing.T) {
	modules := map[string]string{"nestedhandlers.gb": `module nestedhandlers;
import http;
export func logged(callable fn): callable {
  return func(Request q): Response { return fn(q); };
}
export func make(string prefix): any {
  int n = 0;
  func handler(Request q): Response {
    n++;
    return http.response("${prefix} ${n}");
  }
  return handler;
}
export func makeDecorated(): any {
  string tag = "dec";
  @logged
  func handler(Request q): Response { return http.response(tag); }
  return handler;
}
export func makeOverloaded(): any {
  func h(int x): int { return x; }
  func h(string s): string { return s; }
  return h;
}
`}
	src := `import io;
import http;
import nestedhandlers;
func serveTwice(any h): void {
  let s = http.listen("127.0.0.1:0", h, {"shareHandler": true});
  let base = "http://" + http.serverAddr(s);
  io.println(http.get(base + "/").text());
  io.println(http.get(base + "/").text());
  http.close(s);
}
serveTwice(nestedhandlers.make("cross"));
serveTwice(nestedhandlers.makeDecorated());
try {
  serveTwice(nestedhandlers.makeOverloaded());
} catch (Error e) {
  io.println(e.message);
}
`
	want := "cross 1\ncross 2\ndec\ndec\nhttp.listen handler must be a function\n"
	ev, vm := parityModuleOutputs(t, modules, src)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
