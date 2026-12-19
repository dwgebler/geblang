package bytecode_test

import "testing"

func TestParityHTTPRequestUnsetFields_AreNullAndAssignable(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import web.router as router;
func handler(http.Request r): http.Response {
    string before = "${r.routePath}";
    r.routePath = "/assigned";
    return http.response("${before} ${r.routePath} ${r.toDict()["routePath"]} ${r.path}", 200);
}
for (bool shared in [false, true]) {
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": shared});
    io.println(http.get("http://" + http.serverAddr(s) + "/a/b").text());
    http.close(s);
}
let app = router.newRouter();
router.get(app, "/p", func(http.Request r): http.Response {
    string before = "${r.query}";
    r.query = "q=set";
    return http.response("${before} ${r.query} ${r.query("q")}", 200);
});
io.println(router.handle(app, {"method": "GET", "path": "/p", "headers": {}, "body": ""})["body"]);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "null /assigned /assigned /a/b\n" +
		"null /assigned /assigned /a/b\n" +
		"null q=set set\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
