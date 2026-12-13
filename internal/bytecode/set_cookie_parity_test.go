package bytecode_test

import (
	"strings"
	"testing"
)

func TestParitySetCookieAccumulates(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import http;
import io;
import web;
import web.http as wh;

io.println(wh.Response(200, "").cookie("a", "1").cookie("b", "2").headers());
io.println(wh.Response(200, "").cookie("a", "1").cookie("b", "2").cookie("a", "3").headerValues("set-cookie"));
let d = wh.withCookie(wh.withCookieOptions({"status": 200, "body": ""}, "s", "x", {"path": "/", "httpOnly": true}), "t", "y");
io.println(d["headers"]);
io.println(wh.header(d, "SET-COOKIE"));
io.println(wh.headerValues(wh.deleteCookie(d, "s"), "Set-Cookie"));
io.println(web.withHeader({"status": 200, "body": "", "headers": {"set-cookie": "a=1"}}, "Set-Cookie", "b=2")["headers"]);
io.println(web.withHeader(web.withHeader({"status": 200, "body": ""}, "X-A", "1"), "x-a", "2")["headers"]);
let r = http.response("", 200).withHeader("Set-Cookie", "a=1").withHeader("Set-Cookie", "b=2").withHeader("Set-Cookie", "a=9");
io.println(r.headers());
io.println(r.header("Set-Cookie"));
io.println(r.headerValues("set-cookie"));
io.println(r.headerValues("X-None"));
let req = wh.Request({"method": "GET", "path": "/", "headers": {"Cookie": ["a=1", "b=2"], "X-M": ["p", "q"]}});
io.println(req.cookies());
io.println(req.headerValues("x-m"));
io.println(req.header("X-M"));

let server = http.listen("127.0.0.1:0", func(Request q): Response {
    io.println("req cookie header: " + (q.header("Cookie") ?? ""));
    io.println("req cookie b: " + (q.cookie("b") ?? ""));
    io.println("req x-multi: ${q.headerValues("X-Multi")}");
    return http.response("ok").withHeader("Set-Cookie", "a=1; Path=/").withHeader("Set-Cookie", "b=2");
});
let dictServer = http.listen("127.0.0.1:0", func(dict<string, any> q): dict<string, any> {
    io.println("dict x-multi: ${q["headers"]["X-Multi"]}");
    io.println("dict cookie: ${q["headers"]["Cookie"]}");
    return wh.withCookie(wh.withCookie({"status": 200, "body": "ok"}, "c", "3"), "d", "4");
});
let sent = http.Headers().add("Cookie", "a=1").add("Cookie", "b=2").add("X-Multi", "p").add("X-Multi", "q");
let resp = http.requestWithOptions({"method": "GET", "url": "http://${http.serverAddr(server)}/", "headers": sent});
io.println(resp.headers()["Set-Cookie"]);
io.println(resp.header("Set-Cookie"));
io.println(resp.headerValues("set-cookie"));
io.println(resp.withStatus(201).headerValues("Set-Cookie"));
let resp2 = http.requestWithOptions({"method": "GET", "url": "http://${http.serverAddr(dictServer)}/", "headers": sent});
io.println(resp2.headerValues("Set-Cookie"));
let stream = http.requestStream({"method": "GET", "url": "http://${http.serverAddr(server)}/"});
io.println(stream.headers()["Set-Cookie"]);
io.println(stream.headerValues("set-cookie"));
stream.close();
http.close(server);
http.close(dictServer);
`)
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := strings.ReplaceAll(`{"Set-Cookie": ["a=1; SameSite=Lax", "b=2; SameSite=Lax"]}
["b=2; SameSite=Lax", "a=3; SameSite=Lax"]
{"Set-Cookie": ["s=x; Path=/; SameSite=Lax; HttpOnly", "t=y; SameSite=Lax"]}
s=x; Path=/; SameSite=Lax; HttpOnly
["t=y; SameSite=Lax", "s=; Path=/; Max-Age=0; SameSite=Lax"]
{"Set-Cookie": ["a=1", "b=2"]}
{"x-a": "2"}
{"Set-Cookie": ["b=2", "a=9"]}
b=2
["b=2", "a=9"]
[]
{"a": "1", "b": "2"}
["p", "q"]
p
req cookie header: a=1; b=2
req cookie b: 2
req x-multi: ["p", "q"]
["a=1; Path=/", "b=2"]
a=1; Path=/
["a=1; Path=/", "b=2"]
["a=1; Path=/", "b=2"]
dict x-multi: p,q
dict cookie: a=1; b=2
["c=3; SameSite=Lax", "d=4; SameSite=Lax"]
req cookie header:|
req cookie b:|
req x-multi: []
["a=1; Path=/", "b=2"]
["a=1; Path=/", "b=2"]
`, "|", " ")
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
