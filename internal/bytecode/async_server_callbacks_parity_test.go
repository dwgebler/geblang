package bytecode_test

import (
	"strings"
	"testing"
)

const asyncCallbackDonor = `module acdonor;
import async;
import http;
import websocket;
int n = 0;
export func total(): int { return n; }
export async func handle(http.Request r): any { n = n + 1; await async.sleep(2); return http.response("n${n}"); }
export async func write(http.StreamHandle s): void { n = n + 1; http.streamWrite(s, "a"); await async.sleep(5); http.streamWrite(s, "b${n}"); http.streamClose(s); }
export async func sock(any c): void { n = n + 1; await async.sleep(2); websocket.sendText(c, "w${n}"); }
export func plain(): any { int k = 0; return func(http.Request r): any { k = k + 1; n = n + 1; return http.response("k${k} n${n}"); }; }
export func captured(): any { int k = 0; return async func(http.Request r): any { k = k + 1; n = n + 1; return http.response("k${k} n${n}"); }; }
export func overloaded(): any { int k = 0; func f(int i): any { return i; } func f(http.Request r): any { k = k + 1; n = n + 1; return http.response("k${k} n${n}"); } return f; }
export func streams(): any { int k = 0; func f(int i): void {} func f(http.StreamHandle s): void { k = k + 1; http.streamWrite(s, "k${k}"); http.streamClose(s); } return f; }
export class Base {
    int k = 0;
    async func h(http.Request r): any { this.k = this.k + 1; return http.response("k${this.k}"); }
    async func o(int i): any { return i; }
    async func o(http.Request r): any { this.k = this.k + 1; return http.response("k${this.k}"); }
    async func w(http.StreamHandle s): void { this.k = this.k + 1; http.streamWrite(s, "k${this.k}"); http.streamClose(s); }
}
`

const asyncCallbackImports = `import async;
import http;
import io;
import web;
import websocket;
import acdonor as d;
class Sub extends d.Base {}
let sub = Sub();
func deco(callable next): callable { return func(any ...a): any { return next(...a); }; }
@deco async func decorated(http.Request r): any { return http.response("decorated"); }
async func over(int i): any { return i; }
async func over(http.Request r): any { return {"status": 201, "body": "over"}; }
func twice(any h, dict<string, any> o): string {
    let s = http.listen("127.0.0.1:0", h, o);
    let url = "http://" + http.serverAddr(s) + "/";
    string out = "${http.get(url).text()}|${http.get(url).text()}";
    http.close(s);
    return out;
}
`

func TestAsyncServerCallbacks_ServerWaitsAndKeepsRequestsApart(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"acdonor.gb": asyncCallbackDonor}, asyncCallbackImports+`
let handlers = {
    "function": d.handle as any,
    "method": sub.h,
    "overloaded method": sub.o,
    "decorated": decorated,
    "overloaded": over,
    "captured": d.captured(),
    "returns a task": func(http.Request r): any { return d.handle(r); },
    "async returns a task": async func(http.Request r): any { return d.handle(r); },
    "stream": func(http.Request r): any { return http.stream(d.write); },
    "async stream": async func(http.Request r): any { return {"stream": d.write}; },
    "method stream": func(http.Request r): any { return http.stream(sub.w); }
};
for (name, h in handlers) { io.println("${name}: ${twice(h, {})}"); }
io.println("state ${d.total()} ${sub.k}");
for (name, h in {"function": d.handle as any, "method": sub.h, "captured": d.captured()}) { io.println("shared ${name}: ${twice(h, {"shareHandler": true})}"); }
io.println("state ${d.total()} ${sub.k}");
let s = http.listen("127.0.0.1:0", func(http.Request r): any { return {"websocket": d.sock}; });
let c = websocket.connect("ws://" + http.serverAddr(s) + "/");
io.println(websocket.readText(c));
websocket.close(c);
http.close(s);
`)

	want := `function: n1|n1
method: k1|k1
overloaded method: k1|k1
decorated: decorated|decorated
overloaded: over|over
captured: k1 n1|k1 n1
returns a task: n1|n1
async returns a task: n1|n1
stream: ab1|ab1
async stream: ab1|ab1
method stream: k1|k1
state 0 0
shared function: n1|n2
shared method: k1|k2
shared captured: k1 n3|k2 n4
state 4 2
w5
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestAsyncServerCallbacks_ErrorBecomesAServerError(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"acdonor.gb": asyncCallbackDonor}, asyncCallbackImports+`
let app = web.new();
web.get(app, "/", async func(http.Request r): any { throw ValueError("route failed"); });
try { web.handle(app, {"method": "GET", "path": "/"}); } catch (ValueError e) { io.println(e.message); }
let s = http.listen("127.0.0.1:0", async func(http.Request r): any { await async.sleep(1); throw ValueError("failed"); });
io.println(http.get("http://" + http.serverAddr(s) + "/").status());
http.close(s);
`)

	want := "route failed\n500\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestWebRouteCallbacks_RunOnTheRequestsCopies(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"acdonor.gb": asyncCallbackDonor}, asyncCallbackImports+`
