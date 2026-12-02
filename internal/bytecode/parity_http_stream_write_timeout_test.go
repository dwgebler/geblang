package bytecode_test

import "testing"

// Streamed responses had no write deadline, so a client that stopped reading pinned the handler forever.
func TestParityHTTPStreamWriteTimeout(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import net;
import sys;
import async.channel as ch;
let results = ch.Channel<string>(1);
let s = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    if (r["path"] == "/quiet") {
        return http.stream(func(any stream): void {
            http.streamWrite(stream, "a");
            http.streamFlush(stream);
            sys.sleep(400);
            http.streamWrite(stream, "b");
        });
    }
    return http.stream(func(any stream): void {
        string chunk = "z".repeat(256 * 1024);
        try {
            for (i in 0..<2000) { http.streamWrite(stream, chunk); http.streamFlush(stream); }
            results.send("completed");
        } catch (TimeoutError e) {
            results.send("TimeoutError");
        }
    });
}, {"shareHandler": true, "writeTimeoutMs": 200});
let stuck = net.connectTcp(http.serverAddr(s));
net.write(stuck, "GET / HTTP/1.1\r\nHost: x\r\n\r\n" as bytes);
io.println(results.recv());
net.close(stuck);
io.println(http.get("http://${http.serverAddr(s)}/quiet")["body"]);
http.close(s);
`)
	want := "TimeoutError\nab\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
