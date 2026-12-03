package bytecode_test

import "testing"

func TestParityHTTPClientPhaseTimeouts(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;
import net;
import sys;

func slowHeaders(dict<string, any> r): dict<string, any> {
    sys.sleep(800);
    return {"status": 200, "body": "late"};
}
func slowBody(dict<string, any> r): any {
    return http.stream(func(any stream): void {
        http.streamWrite(stream, "first\n");
        http.streamFlush(stream);
        sys.sleep(800);
        http.streamWrite(stream, "second\n");
    });
}
func pausedBody(dict<string, any> r): any {
    return http.stream(func(any stream): void {
        for (i in 0..<3) {
            http.streamWrite(stream, "line ${i}\n");
            http.streamFlush(stream);
            sys.sleep(150);
        }
    });
}
func report(string label, func f): void {
    try {
        f();
        io.println(label + ": ok");
    } catch (TimeoutError e) {
        string msg = e.message.startsWith("http ") ? " " + e.message.split(" 127.0.0.1")[0] : "";
        io.println(label + ": TimeoutError" + msg);
    } catch (IOError e) {
        io.println(label + ": IOError " + e.message);
    }
}

let h = http.listen("127.0.0.1:0", slowHeaders);
let b = http.listen("127.0.0.1:0", slowBody);
let p = http.listen("127.0.0.1:0", pausedBody);
let stall = net.serve("127.0.0.1", 0, func(dict<string, any> sock): void { sys.sleep(800); });
let hu = "http://" + http.serverAddr(h) + "/";
let bu = "http://" + http.serverAddr(b) + "/";
let pu = "http://" + http.serverAddr(p) + "/";
let su = "https://" + (stall["localAddr"] as string) + "/";

report("connect", func(): any { return http.requestWithOptions({"url": su, "connectTimeoutMs": 200}); });
report("headers", func(): any { return http.requestWithOptions({"url": hu, "readTimeoutMs": 200}); });
report("body", func(): any { return http.requestWithOptions({"url": bu, "readTimeoutMs": 200}); });
report("paused", func(): any { return http.requestWithOptions({"url": pu, "readTimeoutMs": 400}); });
report("overall", func(): any { return http.requestWithOptions({"url": pu, "readTimeoutMs": 400, "timeoutMs": 250}); });
let c = http.newClient({"readTimeoutMs": 200});
report("client default", func(): any { return c.get(hu); });
report("client override", func(): any { return c.request({"url": hu, "readTimeoutMs": 2000}); });
report("client connect", func(): any { return http.newClient({"connectTimeoutMs": 200}).get(su); });
report("async", func(): any { return await c.requestAsync({"url": hu}); });
report("stream", func(): any {
    let s = http.requestStream({"url": bu, "readTimeoutMs": 200});
    io.println("stream line: " + (s.read() as string));
    return s.read();
});
http.close(h);
http.close(b);
http.close(p);
net.closeListener(stall["handle"]);
`)
	want := `connect: TimeoutError http connectTimeoutMs (200ms) exceeded while connecting to
headers: TimeoutError http readTimeoutMs (200ms) exceeded awaiting response headers from
body: TimeoutError http readTimeoutMs (200ms) exceeded waiting for response body data from
paused: ok
overall: TimeoutError
client default: TimeoutError http readTimeoutMs (200ms) exceeded awaiting response headers from
client override: ok
client connect: TimeoutError http connectTimeoutMs (200ms) exceeded while connecting to
async: TimeoutError http readTimeoutMs (200ms) exceeded awaiting response headers from
stream line: first
stream: TimeoutError http readTimeoutMs (200ms) exceeded waiting for response body data from
`
	if ev != want || vm != want {
		t.Fatalf("phase timeouts:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
