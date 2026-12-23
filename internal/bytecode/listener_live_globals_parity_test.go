package bytecode_test

import "testing"

const listenerGlobalsDonor = `module lgdonor;
import http;
import websocket;
int n = 1;
dict<string, int> box = {"v": 1};
class H {
    int mine = 0;
    func say(): string { n = n + 1; this.mine = this.mine + 1; return "${n}/${box["v"]}/${this.mine}/${this == held}"; }
    func handle(dict<string, any> r): any { return {"status": 200, "body": this.say()}; }
    func streamed(dict<string, any> r): any { return http.stream(func(http.StreamHandle s): void { http.streamWrite(s, this.say()); http.streamClose(s); }); }
    func socket(dict<string, any> r): any { return {"websocket": func(any c): void { websocket.sendText(c, this.say()); }}; }
}
let held = H();
func plain(dict<string, any> r): any { return {"status": 200, "body": held.say()}; }
export func start(string kind, dict<string, any> opts): any {
    let h = held;
    dict<string, any> kinds = {"plain": plain, "method": h.handle, "stream": h.streamed, "socket": h.socket,
        "closure": func(dict<string, any> r): any { return h.handle(r); }};
    return http.listen("127.0.0.1:0", kinds[kind], opts);
}
export func set(int v): void { n = v; box = {"v": v}; held.mine = v; }
`

func TestServerHandler_ModuleVariableSetAfterListenerFunctionReturned_IsSeen(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"lgdonor.gb": listenerGlobalsDonor}, `import http;
import io;
import websocket;
import lgdonor as d;
func ask(any server, string kind): string {
    if (kind == "socket") {
        let c = websocket.connect("ws://" + http.serverAddr(server) + "/");
        let text = websocket.readText(c);
        websocket.close(c);
        return text;
    }
    return http.get("http://" + http.serverAddr(server) + "/").text();
}
for (kind in ["plain", "method", "stream", "closure", "socket"]) {
    d.set(1);
    let server = d.start(kind, {});
    list<string> got = [];
    for (v in [41, 70]) { d.set(v); got.push(ask(server, kind)); got.push(ask(server, kind)); }
    http.close(server);
    io.println("${kind} ${got}");
}
d.set(1);
let shared = d.start("method", {"shareHandler": true});
d.set(41);
io.println(ask(shared, "method") + " " + ask(shared, "method"));
http.close(shared);
`)
	row := ` ["42/41/42/true", "42/41/42/true", "71/70/71/true", "71/70/71/true"]` + "\n"
	want := "plain" + row + "method" + row + "stream" + row + "closure" + row + "socket" + row + "42/41/42/true 43/41/43/true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestServerHandler_ModuleVariableSetDuringRequests_StaysConsistent(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"lgdonor.gb": listenerGlobalsDonor}, `import async;
import http;
import io;
import lgdonor as d;
let server = d.start("method", {});
let url = "http://" + http.serverAddr(server) + "/";
let tasks = [];
for (i in 0..<24) {
    tasks.push(async.run(func(): any { return http.get(url).text(); }));
    d.set(i);
}
int answered = 0;
for (body in async.await(async.all(tasks))) { if ((body as string).endsWith("/true")) { answered = answered + 1; } }
http.close(server);
io.println(answered);
`)
	if ev != "24\n" || vm != "24\n" {
		t.Fatalf("evaluator %q, vm %q, want 24", ev, vm)
	}
}
