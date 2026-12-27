package bytecode_test

import (
	"strings"
	"testing"
)

const sharedCallbacksProgram = `import async;
import async.channel as ch;
import http;
import io;
import net;
import web;
import websocket;
import varsouter;

int hits = 0;
any mixed = null;
let entered = ch.Channel<int>(0);
let go = ch.Channel<int>(0);
func mark(): string {
    hits = hits + 1;
    mixed = hits % 2 == 0 ? hits : "odd";
    varsouter.raise(1);
    async.await(async.run(func(): void { hits = hits + 10; }));
    entered.send(1);
    go.recv();
    return "${hits} ${mixed} ${varsouter.level}";
}
func plain(http.Request r): http.Response { return http.response(mark()); }
func ok(http.Request r): http.Response { return http.response("ok"); }
func routes(callable register): any { let app = web.new(); register(app); return func(dict<string, any> r): any { return web.handle(app, r); }; }
func streaming(http.Request r): dict<string, any> { return {"status": 200, "stream": func(http.StreamHandle s): void { http.streamWrite(s, mark()); http.streamClose(s); }}; }
func socket(http.Request r): dict<string, any> { return {"websocket": func(any c): void { websocket.sendText(c, mark()); }}; }
func connection(dict<string, any> c): void { io.write(c["stream"], mark()); io.close(c["stream"]); }
func reset(): void { hits = 0; mixed = null; varsouter.raise(-varsouter.level); }
func drive(string kind, callable ask): void {
    reset();
    let first = async.run(ask);
    entered.recv();
    io.println("${kind} during: ${hits} ${mixed} ${varsouter.level}");
    let second = async.run(ask);
    entered.recv();
    io.println("  both during: ${hits} ${mixed} ${varsouter.level}");
    hits = 50; mixed = "program"; varsouter.raise(5);
    go.send(1); go.send(1);
    io.println("  replies: ${async.await(first)}; ${async.await(second)}; ${hits}");
}
func overHttp(string kind, any handler): void {
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": true});
    let url = "http://" + http.serverAddr(s) + "/";
    drive(kind, func(): string { return http.get(url).text(); });
    http.close(s);
}
overHttp("handler", plain);
overHttp("route", routes(func(any app): void { web.get(app, "/", plain); }));
overHttp("before", routes(func(any app): void { web.before(app, func(any r): any { return http.response(mark()); }); web.get(app, "/", ok); }));
overHttp("after", routes(func(any app): void { web.get(app, "/", ok); web.after(app, func(any r, any reply): any { return http.response(mark()); }); }));
overHttp("stream", streaming);
let ws = http.listen("127.0.0.1:0", socket, {"shareHandler": true});
drive("websocket", func(): string { let c = websocket.connect("ws://" + http.serverAddr(ws) + "/"); defer websocket.close(c); return websocket.readText(c) as string; });
http.close(ws);
let tcp = net.serve("127.0.0.1", 0, connection, {"shareHandler": true});
let parts = (tcp["localAddr"] as string).split(":");
let port = parts[parts.length() - 1] as int;
drive("connection", func(): string { let c = net.dial("127.0.0.1", port); defer io.close(c["stream"]); return "${io.readAll(c["stream"])}"; });
net.closeListener(tcp["handle"]);
`

func TestSharedServerCallbacks_AssignmentsAreSeenWhileTheCallbackRuns(t *testing.T) {
	var want strings.Builder
	for _, kind := range []string{"handler", "route", "before", "after", "stream", "websocket", "connection"} {
		want.WriteString(kind + " during: 11 odd 1\n  both during: 22 12 2\n  replies: 50 program 7; 50 program 7; 50\n")
	}
	dir := writeModules(t, countingModules)

	ev, vm := parityOutputsModulesDir(t, dir, sharedCallbacksProgram)

	if ev != want.String() {
		t.Errorf("evaluator:\n%s\nwant:\n%s", ev, want.String())
	}
	if vm != want.String() {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want.String())
	}
}

func TestSharedServerCallback_StartedInsideAnIsolatedRequest_SharesOnlyWithThatRequest(t *testing.T) {
	const want = "inner 2 of 2\ninner 2 of 2\nprogram 0\n"

	ev, vm := parityOutputsModulesDir(t, t.TempDir(), `import http;
import io;
int hits = 0;
func inner(http.Request r): http.Response { hits = hits + 1; return http.response("inner ${hits}"); }
func outer(http.Request r): http.Response {
    let s = http.listen("127.0.0.1:0", inner, {"shareHandler": true});
    defer http.close(s);
    let url = "http://" + http.serverAddr(s);
    http.get(url);
    let last = http.get(url).text();
    return http.response("${last} of ${hits}");
}
let server = http.listen("127.0.0.1:0", outer);
let url = "http://" + http.serverAddr(server);
io.println(http.get(url).text());
io.println(http.get(url).text());
http.close(server);
io.println("program ${hits}");
`)

	if ev != want {
		t.Errorf("evaluator: %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: %q, want %q", vm, want)
	}
}

func TestWatchCallback_AssignmentsAreSeenWhileTheCallbackRuns(t *testing.T) {
	const want = "during 1 seen 1\nafter 5 5\n"

	ev, vm := parityOutputsModulesDir(t, t.TempDir(), `import async.channel as ch;
import io;
import watch;
int hits = 0;
let entered = ch.Channel<int>(0);
let go = ch.Channel<int>(0);
let left = ch.Channel<string>(0);
func run(): void {
    any own = 0;
    let file = io.tempFile("shared-vars");
    let h = watch.start(file, func(dict<string, any> e): void {
        if (hits > 0) { return; }
        hits = 1;
        own = "seen ${hits}";
        entered.send(1);
        go.recv();
        left.send("${hits} ${own}");
    });
    io.writeText(file, "changed");
    entered.recv();
    io.println("during ${hits} ${own}");
    hits = 5;
    own = 5;
    go.send(1);
    io.println("after ${left.recv()}");
    watch.stop(h);
    io.remove(file);
}
run();
`)

	if ev != want {
		t.Errorf("evaluator: %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: %q, want %q", vm, want)
	}
}
