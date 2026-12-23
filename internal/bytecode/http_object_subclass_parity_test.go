package bytecode_test

import "testing"

func TestHTTPObjectSubclasses_AreAcceptedLikeTheirParents(t *testing.T) {
	donor := `module hsdonor;
import http;
export class Req extends http.Request { func Req(string path) { parent({"method": "GET", "path": path}); } }
export class Res extends http.Response { func Res(any body) { parent(body, 201); } }
export class Whole extends http.Response { func Whole(any response) { parent(response); } }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"hsdonor.gb": donor}, `import http;
import io;
import web;
import web.http as wh;
import web.router as router;
import hsdonor as d;
class Deep extends d.Req { func Deep(string path) { parent(path); } }
class DeepRes extends d.Res { func DeepRes(any body) { parent(body); } }
class Request { string path = "/a"; }
class Plain { int status = 1; }
let app = web.new();
web.get(app, "/a", func(http.Request r): any { return DeepRes("sub " + r.path); });
web.get(app, "/s", func(dict<string, any> r): any {
    return d.Whole({"stream": func(http.StreamHandle s): void { http.streamWrite(s, "streamed"); http.streamClose(s); }});
});
web.get(app, "/o", func(dict<string, any> r): any { return Plain(); });
web.use(app, func(http.Request q, http.Response r): any { return r.withHeader("X-Mw", "1"); });
let routes = router.fromApp(app);
for (q in [d.Req("/a") as any, Deep("/a")]) {
    let a = web.handle(app, q);
    let b = router.handle(routes, q);
    io.println("${a instanceof http.Response} ${a.status()} ${a.text()} ${b instanceof http.Response} ${b.text()}");
}
for (q in [Request() as any, wh.Request({"path": "/a"})]) {
    try { web.handle(app, q); io.println("accepted"); } catch (Error e) { io.println(e.message); }
}
let direct = func(http.Request r): any { return r.path == "/a" ? DeepRes("direct") : d.Whole({"status": 202, "body": "whole"}); };
for (h in [func(http.Request r): any { return web.handle(app, r); } as any, direct]) {
    let s = http.listen("127.0.0.1:0", h);
    for (p in ["/a", "/s", "/o"]) {
        let r = http.get("http://" + http.serverAddr(s) + p);
        io.println("${r.status()} ${r.header("X-Mw")} ${p == "/a" || p == "/s" ? r.text() : ""}");
    }
    http.close(s);
}
`)
	want := `true 201 sub /a true sub /a
true 201 sub /a true sub /a
web.handle request must be dict
web.handle request must be dict
201 1 sub /a
200 1 streamed
200 1 
201 null direct
202 null whole
202 null 
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
