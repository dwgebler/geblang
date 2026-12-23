package bytecode_test

import "testing"

func TestReturnedStreamFunctionsRunOnBothBackends(t *testing.T) {
	donor := `module rsdonor;
import http;
int n = 0;
export func write(http.StreamHandle s): void { n = n + 1; http.streamWrite(s, "m${n}"); http.streamClose(s); }
export func handler(dict<string, any> r): any { n = n + 10; return {"status": 200, "stream": write}; }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"rsdonor.gb": donor}, `import http;
import io;
import rsdonor as d;
int n = 0;
func write(http.StreamHandle s): void { n = n + 1; http.streamWrite(s, "e${n}"); http.streamClose(s); }
func named(dict<string, any> r): any { n = n + 10; return {"status": 200, "stream": write}; }
class C { static func st(dict<string, any> r): any { return {"status": 200, "stream": write}; } }
func capture(dict<string, any> r): any { let p = r["path"]; return {"status": 200, "stream": func(http.StreamHandle s): void { http.streamWrite(s, "c${p}"); http.streamClose(s); }}; }
func run(any h, dict<string, any> o): void {
    let s = http.listen("127.0.0.1:0", h, o);
    let got = [];
    for (i in range(1, 3)) { got.push(http.get("http://" + http.serverAddr(s) + "/p").text()); }
    http.close(s);
    io.println("${got} ${n}");
}
for (o in [{}, {"shareHandler": true}]) {
    for (h in [named, d.handler, C.st, capture]) { run(h, o); }
}
`)
	want := `["e11", "e11", "e11"] 0
["m11", "m11", "m11"] 0
["e1", "e1", "e1"] 0
["c/p", "c/p", "c/p"] 0
["e11", "e22", "e33"] 33
["m11", "m22", "m33"] 33
["e34", "e35", "e36"] 36
["c/p", "c/p", "c/p"] 36
`
	if ev != vm || vm != want {
		t.Fatalf("evaluator=%s\nvm=%s", ev, vm)
	}
}