let handlers = {"plain": d.plain(), "captured": d.captured(), "overloaded": d.overloaded(), "function": d.handle, "method": sub.h, "overloaded method": sub.o};
for (o in [{}, {"shareHandler": true}]) {
    for (name, h in handlers) {
        let app = web.new();
        web.before(app, async func(http.Request r): any { return null; });
        web.after(app, async func(http.Request r, http.Response p): any { return p.withHeader("X", "1"); });
        web.get(app, "/", h);
        io.println(name + ": " + twice(func(http.Request r): any {
            let first = web.handle(app, r) as http.Response;
            let second = web.handle(app, r) as http.Response;
            return "${first.text()},${second.text()},${second.header("X")},${d.total()}";
        }, o));
    }
    io.println("state ${d.total()} ${sub.k}");
}
io.println(twice(func(http.Request r): any {
    int local = 0;
    let app = web.new();
    web.get(app, "/", async func(http.Request q): any { local = local + 1; return "x"; });
    web.handle(app, r);
    web.handle(app, r);
    return "own ${local}";
}, {}));
`)

	want := `plain: k1 n1,k2 n2,1,2|k1 n1,k2 n2,1,2
captured: k1 n1,k2 n2,1,2|k1 n1,k2 n2,1,2
overloaded: k1 n1,k2 n2,1,2|k1 n1,k2 n2,1,2
function: n1,n2,1,2|n1,n2,1,2
method: k1,k2,1,0|k1,k2,1,0
overloaded method: k1,k2,1,0|k1,k2,1,0
state 0 0
plain: k1 n1,k2 n2,1,2|k3 n3,k4 n4,1,4
captured: k1 n5,k2 n6,1,6|k3 n7,k4 n8,1,8
overloaded: k1 n9,k2 n10,1,10|k3 n11,k4 n12,1,12
function: n13,n14,1,14|n15,n16,1,16
method: k1,k2,1,16|k3,k4,1,16
overloaded method: k5,k6,1,16|k7,k8,1,16
state 16 8
own 2|own 2
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestPrebuiltOverloadedStreams_CopyCapturedVariablesPerRequest(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"acdonor.gb": asyncCallbackDonor}, asyncCallbackImports+`
for (response in [http.stream(d.streams()) as any, {"stream": d.streams()}, http.Response(http.stream(d.streams()))]) {
    io.println(twice(func(http.Request r): any { return response; }, {}) + " " + twice(func(http.Request r): any { return response; }, {"shareHandler": true}));
}
`)

	want := strings.Repeat("k1|k1 k1|k2\n", 3)
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestOverloadedHandlers_TakeTheFormTheServerCanCall(t *testing.T) {
	ev, vm := parityModuleOutputs(t, nil, `import http;
import io;
import web;
func arity(http.Request r): any { return http.response("object"); }
func arity(dict<string, any> r, int n): any { return 1; }
func union(http.Request|int r): any { return http.response("object"); }
func union(string s): any { return 1; }
func dicts(dict<string, int> r): any { return 1; }
func dicts(dict<string, any> r): any { return {"status": 200, "body": "dict"}; }
func both(http.Request r): any { return http.response("object"); }
func both(dict<string, any> r): any { return {"status": 200, "body": "dict"}; }
func alone(http.Request|int r): any { return http.response("object"); }
func either(http.Request|dict<string, any> r): any { return {"status": 200, "body": "dict ${r instanceof dict}"}; }
func neither(int a): any { return 1; }
func neither(string a): any { return 1; }
class M {
    func arity(http.Request r): any { return http.response("object"); }
    func arity(dict<string, any> r, int n): any { return 1; }
    func neither(int a): any { return 1; }
    func neither(string a): any { return 1; }
}
let m = M();
for (name, h in {"arity": arity as any, "union": union, "dicts": dicts, "both": both, "alone": alone, "either": either, "neither": neither, "method arity": m.arity, "method neither": m.neither}) {
    string served = "";
    try {
        let s = http.listen("127.0.0.1:0", h);
        served = http.get("http://" + http.serverAddr(s) + "/").text();
        http.close(s);
    } catch (Error e) { served = e.message; }
    string routed = "";
    try {
        let app = web.new();
        web.get(app, "/", h);
        routed = web.handle(app, {"method": "GET", "path": "/"})["body"] as string;
    } catch (Error e) { routed = e.message; }
    io.println("${name}: ${served}, ${routed}");
}
`)

	want := `arity: object, object
union: object, object
dicts: dict, dict
both: dict, dict
alone: object, object
either: dict true, dict true
neither: http.listen handler must be a function, no matching overload for neither
method arity: object, object
method neither: http.listen handler must be a function, no matching overload for M.neither
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestAsyncRun_RunsAnAsyncMethodAsItsOwnTask(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"ardonor.gb": `module ardonor;
export class Base {
    int k = 3;
    async func one(): int { return this.k; }
    async func pick(int i): int { return i; }
    async func pick(): int { this.k = this.k + 1; return this.k; }
    func later(): any { return this.one(); }
}
`}, `import async;
import io;
import ardonor as d;
class Sub extends d.Base {}
func deco(callable next): callable { return func(any ...a): any { return next(...a); }; }
class Own { @deco async func f(): int { return 9; } }
let s = Sub();
for (f in [s.one as any, s.pick, Own().f]) { io.println(await async.run(f)); }
io.println(typeof(await async.run(s.later)));
`)

	want := "3\n4\n9\nTask\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestOverloadedHandlers_WithAFormTakingNoArguments_UseTheRequestForm(t *testing.T) {
	ev, vm := parityModuleOutputs(t, nil, `import http;
import io;
import web;

func handle(): any { return "none"; }
func handle(http.Request request): any { return http.response("object ${request.path}"); }

class Base {
    func page(): any { return "none"; }
    func page(http.Request request): any { return http.response("method ${request.path}"); }
}
class Site extends Base {}

func after(): any { return null; }
func after(http.Request request, http.Response response): any { return http.response(response.body + "+"); }

func send(): void {}
func send(any out): void { http.streamWrite(out, "streamed"); }

for (handler in [handle as any, Base().page, Site().page, func(http.Request request): any { return http.stream(send); }]) {
    let server = http.listen("127.0.0.1:0", handler);
    io.println(http.get("http://" + http.serverAddr(server) + "/x").text());
    http.close(server);
}
let app = web.new();
web.get(app, "/", handle);
web.after(app, after);
io.println(web.handle(app, {"method": "GET", "path": "/"})["body"]);
`)
	want := "object /x\nmethod /x\nmethod /x\nstreamed\nobject /+\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
