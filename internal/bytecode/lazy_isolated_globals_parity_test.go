package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

var lazyIsolatedGlobalsDonors = map[string]string{
	"data.gb": `module data;
export let table = [10, 20, 30];
let hidden = [1, 2, 3, 4];
let seen = [];
export func poke(): int {
    table.push(40);
    hidden.push(5);
    return table.length() + hidden.length();
}
export func size(): int {
    return table.length() + hidden.length();
}
export func handler(dict<string, any> req): dict<string, any> {
    seen.push(req["path"]);
    return {"status": 200, "body": "${seen.length()} ${poke()}", "headers": {}};
}
export func seenCount(): int {
    return seen.length();
}
`,
	"arr.gb": `module arr;
import ndarray as nd;
export let grid = nd.array([[1.0, 2.0], [3.0, 4.0]]);
export func show(): string {
    return "${grid.toList()}";
}
export func poke(): void {
    grid.set([0, 1], 20.0);
}
`,
}

func writeLazyIsolatedGlobalsDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range lazyIsolatedGlobalsDonors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const lazyIsolatedGlobalsProgram = `import io;
import http;
import async;
import data;
from data import table;

let big = [];
for (i in 0..<20000) {
    big.push(i);
}
let shared = [1, 2];
let alias = shared;
let nested = {"inner": shared};
const LIMIT = 5;
const NAMES = ["a", "b"];
int hits = 0;
class Counter {
    int n = 0;
    func Counter() {}
    func bump(): int {
        this.n = this.n + 1;
        return this.n;
    }
}
let counter = Counter();
let sameCounter = counter;
let boundBump = counter.bump;
func makeAcc(): callable {
    let acc = [0];
    return func(int d): int {
        acc[0] = acc[0] + d;
        return acc[0];
    };
}
let acc = makeAcc();
func handler(dict<string, any> req): dict<string, any> {
    let path = req["path"] as string;
    let body = "?";
    if (path == "/untouched") {
        body = "ok";
    } else if (path == "/read") {
        body = "${shared} ${LIMIT} ${NAMES} ${hits}";
    } else if (path == "/write") {
        hits = hits + 1;
        shared.push(hits);
        body = "${hits} ${shared} ${alias} ${nested}";
    } else if (path == "/alias") {
        alias.push(9);
        (nested["inner"] as list<any>).push(8);
        body = "${shared}";
    } else if (path == "/closure") {
        body = "${acc(2)} ${acc(3)} ${counter.bump()} ${sameCounter.bump()} ${boundBump()} ${counter.n}";
    } else if (path == "/module") {
        body = "${data.poke()} ${data.size()} ${data.table.length()} ${table.length()}";
    } else if (path == "/big") {
        big.push(1);
        body = "${big.length()} ${big[19999]}";
    } else if (path == "/task") {
        let viaTask = async.run(() => {
            shared.push(7);
            return alias.length();
        }).await();
        body = "${viaTask} ${shared}";
    }
    return {"status": 200, "body": body, "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
for (p in ["/untouched", "/read", "/write", "/write", "/alias", "/alias", "/closure", "/closure", "/module", "/module", "/big", "/big", "/task", "/task", "/read"]) {
    io.println("${p}: ${http.get(base + p).text()}");
}
let both = async.all([async.run(() => http.get(base + "/write").text()), async.run(() => http.get(base + "/write").text())]).await();
io.println(both[0] == both[1]);
http.close(server);
io.println("program: ${hits} ${shared} ${alias} ${nested} ${counter.n} ${acc(1)} ${data.size()} ${table.length()} ${big.length()}");
`

const lazyIsolatedGlobalsWant = "/untouched: ok\n" +
	"/read: [1, 2] 5 [\"a\", \"b\"] 0\n" +
	"/write: 1 [1, 2, 1] [1, 2, 1] {\"inner\": [1, 2, 1]}\n" +
	"/write: 1 [1, 2, 1] [1, 2, 1] {\"inner\": [1, 2, 1]}\n" +
	"/alias: [1, 2, 9, 8]\n" +
	"/alias: [1, 2, 9, 8]\n" +
	"/closure: 2 5 1 2 3 3\n" +
	"/closure: 2 5 1 2 3 3\n" +
	"/module: 9 9 4 4\n" +
	"/module: 9 9 4 4\n" +
	"/big: 20001 19999\n" +
	"/big: 20001 19999\n" +
	"/task: 3 [1, 2, 7]\n" +
	"/task: 3 [1, 2, 7]\n" +
	"/read: [1, 2] 5 [\"a\", \"b\"] 0\n" +
	"true\n" +
	"program: 0 [1, 2] [1, 2] {\"inner\": [1, 2]} 0 1 7 3 20000\n"

