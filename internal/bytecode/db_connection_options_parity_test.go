package bytecode_test

import "testing"

func TestParityDBOptionValuesCannotAddConnectionSettings(t *testing.T) {
	// Arrange
	source := `import io;
import db;

func attempt(dict<string, any> options): string {
    try {
        db.Connection(options).query("SELECT 1");
        return "connected";
    } catch (Error e) {
        return e.message;
    }
}
string pg = attempt({"driver": "postgres", "host": "127.0.0.1", "port": 1, "user": "app", "password": "x port=2", "database": "app"});
string my = attempt({"driver": "mysql", "host": "127.0.0.1", "port": 1, "user": "app", "password": "pw", "database": "app?timeout=bogus"});
io.println("pg dialed port 1: ${pg.contains("127.0.0.1:1 ")}");
io.println("pg dialed port 2: ${pg.contains("127.0.0.1:2")}");
io.println("mysql parsed injected timeout: ${my.contains("invalid duration")}");
io.println("mysql dialed port 1: ${my.contains("127.0.0.1:1")}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "pg dialed port 1: true\npg dialed port 2: false\nmysql parsed injected timeout: false\nmysql dialed port 1: true\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
