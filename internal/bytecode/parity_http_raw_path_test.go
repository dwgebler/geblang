package bytecode_test

import "testing"

func TestParityHTTPRawPath_KeepsClientSpellingBesideCleanedPath(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import sockets;
import web.http as wh;
let s = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
    return http.response("${r.path} ${r.rawPath} ${r.toDict()["rawPath"]}", 200);
});
let port = http.serverAddr(s).split(":")[1] as int;
for (string target in ["/a/x/../b", "/x//y/./z", "/files/..%252fsecret", "/caf%C3%A9", "/plain"]) {
    let c = sockets.dial("127.0.0.1", port);
    c.write("GET ${target} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n");
    let reply = c.readAll();
    c.close();
    io.println(reply.split("\r\n\r\n")[1]);
}
http.close(s);
io.println(wh.Request({"method": "GET", "path": "/built", "headers": {}}).rawPath());
io.println(wh.Context({"method": "GET", "path": "/p", "rawPath": "/%70", "headers": {}}).rawPath());
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "/a/b /a/x/../b /a/x/../b\n" +
		"/x/y/z /x//y/./z /x//y/./z\n" +
		"/files/..%2fsecret /files/..%252fsecret /files/..%252fsecret\n" +
		"/café /caf%C3%A9 /caf%C3%A9\n" +
		"/plain /plain /plain\n" +
		"/built\n" +
		"/%70\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityIPSetEntries_ListsSortedNormalisedEntries(t *testing.T) {
	// Arrange
	source := `import io;
import net;
let set = net.ipSet(["10.0.0.0/8", "192.0.2.7", "::ffff:198.51.100.1", "2001:db8::/32", "10.1.2.3"]);
set.remove("10.1.2.3");
set.add("203.0.113.0/24", 3600);
io.println(set.entries());
io.println(net.ipSet().entries());
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "[\"10.0.0.0/8\", \"192.0.2.7\", \"198.51.100.1\", \"203.0.113.0/24\", \"2001:db8::/32\"]\n[]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
