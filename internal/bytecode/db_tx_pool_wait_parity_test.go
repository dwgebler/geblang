package bytecode_test

import (
	"path/filepath"
	"strings"
	"testing"
)

const dbTxPoolWaitHelpers = `import io;
import db;
import async;
import time;

func attempt(string name, func body): void {
    try {
        body();
        io.println("${name}: ok");
    } catch (RuntimeError e) {
        io.println("${name}: ${e.message}");
    }
}
`

func TestDBPoolCallsFailWhileOwnTransactionHoldsOnlyConnectionParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, dbTxPoolWaitHelpers+`
let conn = db.connect("sqlite::memory:");
conn.exec("create table t (id integer)");
let tx = conn.begin();
tx.exec("insert into t values (1)");
attempt("exec", func(): void { conn.exec("insert into t values (2)"); });
attempt("query", func(): void { conn.query("select id from t").all(); });
attempt("queryOne", func(): void { conn.queryOne("select id from t"); });
attempt("stream", func(): void { for (row in conn.query("select id from t")) { io.println(row); } });
attempt("begin", func(): void { conn.begin(); });
attempt("prepare", func(): void { conn.prepare("select id from t"); });
try {
    conn.queryWithTimeout(50, "select id from t").all();
} catch (TimeoutError e) {
    io.println("timed: TimeoutError");
}
attempt("migrate", func(): void { conn.migrate([{"id": "m1", "sql": "create table m (x integer)"}]); });
attempt("functional", func(): void { db.query(conn.handle, "select id from t"); });
io.println(tx.queryOne("select count(*) as n from t"));
tx.commit();
io.println(conn.queryOne("select count(*) as n from t"));
`)
	held := "would wait forever: the pool's only connection is held by an open transaction of this task (maxOpenConns 1); run it through the transaction, or commit or roll back first"
	var want strings.Builder
	for _, name := range []string{"exec:db.Connection.exec", "query:db.Connection.query", "queryOne:db.Connection.queryOne", "stream:db.Connection.query", "begin:db.Connection.begin", "prepare:db.Connection.prepare", "migrate:db.Connection.migrate", "functional:db.query"} {
		label, op, _ := strings.Cut(name, ":")
		want.WriteString(label + ": " + op + " " + held + "\n")
		if label == "prepare" {
			want.WriteString("timed: TimeoutError\n")
		}
	}
	want.WriteString("{\"n\": 1}\n{\"n\": 1}\n")
	if ev != want.String() || vm != want.String() {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want.String())
	}
}

func TestDBPoolWaitsForOtherTasksParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, dbTxPoolWaitHelpers+`
let conn = db.connect("sqlite::memory:");
conn.exec("create table t (id integer)");
let open = conn.begin();
let waiter = async.run(func(): any { return conn.queryOne("select count(*) as n from t"); });
time.sleep(30);
open.exec("insert into t values (9)");
open.commit();
io.println("task waits for the caller's commit: ${async.await(waiter)}");

let holder = async.run(func(): string {
    let inner = conn.begin();
    time.sleep(60);
    inner.commit();
    return "task committed";
});
time.sleep(20);
attempt("caller waits for a task's transaction", func(): void { conn.queryOne("select 1 as one"); });
io.println(async.await(holder));
let own = async.await(async.run(func(): string {
    let mine = conn.begin();
    let message = "no error";
    try {
        conn.queryOne("select 1 as one");
    } catch (RuntimeError e) {
        message = e.message;
    }
    mine.rollback();
    return message;
}));
io.println("own task: ${own}");
`)
	want := "task waits for the caller's commit: {\"n\": 1}\n" +
		"caller waits for a task's transaction: ok\n" +
		"task committed\n" +
		"own task: db.Connection.queryOne would wait forever: the pool's only connection is held by an open transaction of this task (maxOpenConns 1); run it through the transaction, or commit or roll back first\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestDBPoolWaitFileBackedPoolSizesParity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pool.db")
	ev, vm := parityOutputsStdlib(t, dbTxPoolWaitHelpers+`
let conn = db.connect({"driver": "sqlite", "path": "`+path+`", "maxOpenConns": 1});
conn.exec("drop table if exists t");
conn.exec("create table t (id integer)");
let tx = conn.begin();
attempt("size 1", func(): void { conn.exec("insert into t values (1)"); });
tx.rollback();
conn.configure({"maxOpenConns": 2});
let a = conn.begin();
attempt("size 2, one held", func(): void { conn.queryOne("select 1 as one"); });
let b = conn.begin();
attempt("size 2, two held", func(): void { conn.queryOne("select 1 as one"); });
a.rollback();
b.rollback();
conn.configure({"maxOpenConns": 1});
let timed = conn.begin(40);
attempt("deadline frees it", func(): void { conn.queryOne("select 1 as one"); });
attempt("ending the expired transaction", func(): void { timed.rollback(); });
conn.configure({"maxOpenConns": 0});
let c = conn.begin();
attempt("unlimited", func(): void { conn.queryOne("select 1 as one"); });
c.rollback();
conn.close();
`)
	want := "size 1: db.Connection.exec would wait forever: the pool's only connection is held by an open transaction of this task (maxOpenConns 1); run it through the transaction, or commit or roll back first\n" +
		"size 2, one held: ok\n" +
		"size 2, two held: db.Connection.queryOne would wait forever: all 2 pool connections are held by open transactions of this task (maxOpenConns 2); run it through the transaction, or commit or roll back first\n" +
		"deadline frees it: ok\n" +
		"ending the expired transaction: sql: transaction has already been committed or rolled back\n" +
		"unlimited: ok\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestDBPoolWaitCrossModuleParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"txpool_donor.gb": `module txpool_donor;

import db;

export func count(db.Connection conn): any {
    return conn.queryOne("select count(*) as n from t");
}

export func openTx(db.Connection conn): db.Transaction {
    return conn.begin();
}
`,
	}, dbTxPoolWaitHelpers+`
import txpool_donor as donor;

let conn = db.connect("sqlite::memory:");
conn.exec("create table t (id integer)");
let tx = conn.begin();
attempt("donor queries", func(): void { donor.count(conn); });
tx.rollback();
let opened = donor.openTx(conn);
attempt("caller queries", func(): void { conn.queryOne("select 1 as one"); });
opened.rollback();
io.println(donor.count(conn));
`)
	held := " would wait forever: the pool's only connection is held by an open transaction of this task (maxOpenConns 1); run it through the transaction, or commit or roll back first\n"
	want := "donor queries: db.Connection.queryOne" + held + "caller queries: db.Connection.queryOne" + held + "{\"n\": 0}\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
