package bytecode_test

import "testing"

func TestParityHTTPModuleCalls_BlockPrivateNetworksRefusesLoopback(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let srv = http.listen("127.0.0.1:0", func(Request req): any {
    return "ok";
});
string url = "http://" + http.serverAddr(srv) + "/";
io.println(http.requestWithOptions({"url": url, "blockPrivateNetworks": false}).status());
let open = http.requestStream({"url": url});
io.println(open.status());
open.close();
try {
    http.requestWithOptions({"url": url, "blockPrivateNetworks": true});
    io.println("reached");
} catch (Error e) {
    io.println(e.message.contains("non-public address 127.0.0.1"));
}
try {
    http.requestStream({"url": url, "blockPrivateNetworks": true});
    io.println("reached");
} catch (Error e) {
    io.println(e.message.contains("non-public address 127.0.0.1"));
}
try {
    http.requestWithOptions({"url": url, "blockPrivateNetworks": "yes"});
} catch (Error e) {
    io.println(e.message.contains("blockPrivateNetworks must be a bool"));
}
http.shutdown(srv, 2000);
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "200\n200\ntrue\ntrue\ntrue\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q vm %q, want %q", eval, vm, want)
	}
}
