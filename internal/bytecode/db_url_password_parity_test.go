package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityDatabaseErrorsNeverQuoteThePassword(t *testing.T) {
	src := `import io;
import db;
let urls = [
    "postgres://app:hun?ter2@127.0.0.1:1/db",
    "postgres://app:123?hunter2@127.0.0.1:1/db",
    "postgres://app:hun/ter2@127.0.0.1:1/db",
    "postgres://app:hun#ter2@127.0.0.1:1/db",
    "postgres://app:hun@ter2@127.0.0.1:1/db?sslmode=disable",
    "postgres://app:hun:ter2@127.0.0.1:1/db?sslmode=disable",
    "postgres://127.0.0.1:1/db?password=hunter2&sslmode=bogus",
    "mysql://app:hun?ter2@127.0.0.1:1/db",
    "mysql://app:hun/ter2@127.0.0.1:1/db",
    "mysql://app:hun#ter2@127.0.0.1:1/db",
    "mysql://app:hun@ter2@127.0.0.1:1/db?timeout=2s",
    "mysql://app:hun:ter2@127.0.0.1:1/db?timeout=2s",
];
for (url in urls) {
    for (open in [() => db.connect(url), () => db.Connection({"url": url}), () => db.connect(url.startsWith("mysql") ? "mysql" : "postgres", url)]) {
        try {
            open();
            io.println("opened");
        } catch (Error e) {
            io.println(e.message.contains("ter2") ? "leaked" : "masked");
        }
    }
}
try {
    db.connect("postgres", "host=127.0.0.1 port=1 password=hunter2 sslmode=bogus");
} catch (Error e) {
    io.println(e.message.contains("ter2") ? "leaked" : "masked");
}
`
	ev, vm := parityOutputsStdlib(t, src)
	want := strings.Repeat("masked\n", 12*3+1)
	if ev != want || vm != want {
		t.Fatalf("database errors quote a password:\nevaluator: %q\nvm: %q", ev, vm)
	}
}
