package bytecode_test

import "testing"

func TestParityTrustedProxy_ForwardedHostAcceptsUnderscoresInLabels(t *testing.T) {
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
let trusted = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": r["host"] as string};
}, {"trustedProxies": ["127.0.0.1"]});
for (h in ["_svc.api_v2.example.com:8443", "my_host_", "a_b-.example", "a_b@evil.example", "a_b..example", "a_b.example/x"]) {
    io.println(probe(trusted, "X-Forwarded-Host: ${h}\r\n"));
}
http.close(trusted);
`
	want := "_svc.api_v2.example.com:8443\nmy_host_\norigin\norigin\norigin\norigin\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
