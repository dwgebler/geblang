package bytecode_test

import "testing"

func TestHTTPWait_ReturnsOnceTheStopHasCompleted(t *testing.T) {
	// Arrange
	source := `import async;
import http;
import io;
import store;

let flags = store.Store();

func hold(): void { flags.set("arrived", true); while (flags.get("release") != true) { async.await(async.sleep(2)); } }
func handler(http.Request r): any {
    if (r.path == "/stream") { return http.stream(func(any s): void { http.streamWrite(s, "a"); hold(); http.streamWrite(s, "b"); }); }
    if (r.path == "/held") { hold(); return http.response("held"); }
    return http.response("ok");
}
func start(string path): dict<string, any> {
    flags.set("arrived", false);
    flags.set("release", false);
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": true});
    let u = "http://" + http.serverAddr(s);
    let reply = async.run(func(): string { try { return http.get(u + path).text(); } catch (Error e) { return "cut"; } });
    while (flags.get("arrived") != true) { async.await(async.sleep(2)); }
    return {"server": s, "url": u, "reply": reply};
}
func stopping(string url): void {
    while (true) {
        try { http.get(url + "/ping").text(); } catch (Error e) { return; }
        async.await(async.sleep(2));
    }
}
func shutdown(dict<string, any> run, int timeoutMs): string {
    try { http.shutdown(run["server"], timeoutMs); return "stopped"; } catch (TimeoutError e) { return "timed out"; }
}
func waiter(dict<string, any> run, string name): any {
    return async.run(func(): string { http.wait(run["server"]); return flags.get("release") == true ? "${name} after the request" : "${name} during the request"; });
}

for (path in ["/held", "/stream"]) {
    let run = start(path);
    let early = waiter(run, "early wait");
    let stop = async.run(func(): string { return shutdown(run, 0); });
    stopping(run["url"] as string);
    let late = waiter(run, "late wait");
    async.await(async.sleep(40));
    flags.set("release", true);
    io.println("${path}: ${async.await(run["reply"])}, ${async.await(stop)}, ${async.await(early)}, ${async.await(late)}");
    http.wait(run["server"]);
}

let slow = start("/held");
let released = waiter(slow, "wait");
io.println("deadline: ${shutdown(slow, 60)}, ${async.await(released)}");
flags.set("release", true);
io.println(async.await(slow["reply"]));

let cut = start("/held");
let first = async.run(func(): string { return shutdown(cut, 0); });
stopping(cut["url"] as string);
io.println("second shutdown: ${shutdown(cut, 30)}");
http.close(cut["server"]);
io.println("closed: ${async.await(cut["reply"])}, ${async.await(first)}");
flags.set("release", true);

let idle = http.listen("127.0.0.1:0", handler);
http.close(idle);
http.close(idle);
http.shutdown(idle);
http.wait(idle);
io.println("stopped twice");
`
	want := `/held: held, stopped, early wait after the request, late wait after the request
/stream: ab, stopped, early wait after the request, late wait after the request
deadline: timed out, wait during the request
held
second shutdown: timed out
closed: cut, stopped
stopped twice
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
