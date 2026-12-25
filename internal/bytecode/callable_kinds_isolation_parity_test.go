package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const callKindsModule = `module callkinds;
import http;
import io;
import reflect;
import websocket;

int hits = 0;

export func reply(any to, string text): any {
    if (to instanceof dict && (to as dict<string, any>).contains("stream")) { io.write(to["stream"], text); io.close(to["stream"]); return null; }
    if (to instanceof dict) { return {"status": 200, "body": text}; }
    string kind = "${typeof(to)}";
    if (kind.contains("StreamHandle")) { http.streamWrite(to as http.StreamHandle, text); http.streamClose(to as http.StreamHandle); return null; }
    websocket.sendText(to, text);
    return null;
}
export interface Defaults { func fallback(any to): any { hits = hits + 1; return reply(to, "fallback ${hits}"); } }
export enum Tone implements Defaults { High, Low; func ring(any to): any { hits = hits + 1; return reply(to, "ring ${hits}"); } async func late(any to): any { hits = hits + 1; return reply(to, "late ${hits}"); } }
export class Base implements Defaults {
    static int calls = 0;
    int own = 0;
    func bound(any to): any { hits = hits + 1; this.own = this.own + 1; return reply(to, "bound ${hits} ${this.own}"); }
    func many(int n): any { return n; }
    func many(any to): any { return this.bound(to); }
    static func fixed(any to): any { hits = hits + 1; Base.calls = Base.calls + 1; return reply(to, "fixed ${hits} ${Base.calls}"); }
    static func choice(int n): any { return n; }
    static func choice(any to): any { return Base.fixed(to); }
    static async func slow(any to): any { return Base.fixed(to); }
}
export func plain(any to): any { hits = hits + 1; return reply(to, "plain ${hits}"); }
export func made(string kind): any {
    let b = Base();
    return match (kind) {
        case "enum" => Tone.High.ring;
        case "enum async" => Tone.High.late;
        case "enum default" => Tone.Low.fallback;
        case "reflected enum" => reflect.method(Tone.Low, "ring");
        case "reflected static" => reflect.staticMethod(Base, "fixed");
        case "reflected overloaded static" => reflect.staticMethod(Base, "choice");
        case "reflected async static" => reflect.staticMethod(Base, "slow");
        case "reflected method" => reflect.method(b, "bound");
        case "reflected default" => reflect.method(b, "fallback");
        case "reflected function" => reflect.function("plain");
        case "method" => b.bound;
        default => plain;
    };
}
export func seen(): string { return "${hits} ${Base.calls}"; }
`

