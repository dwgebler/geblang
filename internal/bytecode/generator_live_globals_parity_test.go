package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityGeneratorReadsModuleGlobalsLiveEachAdvance(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import async;
int x = 1;
func gen(): generator<int> {
    yield x;
    yield x;
    x = 100;
    yield x;
    yield x;
}
class Box {
    func Box() {}
    func each(): generator<int> {
        yield x;
        x = x + 1;
        yield x;
    }
}
func drive(): list<int> {
    let g = gen();
    x = 2;
    let a = g.next();
    x = 3;
    return [a, g.next()];
}
let g = gen();
x = 5;
io.println(g.next());
x = 6;
io.println(g.next());
io.println(g.next());
io.println(x);
x = 7;
io.println(g.next());
let lam = func(): generator<int> {
    yield x;
    yield x;
};
let lg = lam();
x = 8;
io.println(lg.next());
x = 9;
io.println(lg.next());
let b = Box().each();
x = 10;
io.println(b.next());
io.println(x);
io.println(b.next());
io.println(drive());
let tg = gen();
x = 20;
let fromTask = async.run(() => {
    let a = tg.next();
    x = 21;
    return [a, tg.next()];
}).await();
io.println("${fromTask} ${x}");
let seen = [];
x = 30;
for (int v in gen()) {
    seen.push(v);
    x = x + 1;
}
io.println("${seen} ${x}");
`)
	want := "5\n6\n100\n100\n7\n8\n9\n10\n10\n11\n[2, 3]\n[20, 21] 21\n[30, 31, 100, 101] 102\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func writeLiveGlobalsDonor(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := `module livegens;
let level = 1;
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
	if err := os.WriteFile(filepath.Join(dir, "livegens.gb"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParityImportedGeneratorReadsModuleGlobalsLive(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeLiveGlobalsDonor(t), `import io;
import async;
import livegens;
let w = livegens.watch(3);
livegens.setLevel(2);
io.println(w.next());
livegens.setLevel(3);
io.println(w.next());
io.println(livegens.getLevel());
let mk = livegens.maker()(2);
livegens.setLevel(4);
io.println(mk.next());
livegens.setLevel(5);
io.println(mk.next());
let dw = livegens.Watcher().each(2);
livegens.setLevel(6);
io.println(dw.next());
livegens.setLevel(7);
io.println(dw.next());
livegens.setLevel(10);
io.println(livegens.consume(livegens.Watcher().each(3)));
io.println(livegens.consume(livegens.watch(2)));
let tw = livegens.watch(2);
let fromTask = async.run(() => {
    livegens.setLevel(50);
    let a = tw.next();
    livegens.setLevel(60);
    return [a, tw.next(), livegens.getLevel()];
}).await();
io.println("${fromTask} ${livegens.getLevel()}");
`)
	want := "2\n1003\n1003\n4\n5\n6\n7\n[10, 11, 12]\n[13, 1014]\n[50, 1060, 1060] 1060\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityIsolatedRequestGeneratorsReadRequestGlobalsLive(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeLiveGlobalsDonor(t), `import io;
import http;
import async;
import livegens;
int x = 1;
func gen(): generator<int> {
    yield x;
    x = x + 100;
    yield x;
}
func handler(dict<string, any> req): dict<string, any> {
    let g = gen();
    x = x + 1;
    let a = g.next();
    x = x + 10;
    let b = g.next();
    let w = livegens.watch(2);
    livegens.setLevel(livegens.getLevel() + 5);
    let c = w.next();
    livegens.setLevel(livegens.getLevel() + 5);
    let d = w.next();
    let fromTask = async.run(() => {
        let tg = gen();
        let p = tg.next();
        x = x + 1000;
        return [p, tg.next()];
    }).await();
    return {"status": 200, "body": "${a} ${b} ${x} ${c} ${d} ${livegens.getLevel()} ${fromTask}", "headers": {}};
}
func fire(string base, string first): int {
    let tasks = [];
    for (int i in range(8)) {
        tasks.push(async.run(() => http.get(base + "/").text()));
    }
    let all = async.all(tasks).await();
    return all.filter((string s) => s == first).length();
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
let first = http.get(base + "/").text();
io.println(first);
io.println(fire(base, first));
http.close(server);
io.println("${x} ${livegens.getLevel()}");
`)
	want := "2 112 1212 6 1011 1011 [112, 1212]\n9\n1 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
