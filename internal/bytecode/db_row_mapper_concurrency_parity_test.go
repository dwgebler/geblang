package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rowMapperConcurrentProgram = `import io;
import db;
import async;
import reflect;
%IMPORTS%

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

func work(int seed): int {
    let conn = db.Connection("sqlite", ":memory:");
    conn.exec("create table items (id integer, name text, kind text, label text%EXTRA_COLUMN_DECL%)");
    for (int i = 1; i <= 20; i++) {
        conn.exec("insert into items values (?, ?, ?, ?%EXTRA_COLUMN_PLACEHOLDER%)", i, "n" + "${i}", "b", null%EXTRA_COLUMN_VALUE%);
    }
    let total = 0;
    for (item in conn.query("select id, name, kind from items").mapTo(Item)) {
        total = total + item.qty + item.id;
    }
    for (int i = 1; i <= 20; i++) {
        Tag tag = conn.queryOne(Tag, "select id, label from items where id = ?", i);
        total = total + tag.id;
        %REMOTE_BODY%
    }
    conn.close();
    return total + seed - seed;
}

list<any> tasks = [];
for (int t = 0; t < 12; t++) {
    let seed = t;
    tasks.push(async.run(func(): any { return work(seed); }));
}
let noise = 0;
for (int i = 0; i < 200; i++) {
    noise = noise + reflect.fields(Item, true).length() + reflect.fields(Tag).length();
}
let results = async.await(async.all(tasks)) as list<any>;
let sum = 0;
for (r in results) { sum = sum + (r as int); }
io.println(sum);
io.println(noise);
io.println(work(0));
`

func rowMapperConcurrentSource(imports, extraDecl, extraPlaceholder, extraValue, remoteBody string) string {
	r := map[string]string{
		"%IMPORTS%":                  imports,
		"%EXTRA_COLUMN_DECL%":        extraDecl,
		"%EXTRA_COLUMN_PLACEHOLDER%": extraPlaceholder,
		"%EXTRA_COLUMN_VALUE%":       extraValue,
		"%REMOTE_BODY%":              remoteBody,
	}
	out := rowMapperConcurrentProgram
	for k, v := range r {
		out = strings.ReplaceAll(out, k, v)
	}
	return out
}

// Concurrent tasks map rows (first use of each class included) while the main VM runs reflection; enforced under go test -race.
func TestParityDBRowMapperConcurrentTasks(t *testing.T) {
	src := rowMapperConcurrentSource("", "", "", "", "")
	ev, vm := parityOutputsStdlib(t, src)
	want := "6720\n1200\n560\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityDBRowMapperConcurrentCrossModule(t *testing.T) {
	dir := t.TempDir()
	module := `module rowremote;

export enum Shade { Light, Dark }

export class Remote {
    int id;
    Shade shade;
    int weight;

    func Remote(int id, Shade shade, int weight = 3) {
        this.id = id;
        this.shade = shade;
        this.weight = weight;
    }
}
`
	if err := os.WriteFile(filepath.Join(dir, "rowremote.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	src := rowMapperConcurrentSource("import rowremote;", ", shade text", ", ?", ", \"Dark\"",
		`rowremote.Remote remote = conn.queryOne(rowremote.Remote, "select id, shade from items where id = ?", i);
        total = total + remote.weight;
        if (remote.shade != rowremote.Shade.Dark) { total = total - 1000; }`)
	ev, vm := parityOutputsModulesDir(t, dir, src)
	want := "7440\n1200\n620\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
