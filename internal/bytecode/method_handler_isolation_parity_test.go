package bytecode_test

import "testing"

func TestMethodHandlersAndStreamStateMatchOnBothBackends(t *testing.T) {
	donor := `module mhdonor;
import http;
int m = 0;
export class B { int k = 0; func handle(dict<string, any> r): any { m = m + 1; this.k = this.k + 1; return {"status": 200, "body": "m${m}/${this.k}"}; } }
func w(http.StreamHandle s): void { m = m + 1; http.streamWrite(s, "m${m}"); http.streamClose(s); }
export func st(dict<string, any> r): any { return http.stream(w); }
export func get(): int { return m; }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"mhdonor.gb": donor}, `import http;
import io;
import reflect;
import mhdonor as d;
int n = 0;
class C {
    int k = 0;
    func h(dict<string, any> r): any { n = n + 1; this.k = this.k + 1; return {"status": 200, "body": "n${n}/${this.k}"}; }
    func o(dict<string, any> r): any { return this.h(r); }
    func o(int i): any { return i; }
    func w(http.StreamHandle s): void { n = n + 1; http.streamWrite(s, "n${n}"); http.streamClose(s); }
    func st(dict<string, any> r): any { return http.stream(this.w); }
}
class E extends d.B {}
func run(any h, dict<string, any> o): void {
    let s = http.listen("127.0.0.1:0", h, o);
    let got = [];
    for (i in range(1, 3)) { got.push(http.get("http://" + http.serverAddr(s) + "/").text()); }
    http.close(s);
    io.println("${got} ${n} ${d.get()}");
}
let c = C();
for (o in [{}, {"shareHandler": true}]) {
    for (h in [c.h, c.o, reflect.method(c, "h"), c.st, E().handle, d.st]) { run(h, o); }
}
`)
	want := `["n1/1", "n1/1", "n1/1"] 0 0
["n1/1", "n1/1", "n1/1"] 0 0
["n1/1", "n1/1", "n1/1"] 0 0
["n1", "n1", "n1"] 0 0
["m1/1", "m1/1", "m1/1"] 0 0
["m1", "m1", "m1"] 0 0
["n1/1", "n2/2", "n3/3"] 3 0
["n4/4", "n5/5", "n6/6"] 6 0
["n7/7", "n8/8", "n9/9"] 9 0
["n10", "n11", "n12"] 12 0
["m1/1", "m2/2", "m3/3"] 12 3
["m4", "m5", "m6"] 12 6
`
	if ev != vm || vm != want {
		t.Fatalf("evaluator=%s\nvm=%s", ev, vm)
	}
}