const callKindsProgram = `import http;
import io;
import net;
import reflect;
import web;
import websocket;
import callkinds;
from callkinds import reply;

int hits = 0;
func deco(callable f): callable { return func(any to): any { return f(to); }; }
enum Color { Red, Blue; func ring(any to): any { hits = hits + 1; return reply(to, "ring ${hits}"); } }
class Local {
    static int calls = 0;
    int own = 0;
    func bound(any to): any { hits = hits + 1; this.own = this.own + 1; return reply(to, "bound ${hits} ${this.own}"); }
    func __invoke(any to): any { return this.bound(to); }
    static func fixed(any to): any { hits = hits + 1; Local.calls = Local.calls + 1; return reply(to, "fixed ${hits} ${Local.calls}"); }
    @deco
    static func wrapped(any to): any { return Local.fixed(to); }
    static func choice(int n): any { return n; }
    static func choice(any to): any { return Local.fixed(to); }
}
class Child extends Local {}
class Foreign extends callkinds.Base {}
func plain(any to): any { hits = hits + 1; return reply(to, "plain ${hits}"); }
func ovl(int n): any { return n; }
func ovl(any to): any { return plain(to); }
func pair(string tag, any to): any { hits = hits + 1; return reply(to, "${tag} ${hits}"); }
let local = Local();
let kinds = {
    "function": plain, "overloaded function": ovl, "closure": func(any to): any { return plain(to); }, "partial": pair("p", _),
    "invokable": local, "method": local.bound, "inherited method": Child().bound, "static": Local.fixed, "inherited static": Child.fixed,
    "decorated static": Local.wrapped, "overloaded static": Local.choice, "enum": Color.Red.ring,
    "reflected function": reflect.function("plain"), "reflected method": reflect.method(local, "bound"), "reflected static": reflect.staticMethod(Local, "fixed"),
    "reflected inherited static": reflect.staticMethod(Child, "fixed"), "reflected decorated static": reflect.staticMethod(Local, "wrapped"),
    "reflected overloaded static": reflect.staticMethod(Local, "choice"), "reflected enum": reflect.method(Color.Blue, "ring"),
    "foreign enum": callkinds.Tone.High.ring, "foreign async enum": callkinds.Tone.High.late, "foreign enum default": callkinds.Tone.High.fallback,
    "foreign reflected static": reflect.staticMethod(callkinds.Base, "fixed"), "foreign inherited reflected static": reflect.staticMethod(Foreign, "fixed"),
    "foreign inherited method": Foreign().bound
};
for (kind in ["enum", "enum async", "enum default", "reflected enum", "reflected static", "reflected overloaded static", "reflected async static", "reflected method", "reflected default", "reflected function", "method", "function"]) {
    kinds["module's ${kind}"] = callkinds.made(kind);
}
func ok(any to): any { return reply(to, "ok"); }
func twice(any handler, bool share): string {
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": share});
    defer http.close(s);
    let url = "http://" + http.serverAddr(s) + "/";
    return "${http.get(url).text()}, ${http.get(url).text()}";
}
/* The server ends the connection once its callback has returned. */
func waitForEnd(any c): void {
    try { while (websocket.readText(c) != null) {} } catch (Error e) {}
    try { websocket.close(c); } catch (Error e) {}
}
func sockets(any handler, bool share): string {
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": share});
    defer http.close(s);
    list<string> got = [];
    for (i in range(1, 2)) { let c = websocket.connect("ws://" + http.serverAddr(s) + "/"); got.push(websocket.readText(c)); waitForEnd(c); }
    return got.join(", ");
}
func connect(any cb, bool share): string {
    let s = net.serve("127.0.0.1", 0, cb, {"shareHandler": share});
    defer net.closeListener(s["handle"]);
    let parts = (s["localAddr"] as string).split(":");
    list<string> got = [];
    for (i in range(1, 2)) { let c = net.dial("127.0.0.1", parts[parts.length() - 1] as int); got.push("${io.readAll(c["stream"])}"); io.close(c["stream"]); }
    return got.join(", ");
}
func routed(callable register, any cb): any {
    let app = web.new();
    register(app, cb);
    return func(dict<string, any> r): any { return web.handle(app, r); };
}
let paths = {
    "listen": func(any cb, bool share): any { return twice(cb, share); },
    "connection": func(any cb, bool share): any { return connect(cb, share); },
    "route": func(any cb, bool share): any { return twice(routed(func(any app, any f): void { web.get(app, "/", f); }, cb), share); },
    "before": func(any cb, bool share): any { return twice(routed(func(any app, any f): void { web.before(app, f); web.get(app, "/", ok); }, cb), share); },
    "stream": func(any cb, bool share): any { return twice(func(dict<string, any> r): any { return http.stream(cb); }, share); },
    "stream entry": func(any cb, bool share): any { return twice(func(dict<string, any> r): any { return {"stream": cb}; }, share); },
    "stream response": func(any cb, bool share): any { return twice(func(dict<string, any> r): any { return http.Response(http.stream(cb)); }, share); },
    "websocket": func(any cb, bool share): any { return sockets(func(dict<string, any> r): any { return websocket.upgrade(cb); }, share); },
    "websocket entry": func(any cb, bool share): any { return sockets(func(dict<string, any> r): any { return {"websocket": cb}; }, share); }
};
for (path, run in paths) {
    for (share in [false, true]) {
        for (name, cb in kinds) {
            if (name == "invokable" && path != "route" && path != "before") { continue; }
            string before = "${hits} ${Local.calls} ${callkinds.seen()}";
            string got = "";
            try { got = run(cb, share) as string; } catch (Error e) { got = "${e.class}: ${e.message}"; }
            string after = "${hits} ${Local.calls} ${callkinds.seen()}";
            io.println("${path} share=${share} ${name}: ${got} | ${before == after ? "isolated" : "shared"} ${after}");
        }
    }
}
`

