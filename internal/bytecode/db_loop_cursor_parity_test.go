package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const loopCursorSetup = `import io;
import db;
import async;

const Q = "select 1 as id, 'a' as name union select 2, 'b'";
let c = db.Connection({"driver": "sqlite", "dsn": "file:loop_cursor?mode=memory&cache=shared", "maxOpenConns": 20});
func show(string name): void { let n = c.stats()["inUse"]; io.println("${name} ${n}"); }
`

func TestParityLoopClosesItsQueryCursorOnEarlyExit(t *testing.T) {
	// Arrange
	source := `
class Row { int id; string name; }
func first(): int { for (r in c.query(Q)) { return r["id"] as int; } return 0; }
func guarded(): int { for (r in c.query(Q)) { try { return 1; } finally { show("in finally"); } } return 0; }
func deep(int n): void { if (n > 0) { deep(n - 1); return; } for (r in c.query(Q)) { throw ValueError("body"); } }
func deferred(): void { defer show("in defer"); for (r in c.query(Q)) { throw ValueError("body"); } }
func ids(): generator<int> { for (r in c.query(Q)) { yield r["id"] as int; } }
func refuse(any r): bool { throw ValueError("filter"); }
async func inTask(): int { for (r in c.query(Q)) { throw ValueError("task"); } return 0; }

for (r in c.query(Q)) { break; }
show("break");
for (i in 1..4) { for (r in c.query(Q)) { if (i == 2) { break; } continue; } }
show("nested");
first();
show("return");
guarded();
show("return in try");
try { deep(3); } catch (ValueError e) { show(e.message); }
try { deferred(); } catch (ValueError e) { show(e.message); }
for (r in c.query(Q)) { try { throw ValueError("x"); } catch (ValueError e) { show("caught inside"); break; } }
show("caught inside, then break");
try { for (a, b in c.query(Q)) { } } catch (Error e) { show("destructuring"); }
try { io.println([r for r in c.query(Q) if (refuse(r))]); } catch (ValueError e) { show(e.message); }
for (r in c.query([s for s in [Q]][0])) { break; }
show("loop in an argument");
for (r in c.query(Q).as(Row)) { io.println(r.name); break; }
show("as");
for (r in c.queryWithTimeout(5000, Q)) { break; }
show("timeout");
for (r in (c?.query(sql: Q))) { break; }
show("optional and named");
for (id in ids()) { break; }
show("generator");
try { await inTask(); } catch (ValueError e) { show(e.message); }
let tx = c.begin();
for (r in tx.query(Q)) { break; }
for (r in tx.query(Q)) { io.println(r["id"]); break; }
tx.commit();
show("transaction");
let st = c.prepare(Q);
for (r in st.query()) { break; }
for (r in st.query()) { io.println(r["id"]); break; }
show("statement");
st.close();
c.close();
`
	want := "break 0\nnested 0\nreturn 0\nin finally 1\nreturn in try 0\nbody 0\nin defer 0\nbody 0\ncaught inside 1\n" +
		"caught inside, then break 0\ndestructuring 0\nfilter 0\nloop in an argument 0\na\nas 0\ntimeout 0\n" +
		"optional and named 0\ngenerator 0\ntask 0\n1\ntransaction 0\n1\nstatement 0\n"

	// Act
	ev, vm := parityOutputsStdlib(t, loopCursorSetup+source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityLoopKeepsCursorHeldElsewhere(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor := `module cursor_donor;
import db;

export class Repo {
    db.Connection conn;
    any kept = null;
    func Repo(db.Connection conn) { this.conn = conn; }
    func query(string sql): any { this.kept = this.conn.query(sql); return this.kept; }
    func first(string sql): int { for (r in this.conn.query(sql)) { return r["id"] as int; } return 0; }
    func fail(string sql): void { for (r in this.conn.query(sql)) { throw ValueError("donor"); } }
}
`
	if err := os.WriteFile(filepath.Join(dir, "cursor_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `
import cursor_donor;

class Local extends cursor_donor.Repo {
    func Local(db.Connection conn) { parent(conn); }
}
func resume(string name, any rows): void { io.println("${name} ${rows.next()} ${rows.row()["id"]}"); rows.close(); }

let rows = c.query(Q);
for (r in rows) { break; }
resume("variable", rows);
let listed = [c.query(Q)];
for (r in listed[0]) { break; }
resume("list", listed[0]);
let mapped = c.query(Q);
class Row { int id; string name; }
for (r in mapped.as(Row)) { break; }
resume("view", mapped);
let repo = cursor_donor.Repo(c);
for (r in repo.query(Q)) { break; }
resume("method", repo.kept);
let local = Local(c);
for (r in local.query(Q)) { break; }
resume("inherited method", local.kept);
show("resumed");
io.println(local.first(Q));
show("donor return");
try { repo.fail(Q); } catch (ValueError e) { show(e.message); }
c.close();
`
	want := "variable true 2\nlist true 2\nview true 2\nmethod true 2\ninherited method true 2\nresumed 0\n" +
		"1\ndonor return 0\ndonor 0\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, loopCursorSetup+source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
