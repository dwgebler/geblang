package bytecode_test

import "testing"

// Nothing capped open connections, so idle clients could exhaust file descriptors.
func TestParityHTTPMaxConnections(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import net;
import async;
func ok(dict<string, any> r): dict<string, any> { return {"status": 200, "body": "ok"}; }
let c = http.listen("127.0.0.1:0", ok, {"maxConnections": 2});
let addr = http.serverAddr(c);
let a1 = net.connectTcp(addr);
let a2 = net.connectTcp(addr);
await async.sleep(100);
let t = async.run(func(): int { return http.get("http://${addr}/")["status"] as int; });
await async.sleep(300);
io.println("third waiting: ${!async.done(t)}");
net.close(a1);
io.println("third after a close: ${async.await(t)}");
net.close(a2);
http.close(c);
try { http.listen("127.0.0.1:0", ok, {"maxConnections": -1}); } catch (Error e) { io.println(e.message.contains("maxConnections must be a non-negative int")); }
`)
	want := "third waiting: true\nthird after a close: 200\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
