package bytecode_test

import "testing"

func TestParityWebSocketAllowedOrigins(t *testing.T) {
	prog := `
import http;
import io;
import websocket;
func echo(dict<string, any> req): dict<string, any> {
    return websocket.upgrade(func(any conn): void {
        websocket.sendText(conn, "hello");
    });
}
let server = http.listen("127.0.0.1:0", echo, {"webSocketAllowedOrigins": ["https://app.example.com:443"]});
string url = "ws://" + http.serverAddr(server) + "/";
for (origin in ["https://app.example.com", "https://app.example.com:8443", "https://evil.example.com"]) {
    try {
        let conn = websocket.connect(url, {"Origin": origin});
        io.println(origin + " " + websocket.readText(conn));
        websocket.close(conn);
    } catch (IOError e) {
        io.println(origin + " refused");
    }
}
http.close(server);
try {
    http.listen("127.0.0.1:0", echo, {"webSocketAllowedOrigins": ["app.example.com"]});
} catch (Error e) {
    io.println(e.message);
}
`
	want := "https://app.example.com hello\nhttps://app.example.com:8443 refused\nhttps://evil.example.com refused\n" +
		"http.listen opts.webSocketAllowedOrigins entry \"app.example.com\" is not an origin such as \"https://app.example.com\"\n"
	ev, vm := parityOutputsStdlib(t, prog)
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}
