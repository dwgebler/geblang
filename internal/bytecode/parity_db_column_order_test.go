package bytecode_test

import "testing"

// Row dicts were built from a Go map, so keys came back sorted instead of in SELECT order.
func TestParityDBRowsKeepColumnOrder(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let conn = db.Connection("sqlite", ":memory:");
conn.exec("CREATE TABLE t (zeta INTEGER, alpha TEXT, mid INTEGER)");
conn.exec("INSERT INTO t VALUES (1, 'a', 2)");
io.println(conn.query("SELECT zeta, alpha, mid FROM t").all()[0].keys());
io.println((conn.queryOne("SELECT mid, zeta FROM t") as dict<string, any>).keys());
for (row in conn.query("SELECT mid, zeta, alpha FROM t")) { io.println((row as dict<string, any>).keys()); }
let tx = conn.begin();
io.println(tx.query("SELECT alpha, zeta FROM t").all()[0].keys());
tx.rollback();
let stmt = conn.prepare("SELECT mid, alpha FROM t");
io.println(stmt.query().all()[0].keys());
stmt.close();
io.println(conn.queryOne("SELECT 1 AS b, 2 AS a, 3 AS b"));
conn.close();
`)
	want := "[\"zeta\", \"alpha\", \"mid\"]\n[\"mid\", \"zeta\"]\n[\"mid\", \"zeta\", \"alpha\"]\n[\"alpha\", \"zeta\"]\n[\"mid\", \"alpha\"]\n{\"b\": 3, \"a\": 2}\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
