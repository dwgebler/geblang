package main

import "testing"

func TestGeneratorsReadModuleGlobalsLive_AcrossCachedAndBuiltPaths(t *testing.T) {
	lib := `module lib;
let level = 0;
export func setLevel(int n): void {
    level = n;
}
export func getLevel(): int {
    return level;
}
export func watch(int n): generator<int> {
    let i = 0;
    while (i < n) {
        yield level;
        level = level + 1000;
        i = i + 1;
    }
}
export func maker(): callable {
    return func(int n): generator<int> {
        let i = 0;
        while (i < n) {
            yield level;
            i = i + 1;
        }
    };
}
export class Watcher {
    func Watcher() {}
    func each(int n): generator<int> {
        let i = 0;
        while (i < n) {
            yield level;
            i = i + 1;
        }
    }
}
export func consume(any g): list<int> {
    let out = [];
    for (int v in g) {
        out.push(v);
        level = level + 1;
    }
    return out;
}
`
	app := `module app;
import io;
import http;
import async;
import lib;
int x = 1;
func gen(): generator<int> {
    yield x;
    x = x + 100;
    yield x;
}
class Box {
    func Box() {}
    func each(): generator<int> {
        yield x;
        yield x;
    }
}
func handler(dict<string, any> req): dict<string, any> {
    let g = gen();
    x = x + 1;
    let a = g.next();
    x = x + 10;
    let b = g.next();
    let w = lib.watch(2);
    lib.setLevel(lib.getLevel() + 5);
    let c = w.next();
    lib.setLevel(lib.getLevel() + 5);
    let d = w.next();
    return {"status": 200, "body": "${a} ${b} ${x} ${c} ${d} ${lib.getLevel()}", "headers": {}};
}
export func main(list<string> args): int {
    let g = gen();
    x = 5;
    let a = g.next();
    x = 6;
    io.println("${a} ${g.next()} ${x}");
    let lam = func(): generator<int> {
        yield x;
        yield x;
    };
    let lg = lam();
    x = 7;
    let l1 = lg.next();
    x = 8;
    let bx = Box().each();
    let b1 = bx.next();
    x = 9;
    io.println("${l1} ${lg.next()} ${b1} ${bx.next()}");
    let w = lib.watch(2);
    lib.setLevel(2);
    let w1 = w.next();
    lib.setLevel(3);
    io.println("${w1} ${w.next()} ${lib.getLevel()}");
    let mk = lib.maker()(2);
    lib.setLevel(4);
    let m1 = mk.next();
    lib.setLevel(5);
    io.println("${m1} ${mk.next()}");
    lib.setLevel(10);
    io.println(lib.consume(lib.Watcher().each(3)));
    let tg = gen();
    x = 20;
    let fromTask = async.run(() => {
        let t1 = tg.next();
        x = 21;
        return [t1, tg.next()];
    }).await();
    io.println("${fromTask} ${x}");
    x = 1;
    lib.setLevel(1);
    let server = http.listen("127.0.0.1:0", handler);
    let base = "http://" + http.serverAddr(server);
    io.println(http.get(base + "/").text());
    io.println(http.get(base + "/").text());
    http.close(server);
    io.println("${x} ${lib.getLevel()}");
    return 0;
}
`
	want := "5 106 106\n7 9 8 9\n2 1003 1003\n4 5\n[10, 11, 12]\n[20, 121] 121\n2 112 112 6 1011 1011\n2 112 112 6 1011 1011\n1 1\n"
	for _, lane := range projectLanes(t, map[string]string{"lib.gb": lib, "app.gb": app}) {
		if lane.got != want {
			t.Fatalf("%s: got %q, want %q", lane.name, lane.got, want)
		}
	}
}
