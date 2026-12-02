package bytecode_test

import "testing"

func TestParityDBDecimalBindsExactText(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let conn = db.Connection("sqlite", ":memory:");
let row = conn.query("select ? as a, ? as b, ? as c", [0.123456789012345678, 1 / 3, 42.0]).toList()[0];
io.println([row["a"], row["b"], row["c"]]);
conn.close();
`)
	want := "[\"0.123456789012345678\", \"0.33333333333333333333\", \"42\"]\n"
	if ev != want || vm != want {
		t.Fatalf("db decimal binding:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
