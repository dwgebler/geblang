package bytecode_test

import "testing"

func TestResponseBuiltBeforeTheRequest_ItsCallbackRunsPerRequest(t *testing.T) {
	donor := `module prdonor;
import http;
int c = 0;
export func one(http.StreamHandle s): void { c = c + 1; http.streamWrite(s, "c${c}"); http.streamClose(s); }
export func many(int i): void {}
export func many(http.StreamHandle s): void { one(s); }
export func count(): int { return c; }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"prdonor.gb": donor}, `import http;
import io;
import websocket;
import prdonor as d;
int n = 0;
func own(http.StreamHandle s): void { n = n + 1; http.streamWrite(s, "n${n}"); http.streamClose(s); }
class M { int k = 0; func w(http.StreamHandle s): void { this.k = this.k + 1; n = n + 1; http.streamWrite(s, "k${this.k}/${n}"); http.streamClose(s); } }
func counter(): any {
    int up = 0;
    return func(http.StreamHandle s): void { up = up + 1; n = n + 1; http.streamWrite(s, "u${up}/${n}"); http.streamClose(s); };
}
let m = M();
let responses = {
    "own": http.stream(own) as any,
    "module": http.stream(d.one),
    "overloaded": http.stream(d.many),
    "method": http.stream(m.w),
    "closure": http.stream(counter()),
    "object": http.Response(http.stream(own)),
    "literal": {"stream": d.many}
};
for (o in [{}, {"shareHandler": true}]) {
    for (name, response in responses) {
        let s = http.listen("127.0.0.1:0", func(http.Request r): any { return response; }, o);
        let url = "http://" + http.serverAddr(s) + "/";
        io.println("${name} ${http.get(url).text()} ${http.get(url).text()}");
        http.close(s);
    }
    let upgrade = websocket.upgrade(func(any c): void { n = n + 1; websocket.sendText(c, "w${n}"); });
    let s = http.listen("127.0.0.1:0", func(http.Request r): any { return upgrade; }, o);
    for (i in 0..<2) {
        let c = websocket.connect("ws://" + http.serverAddr(s) + "/");
        io.println(websocket.readText(c));
        websocket.close(c);
    }
    http.close(s);
    io.println("${n} ${m.k} ${d.count()}");
}
`)
	want := `own n1 n1
module c1 c1
overloaded c1 c1
method k1/1 k1/1
closure u1/1 u1/1
object n1 n1
literal c1 c1
w1
w1
0 0 0
own n1 n2
module c1 c2
overloaded c3 c4
method k1/3 k2/4
closure u1/5 u2/6
object n7 n8
literal c5 c6
w9
w10
10 2 6
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
