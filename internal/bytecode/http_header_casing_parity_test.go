package bytecode_test

import "testing"

func TestParityHTTPResponseHeaderCasing(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;
import web;
let r = http.response("", 200).withHeader("HX-A", "1").withHeader("HX-A", "2").withHeader("x-abc", "a").withHeader("X-ABC", "b");
io.println(r.headers());
io.println(r.toDict()["headers"]);
io.println(r.header("hx-a") + r.header("X-Abc"));
io.println(r.withStatus(201).headers());
let c = http.response("", 200, {"x-y": "1", "X-Y": "2", "content-type": "text/plain"});
io.println(c.headers());
io.println(c.header("X-y"));
let d = http.response({"status": 200, "body": "", "headers": {"x-z": "1"}}).withHeader("X-Z", "2");
io.println(d.headers());
let w = web.withHeader(web.withHeader({"status": 200, "body": "", "headers": {"keep-me": "k"}}, "x-a", "1"), "X-A", "2");
io.println(w["headers"]);
func handler(dict<string, any> req): any {
    return http.response("ok", 200).withHeader("x-tag", "first").withHeader("X-TAG", "second");
}
let server = http.listen("127.0.0.1:0", handler);
let resp = http.get("http://" + http.serverAddr(server) + "/");
http.close(server);
io.println(resp.header("x-tag"));
io.println(resp.headers()["X-Tag"]);
`)
	want := `{"HX-A": "2", "X-ABC": "b"}
{"HX-A": "2", "X-ABC": "b"}
2b
{"HX-A": "2", "X-ABC": "b"}
{"X-Y": "2", "content-type": "text/plain"}
2
{"X-Z": "2"}
{"X-A": "2", "keep-me": "k"}
second
second
`
	if ev != want || vm != want {
		t.Fatalf("header casing:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
