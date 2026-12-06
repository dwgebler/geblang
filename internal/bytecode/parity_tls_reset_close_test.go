package bytecode_test

import "testing"

// A TLS close whose close_notify write hits a peer reset raised IOError; the connection is released, so it is a clean close.
func TestParityTLSCloseAfterPeerResetIsClean(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import net;
import sockets;

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "ok"};
}, {"tls": {"selfSigned": true}});
let addr = http.serverAddr(server);

func writeUntilReset(any write): string {
    write("POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100000000\r\n\r\n");
    string chunk = "x".repeat(65536);
    for (i in 0..<2000) {
        try { write(chunk); } catch (IOError e) { return "reset"; }
    }
    return "never reset";
}

func attempt(any action): string {
    try { action(); } catch (Error e) { return "raised ${typeof(e)}"; }
    return "clean";
}

let conn = net.connectTcp(addr, {"tls": {"verify": false}});
io.println("net: ${writeUntilReset(func(string d): void { net.write(conn, d); })}");
io.println("net.close: ${attempt(func(): void { net.close(conn); })}");
io.println("net.close again: ${attempt(func(): void { net.close(conn); })}");

let parts = net.splitHostPort(addr);
let sock = sockets.dial(parts["host"], (parts["port"] as string).toInt(), {"tls": {"verify": false}});
io.println("socket: ${writeUntilReset(func(string d): void { sock.write(d); })}");
io.println("Socket.close: ${attempt(func(): void { sock.close(); })} ${sock.isClosed()}");
http.close(server);
`)
	want := "net: reset\nnet.close: clean\nnet.close again: raised RuntimeError\nsocket: reset\nSocket.close: clean true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
