package bytecode_test

import "testing"

func TestDBPoolCallInAGenerator_ItsTaskHoldsTheOnlyConnection_FailsParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io; import db; import async;
func inner(any conn): generator<string> {
    yield "ready";
    try { conn.exec("insert into t values (2)"); yield "no error"; } catch (RuntimeError e) { yield "refused ${e.message.contains("would wait forever")}"; }
}
func outer(any conn): generator<string> { yield "first"; for (v in inner(conn)) { yield v; } }
func work(): list<string> {
    let conn = db.connect("sqlite::memory:");
    defer conn.close();
    conn.exec("create table t (id integer)");
    let tx = conn.begin();
    let direct = [v for v in inner(conn)];
    let nested = [v for v in outer(conn)];
    tx.rollback();
    return [...direct, ...nested];
}
io.println(work());
io.println(await async.run(work));
`)

	line := `["ready", "refused true", "first", "ready", "refused true"]` + "\n"
	if ev != line+line || vm != line+line {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, line+line)
	}
}

func TestDBPoolCallInANestedGenerator_TheTaskThatOpenedTheTransactionEnded_FailsParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io; import db; import async;
let conn = db.connect("sqlite::memory:");
conn.exec("create table t (id integer)");
func inner(): generator<string> {
    try { conn.exec("insert into t values (2)"); yield "no error"; } catch (RuntimeError e) { yield "refused"; }
}
func outer(): generator<string> {
    let tx = conn.begin();
    yield "open";
    for (v in inner()) { yield v; }
    tx.rollback();
}
let g = outer();
io.println(await async.run(func(): string { return g.next() as string; }));
io.println([v for v in g]);
`)

	want := "open\n[\"refused\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
