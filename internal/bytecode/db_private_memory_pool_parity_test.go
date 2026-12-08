package bytecode_test

import "testing"

func TestDBPrivateMemoryPoolIgnoresPoolOptionsParity(t *testing.T) {
	source := `
import db;
import io;
import time;
import async.tasks as task;

func check(any conn): void {
    conn.exec("create table t (x int)");
    conn.exec("insert into t values (1)");
    time.sleep(10);
    io.println("${conn.stats()["maxOpenConnections"]} ${conn.queryOne("select count(*) as n from t")["n"]}");
    conn.close();
}

check(db.Connection({"driver": "sqlite", "dsn": ":memory:", "maxIdleConns": 0}));
check(db.Connection({"driver": "sqlite", "dsn": "file::memory:", "connMaxLifetimeMs": 1}));
check(db.Connection({"driver": "sqlite", "dsn": "file:pm?mode=memory", "connMaxIdleTimeMs": 1, "maxOpenConns": 4}));
check(db.connect("sqlite::memory:?maxIdleConns=0"));
check(db.connect("sqlite", ""));
let c = db.Connection("sqlite", ":memory:");
c.configure({"maxOpenConns": 4, "maxIdleConns": 0});
check(c);
let kept = db.Connection("sqlite", ":memory:");
kept.exec("create table k (x int)");
kept.configure({"maxIdleConns": 0, "connMaxLifetimeMs": 1});
time.sleep(10);
io.println(kept.queryOne("select count(*) as n from k")["n"]);
kept.close();
let shared = db.Connection({"driver": "sqlite", "dsn": "file::memory:?cache=shared", "maxOpenConns": 4});
io.println(shared.stats()["maxOpenConnections"]);
shared.close();

let conn = db.Connection({"driver": "sqlite", "dsn": ":memory:", "maxOpenConns": 8, "maxIdleConns": 0});
conn.exec("create table t (x int)");
let tx = conn.begin();
tx.exec("insert into t values (100)");
tx.commit();
let out = task.map([1, 2, 3, 4], func(int i): int {
    conn.exec("insert into t values (?)", i);
    return conn.queryOne("select count(*) as n from t")["n"] as int;
}, {"concurrency": 4});
io.println(out.length());
io.println(conn.queryOne("select sum(x) as s from t")["s"]);
`
	ev, vm := parityOutputsStdlib(t, source)
	want := "1 1\n1 1\n1 1\n1 1\n1 1\n1 1\n0\n4\n4\n110\n"
	if ev != want {
		t.Fatalf("evaluator output = %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output = %q, want %q", vm, want)
	}
}

func TestDBMemorySQLitePragmasParity(t *testing.T) {
	source := `
import db;
import io;

func outcome(func body): string {
    try {
        body();
    } catch (RuntimeError e) {
        return e.message;
    }
    return "ok";
}

for (dsn in [":memory:", "file::memory:", "file:pp?mode=memory", "file::memory:?cache=shared", ""]) {
    let conn = db.Connection({"driver": "sqlite", "dsn": dsn, "foreignKeys": true, "txLock": "immediate", "maxOpenConns": 2});
    conn.exec("create table p (id integer primary key)");
    conn.exec("create table c (id integer primary key, pid integer references p(id))");
    io.println("${dsn}|${conn.queryOne("PRAGMA foreign_keys")["foreign_keys"]}|${outcome(func(): void { conn.exec("insert into c values (1, 9)"); })}");
    conn.exec("PRAGMA query_only = 1");
    io.println(outcome(func(): void { let tx = conn.begin(); tx.rollback(); }));
    conn.close();
}
let shared = db.Connection({"driver": "sqlite", "dsn": "file:pp2?mode=memory&cache=shared", "foreignKeys": true, "txLock": "immediate", "maxOpenConns": 2});
shared.exec("create table p (id integer primary key)");
let held = shared.begin();
io.println("${held.queryOne("PRAGMA foreign_keys")["foreign_keys"]} ${shared.queryOne("PRAGMA foreign_keys")["foreign_keys"]} ${shared.stats()["openConnections"]}");
io.println(outcome(func(): void { let tx = shared.begin(); tx.rollback(); }));
held.rollback();
shared.close();
let plain = db.Connection({"driver": "sqlite", "dsn": ":memory:", "wal": true, "busyTimeoutMs": 250, "cacheSizeKb": 512});
io.println("${plain.queryOne("PRAGMA journal_mode")["journal_mode"]} ${plain.queryOne("PRAGMA busy_timeout")["timeout"]} ${plain.queryOne("PRAGMA cache_size")["cache_size"]}");
plain.close();
`
	ev, vm := parityOutputsStdlib(t, source)
	fk := "constraint failed: FOREIGN KEY constraint failed (787)"
	ro := "attempt to write a readonly database (8)"
	want := ":memory:|1|" + fk + "\n" + ro + "\n" +
		"file::memory:|1|" + fk + "\n" + ro + "\n" +
		"file:pp?mode=memory|1|" + fk + "\n" + ro + "\n" +
		"file::memory:?cache=shared|1|" + fk + "\n" + ro + "\n" +
		"|1|" + fk + "\n" + ro + "\n" +
		"1 1 2\ndatabase table is locked (262)\nmemory 0 -512\n"
	if ev != want {
		t.Fatalf("evaluator output = %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output = %q, want %q", vm, want)
	}
}
