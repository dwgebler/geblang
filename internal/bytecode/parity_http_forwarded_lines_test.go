package bytecode_test

import "testing"

// Only the first X-Forwarded-* line was read, so a client-sent line hid the address a trusted proxy appended.
func TestParityHTTPForwardedHeaderLinesJoin(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import sockets;
let s = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": "${r["clientIp"]} ${r["scheme"]} ${r["host"]}"};
}, {"trustedProxies": ["127.0.0.1"]});
let c = sockets.dial("127.0.0.1", http.serverAddr(s).split(":")[1] as int);
c.write("GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\nX-Forwarded-For: 203.0.113.66\r\nX-Forwarded-For: 198.51.100.9\r\nX-Forwarded-Proto: https\r\nX-Forwarded-Proto: http\r\nX-Forwarded-Host: a.example\r\n\r\n");
let reply = c.readAll();
c.close();
io.println(reply.split("\r\n\r\n")[1]);
http.close(s);
`)
	want := "198.51.100.9 https a.example\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
