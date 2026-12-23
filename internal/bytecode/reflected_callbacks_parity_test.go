package bytecode_test

import "testing"

func TestBuiltinsAcceptReflectedCallbacksOnBothBackends(t *testing.T) {
	donor := `module rcdonor;
import http;
export class Base {
    func typed(http.Request r): any { return {"status": 200, "body": "typed " + r.path}; }
    static func fixed(http.Request r): any { return {"status": 200, "body": "fixed " + r.path}; }
    func five(): int { return 5; }
    func write(http.StreamHandle s): void { http.streamWrite(s, "streamed"); http.streamClose(s); }
}
export class Sub extends Base {}
`
	ev, vm := parityModuleOutputs(t, map[string]string{"rcdonor.gb": donor}, `import async;
import http;
import io;
import rcdonor as d;
import reflect;
import web;
class Local { func typed(http.Request r): any { return {"status": 200, "body": "local " + r.path}; } }
func serve(any f): string {
    let s = http.listen("127.0.0.1:0", f);
    let body = http.get("http://" + http.serverAddr(s) + "/p").text();
    http.close(s);
    return body;
}
func route(any f): any {
    let a = web.new();
    web.get(a, "/p", f);
    return web.handle(a, {"method": "GET", "path": "/p"})["body"];
}
let fs = [Local().typed, reflect.method(Local(), "typed"), d.Sub().typed, reflect.method(d.Sub(), "typed"), reflect.staticMethod(d.Base, "fixed")];
for (f in fs) { io.println(serve(f) + ", " + (route(f) as string)); }
io.println(serve(func(dict<string, any> r): any { return http.stream(reflect.method(d.Sub(), "write")); }));
io.println(await async.run(reflect.method(d.Sub(), "five")));
try { http.listen("127.0.0.1:0", reflect.class(Local)); } catch (Error e) { io.println(e.message); }
`)
	want := "local /p, local /p\nlocal /p, local /p\ntyped /p, typed /p\ntyped /p, typed /p\nfixed /p, fixed /p\nstreamed\n5\nhttp.listen handler must be a function\n"
	if ev != vm || vm != want {
		t.Fatalf("evaluator=%s\nvm=%s", ev, vm)
	}
}