func TestServerCallbacks_EveryCallableKindInEveryRegistration_FollowsShareHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "callkinds.gb"), []byte(callKindsModule), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, callKindsProgram)

	evLines, vmLines := strings.Split(strings.TrimSpace(ev), "\n"), strings.Split(strings.TrimSpace(vm), "\n")
	if len(evLines) < 600 || len(evLines) != len(vmLines) {
		t.Fatalf("evaluator printed %d lines, vm %d", len(evLines), len(vmLines))
	}
	for i, line := range evLines {
		if vmLines[i] != line {
			t.Fatalf("evaluator: %s\nvm:        %s", line, vmLines[i])
		}
		_, calls, _ := strings.Cut(line, ": ")
		calls, state, _ := strings.Cut(calls, " | ")
		first, second, _ := strings.Cut(calls, ", ")
		isolated := first == second && strings.HasPrefix(state, "isolated ")
		if first == "" || strings.Contains(line, "Error") || isolated != strings.Contains(line, "share=false") {
			t.Fatalf("%s", line)
		}
	}
}

func TestWebCallback_ObjectRegisteredByTheRequest_KeepsItsState(t *testing.T) {
	source := `import http;
import io;
import web;
int hits = 0;
class Tally {
    int own = 0;
    func __invoke(int n): any { return n; }
    func __invoke(dict<string, any> r): any { hits = hits + 1; this.own = this.own + 1; return null; }
}
class Child extends Tally {}
for (share in [false, true]) {
    for (T in [Tally, Child]) {
        let s = http.listen("127.0.0.1:0", func(dict<string, any> r): any {
            let app = web.new();
            let tally = T();
            web.before(app, tally);
            web.before(app, tally);
            web.get(app, "/", func(dict<string, any> q): any { return {"status": 200, "body": "own ${tally.own} hits ${hits}"}; });
            return web.handle(app, r);
        }, {"shareHandler": share});
        let url = "http://" + http.serverAddr(s) + "/";
        io.println("${http.get(url).text()}, ${http.get(url).text()} | ${hits}");
        http.close(s);
    }
}
`
	want := "own 2 hits 2, own 2 hits 2 | 0\nown 2 hits 2, own 2 hits 2 | 0\nown 2 hits 2, own 2 hits 4 | 4\nown 2 hits 6, own 2 hits 8 | 8\n"

	ev, vm := parityOutputsStdlib(t, source)

	if ev != want {
		t.Fatalf("evaluator: %s", ev)
	}
	if vm != want {
		t.Fatalf("vm: %s", vm)
	}
}

func TestInvokableObject_OverloadedInvokeCalledAsAValue_SelectsByArguments(t *testing.T) {
	source := `import io;
class Base { func __invoke(int n): any { return "int ${n}"; } }
class Over extends Base { int k = 7; func __invoke(string s, int z = 3): any { return "str ${s} ${z} ${this.k}"; } }
func call(any f, any v): any { return f(v); }
let o = Over();
io.println([1, "a"].map(o));
io.println(call(o, "b"));
io.println(o("x", z: 9));
io.println(o(...[4]));
try { call(o, true); } catch (Error e) { io.println("${e.class} ${e.message} ${e.stackTrace().first().line()}"); }
`
	want := "[\"int 1\", \"str a 3 7\"]\nstr b 3 7\nstr x 9 7\nint 4\nRuntimeError no matching overload for Over.__invoke 4\n"

	ev, vm := parityOutputs(t, source)

	if ev != want {
		t.Fatalf("evaluator: %s", ev)
	}
	if vm != want {
		t.Fatalf("vm: %s", vm)
	}
}
