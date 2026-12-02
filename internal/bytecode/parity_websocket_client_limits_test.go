package bytecode_test

import "testing"

// websocket.connect had no message limit or deadlines, so a hostile or silent server could exhaust memory or block reads forever.
func TestParityWebSocketClientLimits(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import async.channel as ch;
import web.websocket as ws;
let release = ch.Channel<bool>(1);
let s = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
    return ws.upgrade(func(ws.Connection conn): void {
        if (request["path"] == "/big") {
            try { conn.sendText("x".repeat(2 * 1024 * 1024)); conn.readText(); } catch (IOError e) { }
            return;
        }
        release.recv();
    });
}, {"shareHandler": true, "webSocketPingIntervalMs": 0});
let base = "ws://${http.serverAddr(s)}";
let big = ws.connect(base + "/big");
try { big.readText(); } catch (IOError e) { io.println(e.message.contains("exceeds the maxMessageBytes limit")); }
big.close();
let raised = ws.connect(base + "/big", {"maxMessageBytes": 4 * 1024 * 1024});
io.println(raised.readText().length());
raised.close();
let quiet = ws.connect(base + "/quiet", {"idleTimeoutMs": 200});
try { quiet.readText(); } catch (TimeoutError e) { io.println("TimeoutError"); }
quiet.close();
release.send(true);
try { ws.connect(base + "/", {"writeTimeoutMs": -1}); } catch (Error e) { io.println(e.message.contains("writeTimeoutMs must be a non-negative int")); }
http.close(s);
`)
	want := "true\n2097152\nTimeoutError\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
