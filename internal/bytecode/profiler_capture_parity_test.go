package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const profilerCaptureSummary = `func summary(dict<string, any> ev): string {
    if (ev["kind"] == "db") {
        return "db ${ev["op"]} ${ev["sql"]} ${ev["params"]} rows=${ev["rows"]} error=${ev["error"] != null}";
    }
    if (ev["kind"] == "http") {
        return "http ${ev["method"]} ${ev["status"]} error=${ev["error"] != null}";
    }
    return "${ev["kind"]} ${ev["dropped"]}";
}
`

func TestParityProfilerCapture_DatabaseCalls_RecordedInOrder(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import profiler;
`+profilerCaptureSummary+`
let conn = db.connect("sqlite", ":memory:");
conn.exec("create table t (id integer)");
profiler.beginCapture();
db.exec(conn.handle, "insert into t values (?)", 1);
conn.exec("insert into t values (:id)", {"id": 2});
let tx = conn.begin();
tx.exec("insert into t values (?)", 3);
tx.commit();
let stmt = conn.prepare("select id from t where id > ?");
stmt.query(1).all();
stmt.close();
for (row in conn.query("select id from t")) {}
try { conn.exec("insert into missing values (1)"); } catch (Error e) {}
let open = conn.query("select id from t");
let events = profiler.endCapture();
open.close();
for (e in events) { io.println(summary(e)); }
try { profiler.endCapture(); } catch (RuntimeError e) { io.println("no capture"); }
`)
	want := "db exec insert into t values (?) [1] rows=1 error=false\n" +
		"db exec insert into t values (:id) {\"id\": 2} rows=1 error=false\n" +
		"db exec insert into t values (?) [3] rows=1 error=false\n" +
		"db query select id from t where id > ? [1] rows=2 error=false\n" +
		"db query select id from t [] rows=3 error=false\n" +
		"db exec insert into missing values (1) [] rows=null error=true\n" +
		"db query select id from t [] rows=null error=false\n" +
		"no capture\n"
	if ev != want || vm != want {
		t.Fatalf("db capture:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityProfilerCapture_NestedAndHttp_RecordIntoInnermost(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import http;
import profiler;
`+profilerCaptureSummary+`
let conn = db.connect("sqlite", ":memory:");
conn.exec("create table t (id integer)");
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 201, "body": "ok"};
});
let base = "http://" + http.serverAddr(server);
profiler.beginCapture();
http.get(base + "/a");
profiler.beginCapture({"http": false});
conn.exec("insert into t values (1)");
http.get(base + "/b");
let inner = profiler.endCapture();
try { http.get("http://127.0.0.1:1/"); } catch (Error e) {}
let outer = profiler.endCapture();
http.shutdown(server);
for (e in inner) { io.println("inner " + summary(e)); }
for (e in outer) { io.println("outer " + summary(e)); }
io.println(outer[0]["url"] == base + "/a");
`)
	want := "inner db exec insert into t values (1) [] rows=1 error=false\n" +
		"outer http GET 201 error=false\n" +
		"outer http GET null error=true\n" +
		"true\n"
	if ev != want || vm != want {
		t.Fatalf("nested capture:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityProfilerCapture_OverLimit_AppendsOverflow(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import profiler;
`+profilerCaptureSummary+`
let conn = db.connect("sqlite", ":memory:");
conn.exec("create table t (id integer)");
profiler.beginCapture();
for (i in range(1, 1002)) { conn.exec("insert into t values (?)", i); }
let events = profiler.endCapture();
io.println(events.length());
io.println(summary(events[999]));
io.println(summary(events[1000]));
`)
	want := "1001\ndb exec insert into t values (?) [1000] rows=1 error=false\noverflow 2\n"
	if ev != want || vm != want {
		t.Fatalf("overflow:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityProfilerCapture_CrossModule_CallsRecorded(t *testing.T) {
	dir := t.TempDir()
	helper := `module capturehelper;
import db;
import profiler;
export func add(any conn, int id): void {
    db.exec(conn, "insert into t values (?)", id);
}
export func start(): void {
    profiler.beginCapture();
}
export func finish(): list<dict<string, any>> {
    return profiler.endCapture();
}
export func depth(): int {
    return profiler.captureDepth();
}
`
	if err := os.WriteFile(filepath.Join(dir, "capturehelper.gb"), []byte(helper), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import db;
import profiler;
import capturehelper;
`+profilerCaptureSummary+`
let conn = db.open("sqlite", ":memory:");
db.exec(conn, "create table t (id integer)");
profiler.beginCapture();
capturehelper.add(conn, 5);
for (e in profiler.endCapture()) { io.println(summary(e)); }
capturehelper.start();
io.println("depth ${profiler.captureDepth()} ${capturehelper.depth()}");
db.exec(conn, "delete from t");
for (e in capturehelper.finish()) { io.println(summary(e)); }
io.println("depth ${capturehelper.depth()}");
`)
	want := "db exec insert into t values (?) [5] rows=1 error=false\n" +
		"depth 1 1\n" +
		"db exec delete from t [] rows=1 error=false\n" +
		"depth 0\n"
	if ev != want || vm != want {
		t.Fatalf("cross-module capture:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityProfilerCapture_StartNs_OnMonotonicNsClockInCallOrder(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import http;
import profiler;
import time;
let conn = db.connect("sqlite", ":memory:");
conn.exec("create table t (id integer)");
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "ok"};
});
let base = "http://" + http.serverAddr(server);
let before = time.monotonicNs();
profiler.beginCapture();
conn.exec("insert into t values (1)");
let mid = time.monotonicNs();
http.get(base + "/a");
let afterHttp = time.monotonicNs();
let rows = conn.query("select id from t");
let beforeRead = time.monotonicNs();
for (row in rows) {}
let events = profiler.endCapture();
let after = time.monotonicNs();
http.shutdown(server);
for (e in events) { io.println("${e["kind"]} ${typeof(e["startNs"])} ${e.keys()}"); }
io.println(events[0]["startNs"] >= before && events[0]["startNs"] <= mid);
io.println(events[1]["startNs"] >= mid && events[1]["startNs"] <= afterHttp);
io.println(events[2]["startNs"] >= afterHttp && events[2]["startNs"] <= beforeRead);
io.println(events[0]["startNs"] < events[1]["startNs"] && events[1]["startNs"] < events[2]["startNs"] && events[2]["startNs"] < after);
`)
	want := "db int [\"kind\", \"op\", \"sql\", \"params\", \"startNs\", \"durationNs\", \"rows\", \"error\"]\n" +
		"http int [\"kind\", \"method\", \"url\", \"status\", \"startNs\", \"durationNs\", \"error\"]\n" +
		"db int [\"kind\", \"op\", \"sql\", \"params\", \"startNs\", \"durationNs\", \"rows\", \"error\"]\n" +
		"true\ntrue\ntrue\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("startNs:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityProfilerCapture_CaptureDepth_TracksNestingOnCallingTaskOnly(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import profiler;
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "${profiler.captureDepth()}"};
});
let base = "http://" + http.serverAddr(server);
io.println(profiler.captureDepth());
profiler.beginCapture();
io.println(profiler.captureDepth());
profiler.beginCapture({"db": false});
io.println(profiler.captureDepth());
io.println("handler " + http.get(base + "/")["body"]);
profiler.endCapture();
io.println(profiler.captureDepth());
profiler.endCapture();
io.println(profiler.captureDepth());
try { profiler.endCapture(); } catch (RuntimeError e) { io.println("depth ${profiler.captureDepth()}"); }
http.shutdown(server);
`)
	want := "0\n1\n2\nhandler 0\n1\n0\ndepth 0\n"
	if ev != want || vm != want {
		t.Fatalf("captureDepth:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
