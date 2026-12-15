package bytecode_test

import "testing"

func TestParityHTTPForwardedEntryWithPort_ResolvesToProxyAppendedClient(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let s = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": r["clientIp"]};
}, {"trustedProxies": ["127.0.0.1", "10.0.0.0/8"]});
let base = "http://" + http.serverAddr(s) + "/";
for (string xff in ["10.9.9.9, 198.51.100.7:4711", "10.9.9.9, [2001:db8::7]:4711", "10.9.9.9, [2001:db8::8]", "203.0.113.1, 10.0.0.5:80", "203.0.113.1, bogus:x, 10.0.0.5"]) {
    io.println(http.request("GET", base, "", {"X-Forwarded-For": xff}).text());
}
http.close(s);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "198.51.100.7\n2001:db8::7\n2001:db8::8\n203.0.113.1\n10.0.0.5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
