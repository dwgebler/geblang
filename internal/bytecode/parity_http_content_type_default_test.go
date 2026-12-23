package bytecode_test

import "testing"

func TestParityHTTPResponse_MissingContentTypeIsNeverSniffed(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let srv = http.listen("127.0.0.1:0", func(Request req): any {
    if (req.path == "/dict") {
        return {"status": 400, "body": "<script>alert(1)</script>"};
    }
    return "<script>alert(1)</script>";
});
for (path in ["/", "/dict"]) {
    let r = http.get("http://" + http.serverAddr(srv) + path);
    io.println("${r.header("Content-Type")} ${r.header("X-Content-Type-Options")}");
}
http.shutdown(srv, 2000);
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "text/plain; charset=utf-8 nosniff\ntext/plain; charset=utf-8 nosniff\n"
	if vm != want || eval != want {
		t.Fatalf("vm=%q eval=%q want %q", vm, eval, want)
	}
}
