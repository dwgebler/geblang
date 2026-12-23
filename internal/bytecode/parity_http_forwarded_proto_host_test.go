package bytecode_test

import "testing"

func TestParityTrustedProxy_ProtoAndHostTakeTheNearestValidEntry(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import sockets;
func probe(any server, string headers): string {
    let c = sockets.dial("127.0.0.1", http.serverAddr(server).split(":")[1] as int);
    c.write("GET / HTTP/1.1\r\nHost: origin\r\nConnection: close\r\n" + headers + "\r\n");
    string reply = c.readAll();
    c.close();
    return reply.split("\r\n\r\n")[1] as string;
}
let handler = func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": "${r["scheme"]} ${r["host"]}"};
};
let trusted = http.listen("127.0.0.1:0", handler, {"trustedProxies": ["127.0.0.1"]});
let open = http.listen("127.0.0.1:0", handler);
for (h in [
    "X-Forwarded-Proto: http\r\nX-Forwarded-Proto: https\r\n",
    "X-Forwarded-Proto: https, http\r\n",
    "X-Forwarded-Proto: HTTPS\r\n",
    "X-Forwarded-Proto: javascript\r\n",
    "X-Forwarded-Proto: https, \r\n",
    "X-Forwarded-Host: evil.example\r\nX-Forwarded-Host: api.example.com:8443\r\n",
    "X-Forwarded-Host: evil.example, [2001:db8::1]:443\r\n",
    "X-Forwarded-Host: 203.0.113.5\r\n",
    "X-Forwarded-Host: user@evil.example\r\n",
    "X-Forwarded-Host: evil.example/path\r\n",
    "X-Forwarded-Host: a b\r\n",
    "X-Forwarded-Host: api.example.com:0\r\n",
    "X-Forwarded-Host: api.example.com:70000\r\n",
    "X-Forwarded-Host: -bad.example\r\n",
    "X-Forwarded-Host: [1.2.3.4]\r\n"
]) {
    io.println("${probe(trusted, h as string)} | ${probe(open, h as string)}");
}
http.close(trusted);
http.close(open);
`
	want := "https origin | http origin\nhttp origin | http origin\nhttps origin | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp api.example.com:8443 | http origin\nhttp [2001:db8::1]:443 | http origin\nhttp 203.0.113.5 | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp origin | http origin\nhttp origin | http origin\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
