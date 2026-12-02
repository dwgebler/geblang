package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const rowMapperServeProgram = `import http;
import io;
import db;
import reflect;

enum Kind: string { A = "a", B = "b" }

class Base { int id; }

class Item extends Base {
    string name;
    Kind kind;
    int qty;

    func Item(int id, string name, Kind kind, int qty = 7) {
        this.id = id;
        this.name = name;
        this.kind = kind;
        this.qty = qty;
    }
}

class Tag {
    int id;
    ?string label;
}

let setup = db.Connection("sqlite", "%DB%");
setup.exec("create table items (id integer, name text, kind text, label text)");
for (int i = 1; i <= 20; i++) {
    setup.exec("insert into items values (?, ?, ?, ?)", i, "n${i}", "b", null);
}
setup.close();

let server = http.listen("127.0.0.1:0", func(any req): dict<string, any> {
    let conn = db.Connection("sqlite", "%DB%");
    let total = 0;
    for (item in conn.query("select id, name, kind from items").mapTo(Item)) {
        total = total + item.qty + item.id;
    }
    Tag tag = conn.queryOne(Tag, "select id, label from items where id = ?", 3);
    conn.close();
    return {"status": 200, "body": "${total + tag.id}"};
});
let base = "http://" + http.serverAddr(server) + "/";
let urls = [];
for (i in 1..64) { urls = urls.push(base); }
let pending = http.getAll(urls, {"limit": 16});
let noise = 0;
for (int i = 0; i < 200; i++) {
    noise = noise + reflect.fields(Item, true).length();
}
let results = await pending;
let ok = 0;
for (r in results) {
    if (r.text() == "353") { ok = ok + 1; }
}
io.println("ok ${ok} noise ${noise}");
http.close(server);
`

// Served handlers map rows concurrently while the main program runs reflection; the -race binary must stay clean.
func TestConcurrencyServedRowMappingNoRace(t *testing.T) {
	if os.Getenv("GEBLANG_CONCURRENCY_REPRO") != "1" {
		t.Skip("set GEBLANG_CONCURRENCY_REPRO=1 to run the server concurrency check")
	}
	bin := buildGeblangBinary(t, true)
	for _, mode := range [][]string{nil, {"--disable-vm"}} {
		dbPath := filepath.Join(t.TempDir(), "rows.db")
		prog := writeProgram(t, strings.ReplaceAll(rowMapperServeProgram, "%DB%", dbPath))
		out, err := exec.Command(bin, append(mode, prog)...).CombinedOutput()
		if strings.Contains(string(out), "DATA RACE") {
			t.Errorf("%v: data race while mapping rows:\n%s", mode, out)
		}
		if err != nil {
			t.Errorf("%v: run failed: %v\n%s", mode, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != "ok 64 noise 800" {
			t.Errorf("%v: got %q, want %q", mode, got, "ok 64 noise 800")
		}
	}
}
