package bytecode_test

import "testing"

func TestParityHTTPServerDefaultBodyTimeout(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;
import net;
import time;
func echo(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "ok", "headers": {}};
}
let server = http.listen("127.0.0.1:0", echo);
let addr = http.serverAddr(server);
let stalled = net.dial("127.0.0.1", addr.split(":")[1] as int);
int started = time.monotonic();
io.write(stalled["stream"], "POST /in HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\na");
let reply = io.readAll(stalled["stream"]);
int waited = time.monotonic() - started;
io.println(reply.contains("408 Request Timeout"));
io.println(waited >= 14500 && waited < 30000);
http.close(server);
`)
	want := "true\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("default body timeout:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
