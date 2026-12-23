package bytecode_test

import "testing"

func TestParityHTTPClient_BlockPrivateNetworksRefusesLoopback(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let srv = http.listen("127.0.0.1:0", func(Request req): any {
    return "ok";
});
string url = "http://" + http.serverAddr(srv) + "/";
io.println(http.newClient().get(url).status());
try {
    http.newClient({"blockPrivateNetworks": true}).get(url);
    io.println("reached");
} catch (Error e) {
    io.println(e.message.contains("non-public address 127.0.0.1"));
}
http.shutdown(srv, 2000);
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "200\ntrue\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q vm %q, want %q", eval, vm, want)
	}
}
