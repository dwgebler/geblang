package bytecode_test

import "testing"

func TestModuleHandlers_KeepTheirObjectsUntilTheCallbackEnds(t *testing.T) {
	// Arrange
	donor := `module xapp;
import async;
import http;
import store;
import websocket;

export let events = store.Store();
func note(string event): void { events.set("${events.incr("count")}", event); }

class Res {
    string name;
    bool open = true;
    func Res(string name) { this.name = name; note("open ${name}"); }
    func ~Res() { this.open = false; note("close ${this.name}"); }
}

export func handle(http.Request req): any {
    let r = Res("handler");
    if (req.path == "/ws") {
        return websocket.upgrade(func(any conn): void {
            let inner = Res("callback");
            websocket.sendText(conn, "handler open=${r.open}");
            websocket.close(conn);
        });
    }
    if (req.path == "/task") {
        return async.run(func(): http.Response {
            let inner = Res("task");
            async.await(async.sleep(5));
            return http.response("handler open=${r.open}");
        });
    }
    if (req.path == "/plain") { return http.response("handler open=${r.open}"); }
    return http.stream(func(any h): void {
        let inner = Res("callback");
        http.streamWrite(h, "handler open=${r.open}");
    });
}
`
	source := `import async;
import http;
import io;
import websocket;
import xapp;

int printed = 0;
for (path, expected in {"/plain": 2, "/stream": 4, "/task": 4, "/ws": 4}) {
    let s = http.listen("127.0.0.1:0", xapp.handle);
    string text = "";
    if (path == "/ws") {
        let c = websocket.connect("ws://" + http.serverAddr(s) + path);
        text = websocket.readText(c);
        websocket.close(c);
    } else {
        text = http.get("http://" + http.serverAddr(s) + path).text();
    }
    http.shutdown(s);
    # A stop does not wait for a WebSocket callback.
    for (tries in range(1, 1000)) {
        if (xapp.events.get("${printed + expected}") != null) { break; }
        async.await(async.sleep(5));
    }
    list<string> seen = [];
    while (printed < (xapp.events.get("count") as int)) {
        printed = printed + 1;
        seen.push(xapp.events.get("${printed}") as string);
    }
    io.println("${path} ${text}: ${seen.join(", ")}");
}
`
	want := `/plain handler open=true: open handler, close handler
/stream handler open=true: open handler, open callback, close callback, close handler
/task handler open=true: open handler, open task, close task, close handler
/ws handler open=true: open handler, open callback, close callback, close handler
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"xapp.gb": donor}, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
