package bytecode_test

import (
	"strings"
	"testing"
)

func TestParitySQLitePathsKeepTheirFileName(t *testing.T) {
	dir := t.TempDir()
	src := strings.ReplaceAll(strings.ReplaceAll(`import io;
import db;
func touch(db.Connection conn): void {
    conn.exec("drop table if exists t");
    conn.exec("create table t (n int)");
    conn.exec("insert into t values (1)");
}
touch(db.connect("sqlite", "/" + "/RELDIR/raw-double.db"));
touch(db.connect("sqlite", "DIR/raw sp#1%41.db"));
touch(db.connect({"driver": "sqlite", "dsn": "/" + "/RELDIR/dict-double.db", "foreignKeys": true}));
touch(db.connect("sqlite:////RELDIR/url-four.db?busyTimeoutMs=100"));
touch(db.connect("sqlite:DIR/url sp#2%42.db"));
touch(db.connect("sqlite:///RELDIR/url-three.db"));
let names = io.listDir("DIR").filter((string n) => n.endsWith(".db")).sorted();
io.println(names);
let again = db.connect("sqlite", "DIR/raw sp#1%41.db");
io.println([again.queryOne("select count(*) as c from t")["c"], again.queryOne("pragma journal_mode")["journal_mode"]]);
`, "RELDIR", strings.TrimPrefix(dir, "/")), "DIR", dir)
	ev, vm := parityOutputsStdlib(t, src)
	want := "[\"dict-double.db\", \"raw sp#1%41.db\", \"raw-double.db\", \"url sp#2%42.db\", \"url-four.db\", \"url-three.db\"]\n[1, \"wal\"]\n"
	if ev != want || vm != want {
		t.Fatalf("sqlite paths:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
