package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

// hookedNativesDonor holds the program state that the hooks of the test below read and count.
const hookedNativesDonor = `module hooks;
export int calls = 0;
export string who = "nobody";
export func setWho(string w): void { who = w; }
export class BaseDoc {
    string title = "t";
    func __serialize(): any { calls = calls + 1; return {"title": this.title, "who": who}; }
    func __string(): string { calls = calls + 1; return "Doc ${who}"; }
}
export class Row {
    int id;
    func Row(int id) { calls = calls + 1; this.id = id; }
    func ~Row() { }
    func label(): string { return "${this.id} ${who}"; }
}
export class Sink {
    func handle(string level, string message, dict<string, any> fields): void { calls = calls + 1; who = who + "!"; }
}
export class Events {
    func onStartObject(): void { calls = calls + 1; who = who + "?"; }
    func onEndObject(): void { }
    func onStartArray(): void { }
    func onEndArray(): void { }
    func onKey(string k): void { }
    func onValue(any v): void { }
    func onError(any e): void { }
}
export class Cell { func __invoke(any row): string { calls = calls + 1; return who; } }
export class Check { func __invoke(any v): any { calls = calls + 1; return null; } }
`

func TestHookedNatives_RunTheHooksOfTheRequestThatCalledThem(t *testing.T) {
	// Arrange
	source := `import cli;
import db;
import hooks;
import http;
import io;
import json;
import log;
import serde;
import reflect;
import async;

class Doc extends hooks.BaseDoc { }
class LocalRow extends hooks.Row { func LocalRow(int id) { parent(id); } }

let conn = db.connect("sqlite", "file:nchooks?mode=memory&cache=shared");
db.exec(conn, "drop table if exists t");
db.exec(conn, "create table t (id integer)");
db.exec(conn, "insert into t values (1), (2)");
let c = db.Connection("sqlite", "file:nchooks?mode=memory&cache=shared");
let logger = log.custom(hooks.Sink());
let asJson = http.jsonResponse;

let echo = http.listen("127.0.0.1:0", func(http.Request r): any { return http.response(r.body as string); });
func run(string k): string {
    if (k == "postJson") { return http.postJson("http://" + http.serverAddr(echo), Doc()).text(); }
    if (k == "jsonResponse") { return http.jsonResponse(Doc()).text(); }
    if (k == "value") { return asJson(Doc()).text(); }
    if (k == "mapped") { return [Doc()].map(http.jsonResponse)[0].text(); }
    if (k == "withJson") { return "${http.request("http://127.0.0.1:1").withJson(Doc())._body}"; }
    if (k == "serde") { return serde.stringify("yaml", {"d": Doc()}).trim(); }
    if (k == "eprint") { io.stderrPrintln(Doc()); return "ok"; }
    if (k == "logger") { logger.info("m", {}); return hooks.who; }
    if (k == "logfn") { log.info(logger, "m", {}); return hooks.who; }
    if (k == "stream") { json.stream("{}", hooks.Events()); return hooks.who; }
    if (k == "table") { return cli.table([{"a": 1}], {"columns": [{"header": "x", "value": hooks.Cell()}]}) as string; }
    if (k == "mapTo") { return c.query("select id from t").mapTo(hooks.Row)[1].label(); }
    if (k == "for") { let out = ""; for (r in c.query("select id from t").as(LocalRow)) { out = out + r.label() + ";"; } return out; }
    if (k == "queryOne") { return c.queryOne(hooks.Row, "select id from t").label(); }
    if (k == "method") { let q = c.queryOne; return q(LocalRow, "select id from t").label(); }
    if (k == "task") { return async.await(async.run(func(): string { return c.queryOne(LocalRow, "select id from t").label() + http.jsonResponse(Doc()).text(); })); }
    if (k == "gen") { let g = (func(): generator<string> { yield c.queryOne(LocalRow, "select id from t").label(); })(); let out = ""; for (x in g) { out = out + x; } return out; }
    if (k == "reflected") { let m = reflect.method(c, "queryOne"); return (m(LocalRow, "select id from t") as LocalRow).label(); }
    if (k == "column") { return cli.table([Doc()], {"columns": [{"header": "x", "value": json.stringify}]}) as string; }
    if (k == "statement") { let p = c.prepare("select id from t"); let out = p.queryOne(LocalRow).label(); p.close(); return out; }
    if (k == "tx") { let tx = c.begin(); let out = tx.queryOne(LocalRow, "select id from t").label(); tx.rollback(); return out; }
    return "?";
}
func handler(http.Request r): any {
    hooks.setWho("alice");
    if (r.path.startsWith("/s-")) {
        let k = r.path.replace("/s-", "");
        return http.stream(func(any st): void { http.streamWrite(st, run(k)); });
    }
    return http.response(run(r.path.replace("/", "")));
}
for (share in [false, true]) {
    let s = http.listen("127.0.0.1:0", handler, {"shareHandler": share});
    let u = "http://" + http.serverAddr(s);
    for (k in ["jsonResponse", "value", "mapped", "withJson", "serde", "eprint", "logger", "logfn", "stream", "table", "mapTo", "for", "queryOne", "method", "task", "gen", "reflected", "column", "statement", "tx", "postJson"]) {
        for (pre in ["/", "/s-"]) {
            let before = hooks.calls;
            let text = http.get(u + pre + k).text().replace("\n", " ");
            io.println("${share} ${pre}${k}: ${text} ran=${hooks.calls > before} ${hooks.who}");
            hooks.setWho("nobody");
        }
    }
    http.close(s);
}
http.close(echo);
`
	rows := []struct{ name, text, who string }{
		{"jsonResponse", `{"title":"t","who":"alice"}`, "alice"},
		{"value", `{"title":"t","who":"alice"}`, "alice"},
		{"mapped", `{"title":"t","who":"alice"}`, "alice"},
		{"withJson", `{"title":"t","who":"alice"}`, "alice"},
		{"serde", `d:     title: t     who: alice`, "alice"},
		{"eprint", `ok`, "alice"},
		{"logger", `alice!`, "alice!"},
		{"logfn", `alice!`, "alice!"},
		{"stream", `alice?`, "alice?"},
		{"table", `x     ----- alice`, "alice"},
		{"mapTo", `2 alice`, "alice"},
		{"for", `1 alice;2 alice;`, "alice"},
		{"queryOne", `1 alice`, "alice"},
		{"method", `1 alice`, "alice"},
		{"task", `1 alice{"title":"t","who":"alice"}`, "alice"},
		{"gen", `1 alice`, "alice"},
		{"reflected", `1 alice`, "alice"},
		{"column", `x                           --------------------------- {"title":"t","who":"alice"}`, "alice"},
		{"statement", `1 alice`, "alice"},
		{"tx", `1 alice`, "alice"},
		{"postJson", `{"title":"t","who":"alice"}`, "alice"},
	}
	var want strings.Builder
	for _, shared := range []bool{false, true} {
		for _, row := range rows {
			for _, prefix := range []string{"/", "/s-"} {
				program := "nobody"
				if shared {
					program = row.who
				}
				fmt.Fprintf(&want, "%t %s%s: %s ran=%t %s\n", shared, prefix, row.name, row.text, shared, program)
			}
		}
	}

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"hooks.gb": hookedNativesDonor}, source)

	// Assert
	if ev != want.String() || vm != want.String() {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want.String())
	}
}
