package main

import "testing"

func TestIsolatedRequestsCopyMethodValues_AcrossCachedAndBuiltPaths(t *testing.T) {
	lib := `module lib;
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
`
	app := `module app;
import io;
import http;
import store;
import lib;
class Counter {
    int n = 0;
    func Counter() {}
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
let c = Counter();
let m = c.tick;
let foreign = lib.Tally();
let fm = foreign.tick;
let s = store.Store();
let g = makeLocal();
let held = [makeLocal()];
func handler(dict<string, any> req): dict<string, any> {
    let h = held[0];
    return {"status": 200, "body": "${m()} ${fm()} ${g()} ${h()}", "headers": {}};
}
export func main(list<string> args): int {
    s.set("f", makeLocal());
    g = s.get("f");
    held = [s.get("f")];
    let server = http.listen("127.0.0.1:0", handler);
    let base = "http://" + http.serverAddr(server);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(server);
    let libServer = http.listen("127.0.0.1:0", lib.handler);
    let libBase = "http://" + http.serverAddr(libServer);
    io.println(http.get(libBase + "/").text());
    io.println(http.get(libBase + "/").text());
    http.close(libServer);
    io.println("${c.n} ${foreign.n} ${g()}");
    return 0;
}
`
	want := "1 1 1 1\n1 1 1 1\n1 1\n1 1\n0 0 1\n"
	for _, lane := range projectLanes(t, map[string]string{"lib.gb": lib, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
