package bytecode_test

import "testing"

// A leaked handle whose close fails at program end failed the evaluator run and was ignored by the VM; both now ignore it.
func TestParityExitIgnoresLeakedHandleCloseErrors(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let conn = db.connect("sqlite::memory:");
conn.exec("create table t (id int)");
let tx = conn.begin();
tx.exec("insert into t values (1)");
tx.exec("rollback");
io.println("rows ${tx.queryOne("select count(*) as n from t")["n"]}");
`)
	want := "rows 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
