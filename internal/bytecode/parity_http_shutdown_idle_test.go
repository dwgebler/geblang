package bytecode_test

import "testing"

func TestParityHTTPShutdown_IdleConnectionDoesNotBlockDrain(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import net;
let srv = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": "ok"};
});
let parts = http.serverAddr(srv).split(":");
let idle = net.dial("127.0.0.1", (parts[1] as string) as int);
io.println(http.get("http://" + http.serverAddr(srv) + "/").text());
try {
    http.shutdown(srv, 2000);
    io.println("drained");
} catch (Error e) {
    io.println("failed: ${e}");
}
io.close(idle["stream"]);
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "ok\ndrained\n"
	if vm != want || eval != want {
		t.Fatalf("vm=%q eval=%q want %q", vm, eval, want)
	}
}