func TestParityIsolatedHandler_GlobalsCopiedOnFirstUse_KeepIsolationAndAliases(t *testing.T) {
	dir := writeLazyIsolatedGlobalsDonors(t)

	ev, vm := parityOutputsModulesDir(t, dir, lazyIsolatedGlobalsProgram)

	if ev != lazyIsolatedGlobalsWant || vm != lazyIsolatedGlobalsWant {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, lazyIsolatedGlobalsWant)
	}
}

func TestParityIsolatedHandler_DeclaredInImportedModule_CopiesItsGlobalsOnFirstUse(t *testing.T) {
	dir := writeLazyIsolatedGlobalsDonors(t)

	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import http;
import data;
let big = [];
for (i in 0..<20000) {
    big.push(i);
}
let server = http.listen("127.0.0.1:0", data.handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/a").text());
io.println(http.get(base + "/b").text());
http.close(server);
io.println("program: ${data.seenCount()} ${data.size()} ${big.length()}");
`)

	want := "1 9\n1 9\nprogram: 0 7 20000\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityIsolatedHandler_GlobalUnusedBeforeProgramWrite_IsCopiedAtFirstUse(t *testing.T) {
	source := `import io;
import http;
import async;
import async.channel as ch;
let entered = ch.Channel<int>(0);
let resume = ch.Channel<int>(0);
let early = [1];
let late = [1];
let lateAlias = late;
func handler(dict<string, any> req): dict<string, any> {
    int before = early.length();
    entered.send(1);
    resume.recv();
    late.push(9);
    return {"status": 200, "body": "${before} ${early} ${late} ${lateAlias}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
let task = async.run(() => http.get(base + "/").text());
entered.recv();
early.push(2);
late.push(2);
resume.send(1);
io.println(task.await());
http.close(server);
io.println("program: ${early} ${late}");
`

	ev, vm := parityOutputsStdlib(t, source)

	want := "1 [1] [1, 2, 9] [1, 2, 9]\nprogram: [1, 2] [1, 2]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityIsolatedHandler_NDArrayViewUsedAfterFirstWrite_JoinsRequestBuffer(t *testing.T) {
	dir := writeLazyIsolatedGlobalsDonors(t)

	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import http;
import arr;
let lower = arr.grid.slice([[1, 2]]);
func handler(dict<string, any> req): dict<string, any> {
    lower.set([0, 0], 30.0);
    arr.poke();
    return {"status": 200, "body": "${arr.show()} ${lower.toList()}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program: ${arr.show()} ${lower.toList()}");
`)

	want := "[[1, 20], [30, 4]] [[30, 4]]\n[[1, 20], [30, 4]] [[30, 4]]\nprogram: [[1, 2], [3, 4]] [[3, 4]]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityNetServe_IsolatedConnection_CopiesGlobalsOnFirstUse(t *testing.T) {
	source := `import io;
import net;
let big = [];
for (i in 0..<20000) {
    big.push(i);
}
let shared = [1, 2];
let alias = shared;
int hits = 0;
func handler(dict<string, any> sock): void {
    hits = hits + 1;
    alias.push(hits);
    io.write(sock["stream"], "${hits} ${shared}");
    io.close(sock["stream"]);
}
let server = net.serve("127.0.0.1", 0, handler);
let parts = (server["localAddr"] as string).split(":");
let port = parts[parts.length() - 1] as int;
io.println(io.readAll(net.dial("127.0.0.1", port)["stream"]));
io.println(io.readAll(net.dial("127.0.0.1", port)["stream"]));
net.closeListener(server["handle"]);
io.println("program: ${hits} ${shared} ${big.length()}");
`

	ev, vm := parityOutputsStdlib(t, source)

	want := "1 [1, 2, 1]\n1 [1, 2, 1]\nprogram: 0 [1, 2] 20000\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityIsolatedHandler_TypedGlobalAssignedWrongType_RaisesTypeError(t *testing.T) {
	source := `import io;
import http;
int hits = 0;
func handler(dict<string, any> req): dict<string, any> {
    any v = "text";
    string out = "ok";
    try {
        hits = v;
        out = "assigned ${hits}";
    } catch (Error e) {
        out = "rejected";
    }
    return {"status": 200, "body": out, "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
io.println(http.get("http://" + http.serverAddr(server) + "/").text());
http.close(server);
io.println(hits);
`

	ev, vm := parityOutputsStdlib(t, source)

	want := "rejected\n0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
