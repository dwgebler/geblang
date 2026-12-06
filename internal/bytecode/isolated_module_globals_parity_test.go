package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

var isolatedModuleGlobalsDonors = map[string]string{
	"leaf.gb": `module leaf;
let n = 0;
export func bump(): int {
    n = n + 1;
    return n;
}
export func get(): int {
    return n;
}
`,
	"mid.gb": `module mid;
import leaf;
let n = 0;
export func bump(): string {
    n = n + 1;
    return "${n}:${leaf.bump()}";
}
export func get(): string {
    return "${n}:${leaf.get()}";
}
`,
	"lib.gb": `module lib;
import mid;
export let n = 0;
let items = [];
callable cb = () => 0;
export func bump(): int {
    n = n + 1;
    items.push(n);
    return n;
}
export func bump(int step): int {
    n = n + step;
    return n;
}
export func get(): string {
    return "${n} ${items} ${Box.count} ${Box.seen}";
}
export func chain(): string {
    return mid.bump();
}
export func setCb(callable f): void {
    cb = f;
}
export func makeIncr(): callable {
    return func(): int {
        n = n + 1;
        return n;
    };
}
func twice(any next): any {
    return func(): int {
        next();
        return next();
    };
}
@twice
export func twiceBump(): int {
    n = n + 1;
    return n;
}
export func handler(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "${cb()} ${bump()} ${chain()}", "headers": {}};
}
export class Box {
    static int count = 0;
    static list<int> seen = [];
    func Box() {}
    func mbump(): int {
        n = n + 1;
        return n;
    }
    static func sbump(): int {
        Box.count = Box.count + 1;
        Box.seen.push(Box.count);
        return Box.count;
    }
}
export interface Bumper {
    func ibump(): int {
        n = n + 1;
        return n;
    }
}
`,
	"late.gb": `module late;
import io;
let n = 1;
init {
    io.println("late init");
}
export func bump(): int {
    n = n + 1;
    return n;
}
`,
}

func writeIsolatedModuleGlobalsDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range isolatedModuleGlobalsDonors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityIsolatedRequestsCopyImportedModuleGlobals(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedModuleGlobalsDonors(t), `import io;
import http;
import async;
import lib;
import mid;
class Mine implements lib.Bumper {
    func Mine() {}
}
let box = lib.Box();
let mine = Mine();
let incr = lib.makeIncr();
let bound = box.mbump;
func handler(dict<string, any> req): dict<string, any> {
    let mapped = [1, 2].map((int x) => bound());
    let viaTask = async.run(bound).await();
    let out = "${lib.bump()} ${box.mbump()} ${lib.Box.sbump()} ${lib.Box.count} ${mine.ibump()} ${incr()} ${mapped} ${viaTask} ${lib.bump(10)} ${lib.n} ${lib.chain()} ${lib.twiceBump()} ${lib.get()}";
    return {"status": 200, "body": out, "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
let both = async.all([async.run(() => http.get(base + "/").text()), async.run(() => http.get(base + "/").text())]).await();
io.println(both[0] == both[1]);
http.close(server);
io.println("program: ${lib.get()} ${mid.get()} ${lib.n}");
`)
	want := "4 5 1 1 6 7 [1, 2] 3 17 17 1:1 19 19 [4] 1 [1]\n" +
		"4 5 1 1 6 7 [1, 2] 3 17 17 1:1 19 19 [4] 1 [1]\n" +
		"true\n" +
		"program: 0 [] 0 [] 0:0 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityIsolatedImportedHandlerCopiesEntryGlobals(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedModuleGlobalsDonors(t), `import io;
import http;
import async;
import lib;
int hits = 0;
lib.setCb(func(): int {
    hits = hits + 1;
    return hits;
});
let server = http.listen("127.0.0.1:0", lib.handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
let both = async.all([async.run(() => http.get(base + "/").text()), async.run(() => http.get(base + "/").text())]).await();
io.println(both[0] == both[1]);
io.println(both[0]);
http.close(server);
io.println("program: ${hits} ${lib.get()}");
`)
	want := "1 1 1:1\ntrue\n1 1 1:1\nprogram: 0 0 [] 0 []\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityModuleFirstLoadedInIsolatedRequestStaysInRequest(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedModuleGlobalsDonors(t), `import io;
import http;
import lib;
func handler(dict<string, any> req): dict<string, any> {
    import late;
    return {"status": 200, "body": "${late.bump()} ${late.bump()} ${lib.bump()}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program: ${lib.n}");
func later(): int {
    import late;
    return late.bump();
}
io.println("program late: ${later()} ${later()}");
`)
	want := "late init\n2 3 1\nlate init\n2 3 1\nprogram: 0\nlate init\nprogram late: 2 3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
