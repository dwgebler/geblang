package bytecode_test

import "testing"

func TestParityDBPlaceholderStandardStrings(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let conn = db.Connection("sqlite", ":memory:");
io.println(conn.query("select 'C:\\' as p, :x as x", {"x": "ok"}).toList());
io.println(conn.query("select 'a '':b''' as s, :y as y -- :z\n", {"y": "1"}).toList());
conn.close();
`)
	want := "[{\"p\": \"C:\\\\\", \"x\": \"ok\"}]\n[{\"s\": \"a ':b'\", \"y\": \"1\"}]\n"
	if ev != want || vm != want {
		t.Fatalf("db placeholders:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
