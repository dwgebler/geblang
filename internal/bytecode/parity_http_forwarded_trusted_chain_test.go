package bytecode_test

import "testing"

func TestParityHTTPForwardedAllTrustedChain_ReturnsLeftmostValidIP(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import sockets;
let s = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": r["clientIp"]};
}, {"trustedProxies": ["127.0.0.1", "10.0.0.0/8"]});
let port = http.serverAddr(s).split(":")[1] as int;
for (string xff in ["spoofed, 10.0.0.5", "spoofed", "not-an-ip, 10.0.0.7, 127.0.0.1", "203.0.113.9, 10.0.0.5"]) {
    let c = sockets.dial("127.0.0.1", port);
    c.write("GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\nX-Forwarded-For: ${xff}\r\n\r\n");
    let reply = c.readAll();
    c.close();
    io.println(reply.split("\r\n\r\n")[1]);
}
http.close(s);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "10.0.0.5\n127.0.0.1\n10.0.0.7\n203.0.113.9\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
