package bytecode_test

import (
	"strings"
	"testing"
)

func TestTransactions_BelongToTheirServerEntry(t *testing.T) {
	// Arrange
	donor := `module txlib;
import async;
import db;
import http;
export let c = db.Connection("sqlite", ":memory:");
init {
    c.configure({"maxOpenConns": 1});
    c.exec("create table t (id integer)");
}
export func locked(): string {
    try { return "no error ${c.queryOne("select 1 as n")}"; } catch (Error e) { return e.message.contains("would wait forever") ? "guarded" : e.message; }
}
export func selfLock(): string {
    let tx = c.begin();
    try { return locked(); } finally { tx.rollback(); }
}
export func work(): string {
    let tx = c.begin();
    tx.exec("insert into t values (1)");
    async.await(async.sleep(3));
    tx.commit();
    return "ok";
}
export func gen(): generator<string> { yield work(); }
export func genLock(): generator<string> { yield selfLock(); }
export func handler(http.Request r): any {
    if (r.path == "/work") { return http.response(work()); }
    if (r.path == "/lock") { return http.response(selfLock()); }
    if (r.path == "/slock") {
        let tx = c.begin();
        return http.stream(func(any s): void { http.streamWrite(s, locked()); tx.rollback(); });
    }
    if (r.path == "/swork") { return http.stream(func(any s): void { http.streamWrite(s, work()); }); }
    if (r.path == "/tgen") {
        return http.response(async.await(async.run(func(): string { let out = ""; for (x in gen()) { out = out + x; } return out; })));
    }
    if (r.path == "/tlock") {
        return http.response(async.await(async.run(func(): string { let out = ""; for (x in genLock()) { out = out + x; } return out; })));
    }
    if (r.path == "/fn") { let f = c.begin; let tx = f(); let out = locked(); tx.rollback(); return http.response(out); }
    return http.response("?");
}
`
	source := `import async;
import http;
import io;
import txlib;

func local(http.Request r): any { return txlib.handler(r); }
let kinds = {"module": txlib.handler, "local": local};
for (kind in ["module", "local"]) {
    for (share in [false, true]) {
        let s = http.listen("127.0.0.1:0", kinds[kind], {"shareHandler": share});
        let u = "http://" + http.serverAddr(s);
        for (p in ["/work", "/swork", "/tgen"]) {
            list<any> tasks = [];
            for (i in range(1, 12)) { tasks.push(async.run(func(): string { return http.get(u + p).text(); })); }
            let got = {};
            for (t in tasks) { let r = async.await(t) as string; got[r] = (got[r] ?? 0) + 1; }
            io.println("${kind} ${share} ${p} ${got}");
        }
        for (p in ["/lock", "/slock", "/tlock", "/fn"]) { io.println("${kind} ${share} ${p} ${http.get(u + p).text()}"); }
        let tx = txlib.c.begin();
        let pending = async.run(func(): string { return http.get(u + "/work").text(); });
        async.await(async.sleep(20));
        tx.commit();
        io.println("waits for the program: ${async.await(pending)}");
        http.close(s);
    }
}
list<any> gens = [];
for (i in range(1, 6)) { gens.push(async.run(func(): string { for (x in txlib.gen()) { return x; } return "none"; })); }
io.println("${gens.map(func(any t): string { return async.await(t) as string; })}");
io.println(txlib.selfLock());
for (x in txlib.genLock()) { io.println("generator ${x}"); }
`
	var want strings.Builder
	for _, server := range []string{"module false", "module true", "local false", "local true"} {
		for _, path := range []string{"/work", "/swork", "/tgen"} {
			want.WriteString(server + " " + path + " {\"ok\": 12}\n")
		}
		for _, path := range []string{"/lock", "/slock", "/tlock", "/fn"} {
			want.WriteString(server + " " + path + " guarded\n")
		}
		want.WriteString("waits for the program: ok\n")
	}
	want.WriteString("[\"ok\", \"ok\", \"ok\", \"ok\", \"ok\", \"ok\"]\nguarded\ngenerator guarded\n")

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"txlib.gb": donor}, source)

	// Assert
	if ev != want.String() || vm != want.String() {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want.String())
	}
}

func TestTransactions_BelongToTheirSocketOrSignalCallback(t *testing.T) {
	// Arrange
	source := `import async;
import db;
import http;
import io;
import net;
import process;
import sys;
import store;
import websocket;

let c = db.Connection("sqlite", ":memory:");
c.configure({"maxOpenConns": 1});
c.exec("create table t (id integer)");
func work(string label): string {
    try {
        let tx = c.begin();
        tx.exec("insert into t values (1)");
        async.await(async.sleep(2));
        tx.commit();
        return label;
    } catch (Error e) { return e.message; }
}
func many(callable f): any {
    list<any> tasks = [];
    for (i in range(1, 8)) { tasks.push(async.run(f)); }
    let got = {};
    for (t in tasks) { let r = "${async.await(t)}"; got[r] = (got[r] ?? 0) + 1; }
    return got;
}
for (share in [false, true]) {
    let n = net.serve("127.0.0.1", 0, func(any s): void { io.write(s["stream"], work("net")); io.close(s["stream"]); }, {"shareHandler": share});
    let port = (n["localAddr"] as string).split(":")[1] as int;
    io.println("net ${share} ${many(func(): any { let s = net.dial("127.0.0.1", port); let out = "${io.readAll(s["stream"])}"; io.close(s["stream"]); return out; })}");
    net.closeListener(n["handle"]);
    let h = http.listen("127.0.0.1:0", func(http.Request r): any {
        return websocket.upgrade(func(any conn): void { websocket.sendText(conn, work("ws")); websocket.close(conn); });
    }, {"shareHandler": share});
    let addr = http.serverAddr(h);
    io.println("ws ${share} ${many(func(): any { let w = websocket.connect("ws://" + addr + "/"); let out = websocket.readText(w); websocket.close(w); return out; })}");
    http.close(h);
}
let out = store.Store();
sys.onSignal("SIGUSR1", func(string s): void { out.set("r", work("signal")); });
let tx = c.begin();
process.run("kill", ["-USR1", "${sys.pid()}"]);
async.await(async.sleep(80));
tx.commit();
while (out.get("r") == null) { async.await(async.sleep(2)); }
io.println(out.get("r"));
`
	want := "net false {\"net\": 8}\nws false {\"ws\": 8}\nnet true {\"net\": 8}\nws true {\"ws\": 8}\nsignal\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
