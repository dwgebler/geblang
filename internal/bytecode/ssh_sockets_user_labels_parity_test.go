package bytecode_test

import (
	"fmt"
	"testing"
)

func TestParitySSH_ErrorsNameTheSSHFunctions(t *testing.T) {
	// Arrange
	srv := startSSHTestServer(t)
	defer srv.stop()
	source := fmt.Sprintf(`import io;
import ssh;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (Error e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
class Connector {
    func open(dict<string, any> opts): any { return ssh.connect("alice@127.0.0.1", opts); }
}
let connect = ssh.connect;
show(func(): any { return ssh.connect("alice@127.0.0.1", {"port": 22, "timeoutMs": -1, "password": "p", "insecureSkipHostKey": true}); });
show(func(): any { return connect("alice@127.0.0.1", {"port": 22, "timeoutMs": "x", "password": "p", "insecureSkipHostKey": true}); });
show(func(): any { return Connector().open({"port": "22", "password": "p", "insecureSkipHostKey": true}); });
let c = ssh.connect("alice@127.0.0.1", {"port": %s, "password": "secret", "insecureSkipHostKey": true});
show(func(): any { return c.exec("true", {"maxOutputBytes": -1}); });
show(func(): any { return c.exec("true", {"timeoutMs": "x"}); });
show(func(): any { return c.sftpOpen("/tmp/x", "rw"); });
c.close();
`, srv.port())
	want := `ValueError ssh.connect options.timeoutMs must be a non-negative int
ValueError ssh.connect options.timeoutMs must be a non-negative int
ValueError ssh.connect options.port must be int
ValueError SSHClient.exec options.maxOutputBytes must be a non-negative int
ValueError SSHClient.exec options.timeoutMs must be a non-negative int
ValueError SSHClient.sftpOpen mode must be "r", "w", or "a"
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParitySockets_ServeHandlerErrorsLogSocketsServe(t *testing.T) {
	// Arrange
	source := `import io;
import sockets;
class AppError extends Error {}
let cap = io.captureStderr();
for (t in [0, 1, 2]) {
    let l = sockets.serve("127.0.0.1", 0, func(sockets.Socket sock): void {
        if (t == 0) { throw AppError("x"); }
        if (t == 1) { throw ValueError(""); }
        any m = {};
        m.nope();
    });
    let c = sockets.dial("127.0.0.1", l.localAddr().split(":")[1] as int);
    c.read(1);
    c.close();
    l.close();
}
let logged = cap.toString();
cap.close();
io.print(logged);
`
	want := `sockets.serve: handler error: AppError: x
sockets.serve: handler error: ValueError
sockets.serve: handler error: RuntimeError: unknown method dict.nope
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
