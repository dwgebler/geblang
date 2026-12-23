package bytecode_test

import "testing"

func TestParityHTTPRequestPathInfo_NullUntilSetAndInToDict(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let built = http.Request({"method": "GET", "path": "/a/b", "pathInfo": "/b", "headers": {}});
io.println("${built.pathInfo} ${built.toDict()["pathInfo"]}");
let s = http.listen("127.0.0.1:0", func(Request r): Response {
    string before = "${r.pathInfo} ${r.toDict().contains("pathInfo")}";
    r.pathInfo = "/x";
    return http.response("${before} ${r.pathInfo} ${r.toDict()["pathInfo"]}", 200);
});
io.println(http.get("http://" + http.serverAddr(s) + "/p/x").text());
http.close(s);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "/b /b\nnull false /x /x\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
