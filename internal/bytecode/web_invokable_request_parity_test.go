package bytecode_test

import "testing"

func TestWebInvokables_ReceiveTheRequestFormTheyDeclare(t *testing.T) {
	// Arrange
	donor := `module invlib;
import http;
import async;
export class Base { int n = 0; func __invoke(http.Request req): http.Response { this.n = this.n + 1; return http.response("base ${req.path} ${this.n}"); } }
export class Two {
  func __invoke(http.Request req): http.Response { return http.response("one " + req.path); }
  func __invoke(http.Request req, http.Response res): http.Response { return http.response(res.text() + " after " + req.path); }
}
export class Before { func __invoke(?http.Request req): any { if (req.path == "/stop") { return http.response("stopped"); } return null; } }
export class After { func __invoke(http.Request req, http.Response res): http.Response { return http.response(res.text() + "|after " + req.path); } }
export class AfterDict { func __invoke(dict<string, any> req, dict<string, any> res): any { res["body"] = (res["body"] as string) + "|dict " + (req["path"] as string); return res; } }
export class Slow { async func __invoke(http.Request req): http.Response { await async.sleep(1); return http.response("async " + req.path); } }
export class Any { func __invoke(any req): http.Response { return http.response("${typeof(req)}"); } }
`
	source := `import http;
import io;
import web;
from invlib import Base, Two, Before, After, AfterDict, Slow, Any;
class Sub extends Base { }
let app = web.new();
web.use(app, After()); web.use(app, AfterDict());
web.before(app, Before());
let sub = Sub();
web.get(app, "/sub", sub); web.get(app, "/two", Two()); web.get(app, "/slow", Slow()); web.get(app, "/any", Any());
web.get(app, "/lam", func(http.Request r): http.Response { return http.response("lam"); });
func h(http.Request r): http.Response { 
  if (r.path == "/own") { let own = web.new(); web.get(own, "/own", Sub()); return web.handle(own, r); }
  return web.handle(app, r); }
for (share in [false, true]) {
let s = http.listen("127.0.0.1:0", h, {"shareHandler": share});
let u = "http://" + http.serverAddr(s);
for (p in ["/sub", "/sub", "/two", "/slow", "/any", "/lam", "/stop", "/own"]) { io.println(http.get(u + p).text()); }
http.close(s);
}
io.println(sub.n);
let direct = web.handle(app, {"method": "GET", "path": "/sub", "headers": {}, "query": "", "body": ""});
io.println(direct["body"]);
`
	want := `base /sub 1|dict /sub|after /sub
base /sub 1|dict /sub|after /sub
one /two|dict /two|after /two
async /slow|dict /slow|after /slow
dict|dict /any|after /any
lam|dict /lam|after /lam
stopped|dict /stop|after /stop
base /own 1
base /sub 1|dict /sub|after /sub
base /sub 2|dict /sub|after /sub
one /two|dict /two|after /two
async /slow|dict /slow|after /slow
dict|dict /any|after /any
lam|dict /lam|after /lam
stopped|dict /stop|after /stop
base /own 1
2
base /sub 3|dict /sub|after /sub
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"invlib.gb": donor}, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
