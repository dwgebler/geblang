package bytecode_test

import "testing"

func TestParitySockets_ServeRejectsShareHandler(t *testing.T) {
	// Arrange
	source := `import io;
import sockets;
func show(string label, dict<string, any> opts): void {
    try {
        let l = sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {}, opts);
        l.close();
        io.println("${label}: accepted");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
show("true", {"shareHandler": true});
show("false", {"shareHandler": false});
show("none", {});
`
	want := `true: ValueError sockets.serve: unknown option "shareHandler"
false: ValueError sockets.serve: unknown option "shareHandler"
none: accepted
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
