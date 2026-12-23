package bytecode_test

import "testing"

func TestParitySockets_ErrorsNameSocketsFunctions(t *testing.T) {
	// Arrange
	source := `import io;
import sockets;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (Error e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
show(func(): any { return sockets.dial("127.0.0.1", 9, {"timeoutMs": -1}); });
show(func(): any { return sockets.dial("127.0.0.1", 9, {"bogus": 1}); });
show(func(): any { return sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {}, {"maxConcurrent": -1}); });
show(func(): any { return sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {}, {"bogus": 1}); });
let listener = sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {});
int port = listener.localAddr().split(":")[1] as int;
listener.close();
try {
    sockets.dial("127.0.0.1", port, {"timeoutMs": 500});
} catch (IOError e) {
    io.println("IOError " + (e.message.contains("refused") ? "refused" : e.message));
}
`
	want := `ValueError sockets.dial options.timeoutMs must be a non-negative int
ValueError sockets.dial: unknown option "bogus"
ValueError sockets.serve opts.maxConcurrent must be a non-negative int
ValueError sockets.serve: unknown option "bogus"
IOError refused
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
