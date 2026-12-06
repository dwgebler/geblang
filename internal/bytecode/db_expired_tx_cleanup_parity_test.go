package bytecode_test

import "testing"

func TestDBExpiredTransactionLeftOpenParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import time;
let conn = db.connect("sqlite::memory:");
let expired = conn.begin(20);
time.sleep(60);
io.println(conn.queryOne("select 1 as one"));
let live = conn.begin(60000);
io.println("done");
`)
	want := "{\"one\": 1}\ndone\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
