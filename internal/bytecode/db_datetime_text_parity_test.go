package bytecode_test

import "testing"

func TestParityDatabaseValueTypesAndInstantText(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import json;
import datetime;
let conn = db.connect("sqlite", ":memory:");
conn.exec("create table t (b boolean, ts datetime, raw blob)");
conn.exec("insert into t values (?, ?, x'00ff')", true, datetime.Instant("2026-01-31T10:20:30.25Z"));
let row = conn.query("select * from t").toList()[0];
io.println([row["b"], typeof(row["ts"]), typeof(row["raw"])]);
io.println("at ${row["ts"]}");
io.println(json.stringify({"at": row["ts"]}));
io.println([row["ts"]]);
`)
	want := "[true, datetime.Instant, bytes]\nat 2026-01-31T10:20:30.25Z\n{\"at\":\"2026-01-31T10:20:30.25Z\"}\n[<datetime.Instant 1769854830.25>]\n"
	if ev != want || vm != want {
		t.Fatalf("db value types:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
