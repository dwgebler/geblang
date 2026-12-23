package bytecode_test

import "testing"

const overloadedCallbackDonor = `module ocdonor;
import http;
import websocket;
int calls = 0;
export func write(int i): void {}
export func write(http.StreamHandle s): void { calls = calls + 1; http.streamWrite(s, "c${calls}"); http.streamClose(s); }
export func sock(int i): void {}
export func sock(any c): void { calls = calls + 1; websocket.sendText(c, "w${calls}"); }
export func dicts(int i): any { return i; }
export func dicts(dict<string, any> r): any { return {"status": 200, "body": "dict " + (r["path"] as string)}; }
export func objects(int i): any { return i; }
export func objects(http.Request r): any { return http.response("object " + r.path); }
export func both(http.Request r): any { return http.response("object"); }
export func both(dict<string, any> r): any { return {"status": 200, "body": "dict"}; }
export class Base {
    func w(int i): void {}
    func w(http.StreamHandle s): void { write(s); }
    func h(int i): any { return i; }
    func h(http.Request r): any { return http.response("method " + r.path); }
}
`

func TestOverloadedServerCallbacks_SelectTheMatchingForm(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"ocdonor.gb": overloadedCallbackDonor}, `import async;
import http;
import io;
import reflect;
import web;
import websocket;
import ocdonor as d;
class Sub extends d.Base {}
func write(int i): void {}
func write(http.StreamHandle s): void { http.streamWrite(s, "own"); http.streamClose(s); }
func job(int i): int { return i; }
func job(): int { return 7; }
async func later(int i): int { return i; }
async func later(): int { return 71; }
let sub = Sub();
let handlers = {
    "literal": func(http.Request r): any { return {"stream": d.write}; },
    "own literal": func(http.Request r): any { return {"stream": write}; },
    "stream": func(http.Request r): any { return http.stream(d.write); },
    "response": func(http.Request r): any { return http.Response(http.stream(write)); },
    "inherited": func(http.Request r): any { return http.stream(sub.w); },
    "reflected": func(http.Request r): any { return {"stream": reflect.method(sub, "w")}; },
    "dicts": d.dicts,
    "objects": d.objects,
    "both": d.both,
    "method": sub.h
};
for (o in [{}, {"shareHandler": true}]) {
    for (name, h in handlers) {
        let s = http.listen("127.0.0.1:0", h, o);
        let url = "http://" + http.serverAddr(s) + "/p";
        io.println("${name}: ${http.get(url).text()} ${http.get(url).text()}");
        http.close(s);
    }
    for (h in [func(http.Request r): any { return {"websocket": d.sock}; }, func(http.Request r): any { return websocket.upgrade(d.sock); }]) {
        let s = http.listen("127.0.0.1:0", h, o);
        let c = websocket.connect("ws://" + http.serverAddr(s) + "/");
        io.println(websocket.readText(c));
        websocket.close(c);
        http.close(s);
    }
}
let app = web.new();
web.get(app, "/d", d.dicts);
web.get(app, "/o", d.objects);
web.get(app, "/m", sub.h);
for (p in ["/d", "/o", "/m"]) { io.println(web.handle(app, {"method": "GET", "path": p})["body"]); }
io.println(async.await(async.run(job)));
io.println(async.await(async.run(later)));
`)
	want := `literal: c1 c1
own literal: own own
stream: c1 c1
response: own own
inherited: c1 c1
reflected: c1 c1
dicts: dict /p dict /p
objects: object /p object /p
both: dict dict
method: method /p method /p
w1
w1
literal: c1 c2
own literal: own own
stream: c3 c4
response: own own
inherited: c5 c6
reflected: c7 c8
dicts: dict /p dict /p
objects: object /p object /p
both: dict dict
method: method /p method /p
w9
w10
dict /d
object /o
method /m
7
71
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestOverloadedHandlers_KeepRequestsApart(t *testing.T) {
	donor := `module ohdonor;
int n = 0;
export func open(int i): any { return i; }
export func open(dict<string, any> r): any { n = n + 1; return {"status": 200, "body": "open ${n}"}; }
export func total(): int { return n; }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"ohdonor.gb": donor}, `import http;
import io;
import web;
import ohdonor as d;
func traced(callable next): callable { return func(any ...args): any { return next(...args); }; }
int n = 0;
@traced func deco(int i): any { return i; }
@traced func deco(http.Request r): any { n = n + 1; return http.response("deco ${n}"); }
func generic<T>(T a, int b): any { return b; }
func generic<T>(T r): any { n = n + 1; return {"status": 200, "body": "generic ${n}"}; }
func nested(): any {
    int k = 0;
    func inner(int i): any { return i; }
    func inner(dict<string, any> r): any { k = k + 1; return {"status": 200, "body": "nested ${k}"}; }
    return inner;
}
let app = web.new();
web.get(app, "/", d.open);
let handlers = {"module": d.open, "deco": deco, "generic": generic, "nested": nested(), "route": func(http.Request r): any { return web.handle(app, r); }};
for (o in [{}, {"shareHandler": true}]) {
    for (name, h in handlers) {
        let s = http.listen("127.0.0.1:0", h, o);
        let url = "http://" + http.serverAddr(s) + "/";
        io.println("${name}: ${http.get(url).text()} ${http.get(url).text()}");
        http.close(s);
    }
    io.println("${n} ${d.total()}");
}
`)
	want := `module: open 1 open 1
deco: deco 1 deco 1
generic: generic 1 generic 1
nested: nested 1 nested 1
route: open 1 open 1
0 0
module: open 1 open 2
deco: deco 1 deco 2
generic: generic 3 generic 4
nested: nested 1 nested 2
route: open 3 open 4
4 4
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
