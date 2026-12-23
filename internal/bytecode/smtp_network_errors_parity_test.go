package bytecode_test

import "testing"

func TestParitySMTP_NetworkFailuresAreIOError(t *testing.T) {
	// Arrange
	source := `import io;
import smtp;
import sockets;
let closed = sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {});
int refused = closed.localAddr().split(":")[1] as int;
closed.close();
let hangup = sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void { s.close(); });
int eof = hangup.localAddr().split(":")[1] as int;
let plain = sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void { s.write("220 not tls\r\n"); s.read(1); });
int notTls = plain.localAddr().split(":")[1] as int;
dict<string, any> msg = {"from": "a@example.com", "to": ["b@example.com"], "subject": "s", "text": "t"};
let send = smtp.send;
for (cfg in [
    {"host": "127.0.0.1", "port": refused, "requireTLS": false},
    {"host": "127.0.0.1", "port": eof, "requireTLS": false, "timeoutMs": 5000},
    {"host": "127.0.0.1", "port": notTls, "tls": true, "timeoutMs": 5000}
]) {
    for (f in [func(): any { return smtp.send(cfg, msg); }, func(): any { return send(cfg, msg); }]) {
        try {
            f();
        } catch (IOError e) {
            io.println("${typeof(e)} " + (e.message.startsWith("smtp.send ") ? "labelled" : e.message));
        }
    }
}
hangup.close();
plain.close();
`
	want := "IOError labelled\nIOError labelled\nIOError labelled\nIOError labelled\nTlsError labelled\nTlsError labelled\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
