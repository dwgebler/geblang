package bytecode_test

import "testing"

func TestWebHandleRequestObjectsMatchOnBothBackends(t *testing.T) {
	donor := `module whdonor;
import http;
import web;
import web.router as router;
int m = 0;
let app = web.new();
let routes = router.fromApp(app);
class Pump { int k = 0; func run(http.StreamHandle s): void { m = m + 1; this.k = this.k + 1; http.streamWrite(s, "m${m}/${this.k}"); http.streamClose(s); } }
let pump = Pump();
export func setUp(): void {
    web.get(app, "/method", func(http.Request r): any { return http.stream(pump.run); });
    web.get(app, "/literal", func(http.Request r): any { return {"stream": func(http.StreamHandle s): void { pump.run(s); }}; });
    web.get(app, "/plain/:id", func(http.Request r): http.Response { m = m + 1; return http.response("${m} " + r.routeParam("id")); });
    web.use(app, func(http.Request q, http.Response r): http.Response { return r.withHeader("X-Mw", "1"); });
}
export class Base { func handle(http.Request r): http.Response { return router.handle(routes, r); } }
export func direct(http.Request r): http.Response { return web.handle(app, r).withHeader("X-Out", "1"); }
export func open(any r): any { return web.handle(app, r); }
export func total(): int { return m; }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"whdonor.gb": donor}, `import http;
import io;
import whdonor as d;
class Sub extends d.Base {}
d.setUp();
for (o in [{}, {"shareHandler": true}]) {
    for (h in [d.direct as any, Sub().handle]) {
        let s = http.listen("127.0.0.1:0", h, o);
        list<string> got = [];
        for (p in ["/method", "/literal", "/plain/7", "/none"]) {
            let r = http.get("http://" + http.serverAddr(s) + p);
            got.push("${r.status()} ${r.text()} ${r.header("X-Mw")} ${r.header("X-Out")}");
        }
        http.close(s);
        io.println("${got} ${d.total()}");
    }
}
io.println(d.open(http.Request({"method": "GET", "path": "/plain/1"})) instanceof http.Response);
io.println(d.open({"method": "GET", "path": "/plain/1"}) instanceof dict);
try { d.open("nope"); } catch (Error e) { io.println(e.message); }
`)
	want := `["200 m1/1 1 1", "200 m1/1 1 1", "200 1 7 1 1", "404 not found 1 1"] 0
["200 m1/1 1 null", "200 m1/1 1 null", "200 1 7 1 null", "404 not found 1 null"] 0
["200 m1/1 1 1", "200 m2/2 1 1", "200 3 7 1 1", "404 not found 1 1"] 3
["200 m4/3 1 null", "200 m5/4 1 null", "200 6 7 1 null", "404 not found 1 null"] 6
true
true
web.handle request must be dict
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
