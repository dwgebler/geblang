package bytecode_test

import "testing"

func TestParityHTTPServer_RefusesPathsWhoseDecodingEscapesTheRoute(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import sockets;
let s = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
    io.println("handler ran for ${r.rawPath}");
    return http.response("${r.path} ${r.rawPath}", 200);
});
let port = http.serverAddr(s).split(":")[1] as int;
for (string target in ["/users/%2E%2E/delete", "/users/a%2Fb/delete", "/users/..%2Fadmin/delete", "/users/x%2F..%2F..%2Fadmin/delete", "/a%5Cb", "/a%5cb", "/a%2fb", "/x/%2e%2E/y", "/x/.%2e/y", "/x/%2E./y", "/x/%2e/y", "/a%252Fb", "/x/%252e%252e/y", "/a%20b/caf%C3%A9", "/a/x/../b", "/%2e%2e"]) {
    let c = sockets.dial("127.0.0.1", port);
    c.write("GET ${target} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n");
    let parts = c.readAll().split("\r\n\r\n");
    c.close();
    let head = parts[0].split("\r\n");
    list<string> kept = [head[0]];
    for (string line in head) {
        let lower = line.lower();
        if (lower.startsWith("content-type:") || lower.startsWith("x-content-type-options:")) {
            kept.push(line);
        }
    }
    io.println("${target} | ${kept.join(" | ")} | ${parts[1].trim()}");
}
http.close(s);
`
	want := "/users/%2E%2E/delete | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/users/a%2Fb/delete | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/users/..%2Fadmin/delete | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/users/x%2F..%2F..%2Fadmin/delete | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/a%5Cb | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/a%5cb | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/a%2fb | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/x/%2e%2E/y | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/x/.%2e/y | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/x/%2E./y | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"/x/%2e/y | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n" +
		"handler ran for /a%252Fb\n" +
		"/a%252Fb | HTTP/1.1 200 OK | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | /a%2Fb /a%252Fb\n" +
		"handler ran for /x/%252e%252e/y\n" +
		"/x/%252e%252e/y | HTTP/1.1 200 OK | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | /x/%2e%2e/y /x/%252e%252e/y\n" +
		"handler ran for /a%20b/caf%C3%A9\n" +
		"/a%20b/caf%C3%A9 | HTTP/1.1 200 OK | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | /a b/café /a%20b/caf%C3%A9\n" +
		"handler ran for /a/x/../b\n" +
		"/a/x/../b | HTTP/1.1 200 OK | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | /a/b /a/x/../b\n" +
		"/%2e%2e | HTTP/1.1 400 Bad Request | Content-Type: text/plain; charset=utf-8 | X-Content-Type-Options: nosniff | invalid request path\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityHTTPServer_RefusesEncodedSeparatorsNextToCharactersGoReencodes(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import http.server as files;
import sockets;
import websocket;

func statusLine(int port, string line): string {
    let c = sockets.dial("127.0.0.1", port);
    c.write(line);
    let status = c.readLine() ?? "";
    c.close();
    return status.trim();
}

func send(int port, string line): string {
    let c = sockets.dial("127.0.0.1", port);
    c.write(line);
    let parts = c.readAll().split("\r\n\r\n");
    c.close();
    return "${parts[0].split("\r\n")[0]} | ${parts.length > 1 ? parts[1].trim() : ""}";
}

let echo = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
    return http.response("${r.path} ${r.rawPath}", 200);
});
let port = http.serverAddr(echo).split(":")[1] as int;
for (string target in ["/users/a|%2Fb/delete", "/users/a%2Fb/delete{", "/users/a}%2Fb", "/x/%2e%2e/y^", "/a%2F..%2F..%2Fadmin` + "`" + `", "/a%5Cb\"", "/a\\b", "/files/x\\..\\y", "/a%252Fb|", "/a|b", "http://x/a|%2Fb", "http://x/a|b"]) {
    io.println("${target} | " + send(port, "GET ${target} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"));
}
io.println("* | " + send(port, "OPTIONS * HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"));
http.close(echo);

let ws = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
    return websocket.upgrade(func(any conn): void {});
});
let wsPort = http.serverAddr(ws).split(":")[1] as int;
for (string target in ["/ws/a|%2Fb", "/ws/a|b"]) {
    io.println("ws ${target} | " + statusLine(wsPort, "GET ${target} HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"));
}
http.close(ws);

let fileServer = http.listen("127.0.0.1:0", files.handler("."));
let staticPort = http.serverAddr(fileServer).split(":")[1] as int;
for (string target in ["/a|%2F..%2F..%2Fetc%2Fpasswd", "/%2e%2e/etc/passwd^"]) {
    io.println("static ${target} | " + send(staticPort, "GET ${target} HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n"));
}
http.close(fileServer);
`
	refused := " | HTTP/1.1 400 Bad Request | invalid request path\n"
	want := "/users/a|%2Fb/delete" + refused +
		"/users/a%2Fb/delete{" + refused +
		"/users/a}%2Fb" + refused +
		"/x/%2e%2e/y^" + refused +
		"/a%2F..%2F..%2Fadmin`" + refused +
		"/a%5Cb\"" + refused +
		"/a\\b" + refused +
		"/files/x\\..\\y" + refused +
		"/a%252Fb| | HTTP/1.1 200 OK | /a%2Fb| /a%252Fb|\n" +
		"/a|b | HTTP/1.1 200 OK | /a|b /a|b\n" +
		"http://x/a|%2Fb" + refused +
		"http://x/a|b | HTTP/1.1 200 OK | /a|b /a|b\n" +
		"* | HTTP/1.1 200 OK | \n" +
		"ws /ws/a|%2Fb | HTTP/1.1 400 Bad Request\n" +
		"ws /ws/a|b | HTTP/1.1 101 Switching Protocols\n" +
		"static /a|%2F..%2F..%2Fetc%2Fpasswd" + refused +
		"static /%2e%2e/etc/passwd^" + refused

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
