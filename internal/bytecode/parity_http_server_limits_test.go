package bytecode_test

import "testing"

// Servers had no default body limit, read bodies outside the concurrency limit, and let a non-reading client pin a handler.
func TestParityHTTPServerBodyLimitSlotOrderAndWriteTimeout(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import net;
import async;

func ok(dict<string, any> r): dict<string, any> {
    if (r["path"] == "/big") { return {"status": 200, "body": "b".repeat(64 * 1024 * 1024)}; }
    return {"status": 200, "body": "small ${r["body"].length()}"};
}

# Polls for 10s, under the 15s body and 60s write defaults, so only a configured timeout frees the slot.
func statusOnceFree(string addr): int {
    int status = 0;
    for (i in 0..<100) {
        status = http.get("http://${addr}/")["status"];
        if (status == 200) { return status; }
        await async.sleep(100);
    }
    return status;
}

# Reads one response from a raw connection; the first pauses sleep between reads.
func readResponse(any conn, int pauses): string {
    string head = "";
    while (head.indexOf("\r\n\r\n") < 0) {
        let chunk = net.read(conn, 1048576);
        if (chunk.length() == 0) { return "closed before headers"; }
        head = head + (chunk as string);
    }
    let split = head.indexOf("\r\n\r\n");
    int length = 0;
    for (line in head.substring(0, split).split("\r\n")) {
        if (line.lower().startsWith("content-length:")) { length = line.substring(15, line.length()).trim().toInt(); }
    }
    int got = head.length() - split - 4;
    int reads = 0;
    while (got < length) {
        if (reads < pauses) { await async.sleep(100); }
        let chunk = net.read(conn, 1048576);
        if (chunk.length() == 0) { break; }
        got = got + chunk.length();
        reads = reads + 1;
    }
    return "${head.substring(9, 12)} ${got}";
}

# E: 10 MiB default body limit; 0 lifts it.
let d = http.listen("127.0.0.1:0", ok);
string eleven = "x".repeat(11 * 1024 * 1024);
io.println("default 11MiB: ${http.post("http://${http.serverAddr(d)}/", eleven)["status"]}");
io.println("default 1MiB: ${http.post("http://${http.serverAddr(d)}/", "x".repeat(1024 * 1024))["status"]}");
http.close(d);
let u = http.listen("127.0.0.1:0", ok, {"maxBodyBytes": 0});
io.println("unlimited 11MiB: ${http.post("http://${http.serverAddr(u)}/", eleven)["status"]}");
http.close(u);

# F: a slow upload holds its slot until the body timeout, so maxConcurrent bounds buffered bodies.
let p = http.listen("127.0.0.1:0", ok, {"maxConcurrent": 1, "queueSize": 0, "onOverload": "reject", "readBodyTimeoutMs": 2000});
let paddr = http.serverAddr(p);
let slow = net.connectTcp(paddr);
net.write(slow, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\nabc" as bytes);
await async.sleep(150);
io.println("during slow upload: ${http.get("http://${paddr}/")["status"]}");
io.println("after body timeout: ${statusOnceFree(paddr)}");
net.close(slow);
http.close(p);

# G: a client that stops reading a big response frees the slot at the write timeout.
let g = http.listen("127.0.0.1:0", ok, {"maxConcurrent": 1, "queueSize": 0, "onOverload": "reject", "writeTimeoutMs": 300});
let gaddr = http.serverAddr(g);
let stuck = net.connectTcp(gaddr);
net.write(stuck, "GET /big HTTP/1.1\r\nHost: x\r\n\r\n" as bytes);
io.println("after stalled download: ${statusOnceFree(gaddr)}");
net.close(stuck);
http.close(g);

# H: the timeout bounds progress, not the whole response (15 paused reads outlast it), and is cleared for keep-alive.
let h = http.listen("127.0.0.1:0", ok, {"writeTimeoutMs": 1000});
let live = net.connectTcp(http.serverAddr(h));
net.write(live, "GET /big HTTP/1.1\r\nHost: x\r\n\r\n" as bytes);
io.println("slow full download: ${readResponse(live, 15)}");
await async.sleep(1200);
net.write(live, "GET / HTTP/1.1\r\nHost: x\r\n\r\n" as bytes);
io.println("keep-alive request after: ${readResponse(live, 0)}");
net.close(live);
http.close(h);
`)
	want := "default 11MiB: 413\ndefault 1MiB: 200\nunlimited 11MiB: 200\nduring slow upload: 503\nafter body timeout: 200\nafter stalled download: 200\nslow full download: 200 67108864\nkeep-alive request after: 200 7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
