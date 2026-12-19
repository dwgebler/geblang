package bytecode_test

import "testing"

func TestParityBareRequest_RunsBesideAnImportedRequestClass(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import web.http as wh;
let s = http.listen("127.0.0.1:0", func(Request r): Response {
    r.routePath = "/assigned";
    return http.response("${r.routePath} ${r.isSecure()} ${r.bodyBytes().length()}", 200);
});
io.println(http.get("http://" + http.serverAddr(s) + "/a").text());
http.close(s);
io.println(wh.Request({"method": "GET", "path": "/w", "headers": {}}).routePath());
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "/assigned false 0\n/w\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
