package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const isolatedMethodValuesLib = `module lib;
import store;
export class Tally {
    int n = 0;
    func Tally() {}
    func tick(): int {
        this.n = this.n + 1;
        return this.n;
    }
}
func makeLocal(): callable {
    list<int> mine = [];
    return func(): int {
        mine.push(1);
        return mine.length();
    };
}
let tally = Tally();
let bound = tally.tick;
let s = store.Store();
let stored = makeLocal();
init {
    s.set("f", makeLocal());
    stored = s.get("f");
}
export func handler(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "${bound()} ${stored()}", "headers": {}};
}
export func state(): string {
    return "${tally.n} ${stored()}";
}
`

func TestParityIsolatedRequestsCopyMethodValuesAndBridgedClosures(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.gb"), []byte(isolatedMethodValuesLib), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import http;
import async;
import store;
import lib;
int hits = 0;
class Counter {
    int n = 0;
    func Counter() {}
    func tick(): string {
        hits = hits + 1;
        this.n = this.n + 1;
        return "${this.n}/${hits}";
    }
}
class Holder {
    callable cb;
    func Holder(callable cb) { this.cb = cb; }
}
func makeLocal(): callable {
    list<int> mine = [];
    return func(): string {
        hits = hits + 1;
        mine.push(hits);
        return "${mine}";
    };
}
let c = Counter();
let m = c.tick;
let m2 = m;
let s = store.Store();
s.set("f", makeLocal());
let g = s.get("f");
let holder = Holder(s.get("f"));
let inList = [s.get("f"), c.tick];
let inDict = {"f": s.get("f")};
let foreign = lib.Tally();
let fm = foreign.tick;
func handler(dict<string, any> req): dict<string, any> {
    let cb = holder.cb;
    let l0 = inList[0];
    let l1 = inList[1];
    let d = inDict["f"];
    return {"status": 200, "body": "${m()} ${m2()} ${g()} ${cb()} ${l0()} ${l1()} ${d()} ${fm()} ${hits}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
let both = async.all([async.run(() => http.get(base + "/").text()), async.run(() => http.get(base + "/").text())]).await();
io.println(both[0] == both[1]);
http.close(server);
io.println("${hits} ${c.n} ${foreign.n} ${g()}");
let libServer = http.listen("127.0.0.1:0", lib.handler);
let libBase = "http://" + http.serverAddr(libServer);
io.println(http.get(libBase + "/").text());
io.println(http.get(libBase + "/").text());
http.close(libServer);
io.println(lib.state());
`)
	want := "1/1 2/2 [3] [4] [5] 3/6 [7] 1 7\n" +
		"true\n" +
		"0 0 0 [1]\n" +
		"1 1\n" +
		"1 1\n" +
		"0 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
