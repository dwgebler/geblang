package bytecode_test

import "testing"

func TestParityDBDriver_HandleAndConnection_ReportDriverAndCacheUpserts(t *testing.T) {
	// Arrange
	source := `import io;
import db;
import web.cache as cache;

let handle = db.open("sqlite", ":memory:");
let conn = db.connect("sqlite", ":memory:");
io.println("${db.driver(handle)} ${db.driver(conn)} ${conn.driver()}");
let store = cache.databaseCacheStore(handle, "c", 60).install();
store.set("k", "first");
store.set("k", {"v": 2});
io.println(store.get("k"));
io.println(db.query(handle, "select count(*) as n from c")[0]["n"]);
try {
    db.driver("nope");
} catch (Error e) {
    io.println("rejected");
}
conn.close();
db.close(handle);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "sqlite sqlite sqlite\n{\"v\": 2}\n1\nrejected\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
