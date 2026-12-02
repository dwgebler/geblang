package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const parseAsCtorDefaultsProgram = `import io;
import json;
import yaml;
import toml;

func computed(): int { return 40 + 2; }

class P {
    int x;
    int y;
    func P(int x, int y = 7) { this.x = x; this.y = y; }
}

class Q {
    int userId;
    ?string label;
    list<string> tags;
    int extra;
    func Q(int userId, ?string label = null, list<string> tags = [], int extra = computed()) {
        this.userId = userId;
        this.label = label;
        this.tags = tags;
        this.extra = extra;
    }
}

class R {
    int a;
    int b;
    func R(int a = 1, int b = 2) { this.a = a; this.b = b; }
}

class V {
    int a;
    list<int> rest;
    func V(int a, int ...rest) { this.a = a; this.rest = rest; }
}

class O {
    int v;
    func O(int v, int scale = 10) { this.v = v * scale; }
    func O(string s) { this.v = -1; }
}

class Base {
    string kind;
    func Base(string kind = "base") { this.kind = kind; }
}

class Sub extends Base {
    int n;
    func Sub(int n = 3) { parent("sub"); this.n = n; }
}

class W {
    int x;
    int y;
    func W(int x, int y = x + 1) { this.x = x; this.y = y; }
}

class N {
    ?string note;
    func N(?string note) { this.note = note; }
}

func show(string label, any f) {
    try { io.println(label + ": " + "${f()}"); } catch (Error e) { io.println(label + " error: " + e.message); }
}

show("P", func() { let p = json.parseAs("{\"x\": 1}", P); return "${p.x} ${p.y}"; });
show("Q", func() { let q = json.parseAs("{\"userId\": 3, \"tags\": [\"a\"]}", Q); return "${q.userId} ${q.label} ${q.tags} ${q.extra}"; });
show("Q2", func() { let q = json.parseAs("{\"userId\": 3}", Q); return "${q.userId} ${q.label} ${q.tags} ${q.extra}"; });
show("R", func() { let r = json.parseAs("{\"b\": 5}", R); return "${r.a} ${r.b}"; });
show("V", func() { let v = json.parseAs("{\"a\": 4, \"rest\": [1, 2]}", V); return "${v.a} ${v.rest}"; });
show("V2", func() { let v = json.parseAs("{\"a\": 4}", V); return "${v.a} ${v.rest}"; });
show("V3", func() { let v = json.parseAs("{\"a\": 4, \"rest\": 9}", V); return "${v.a}"; });
show("O", func() { let o = json.parseAs("{\"v\": 4}", O); return "${o.v}"; });
show("Sub", func() { let s = json.parseAs("{}", Sub); return "${s.kind} ${s.n}"; });
show("W", func() { let w = json.parseAs("{\"x\": 4}", W); return "${w.x} ${w.y}"; });
show("N", func() { let n = json.parseAs("{}", N); return "${n.note}"; });
show("missing", func() { let p = json.parseAs("{\"y\": 1}", P); return "${p.x}"; });
show("yaml", func() { let p = yaml.parseAs("x: 2\n", P); return "${p.x} ${p.y}"; });
show("toml", func() { let q = toml.parseAs("userId = 9\n", Q); return "${q.userId} ${q.extra}"; });
`

const parseAsCtorDefaultsWant = "P: 1 7\n" +
	"Q: 3 null [\"a\"] 42\n" +
	"Q2: 3 null [] 42\n" +
	"R: 1 5\n" +
	"V: 4 [1, 2]\n" +
	"V2: 4 []\n" +
	"V3 error: deserialize V: variadic field \"rest\" expects a list, got int\n" +
	"O: 40\n" +
	"Sub: sub 3\n" +
	"W: 4 5\n" +
	"N error: deserialize N: missing field \"note\"\n" +
	"missing error: deserialize P: missing field \"x\"\n" +
	"yaml: 2 7\n" +
	"toml: 9 42\n"

func TestParityParseAsConstructorDefaults(t *testing.T) {
	ev, vm := parityOutputs(t, parseAsCtorDefaultsProgram)
	if ev != parseAsCtorDefaultsWant || vm != parseAsCtorDefaultsWant {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, parseAsCtorDefaultsWant)
	}
}

func TestParityParseAsConstructorDefaultsLoader(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, parseAsCtorDefaultsProgram)
	if ev != parseAsCtorDefaultsWant || vm != parseAsCtorDefaultsWant {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, parseAsCtorDefaultsWant)
	}
}

func TestParityParseAsConstructorDefaultsCrossModule(t *testing.T) {
	dir := t.TempDir()
	module := `module ctorremote;
import json;

export func limit(): int { return 5 * 5; }

export class Quota {
    string owner;
    int max;
    func Quota(string owner, int max = limit()) { this.owner = owner; this.max = max; }
}

export class Team extends Quota {
    int seats;
    func Team(string owner, int seats = 4) { parent(owner); this.seats = seats; }
}

export func parseHere(string text): Quota { return json.parseAs(text, Quota); }
`
	if err := os.WriteFile(filepath.Join(dir, "ctorremote.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import json;
import db;
import ctorremote;

class Local extends ctorremote.Quota {
    bool on;
    func Local(string owner, bool on = true) { parent(owner); this.on = on; }
}

let q = json.parseAs("{\"owner\": \"a\"}", ctorremote.Quota);
io.println("${q.owner} ${q.max}");
io.println(ctorremote.parseHere("{\"owner\": \"b\", \"max\": 1}").max);
let t = json.parseAs("{\"owner\": \"c\"}", ctorremote.Team);
io.println("${t.seats} ${t.max}");
let l = json.parseAs("{\"owner\": \"d\"}", Local);
io.println("${l.on} ${l.max}");
let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table q (owner text)");
conn.exec("insert into q values ('e')");
let mq = conn.queryOne(ctorremote.Quota, "select owner from q");
io.println("${mq.owner} ${mq.max}");
let mt = conn.query("select owner from q").mapTo(ctorremote.Team);
io.println("${mt[0].seats} ${mt[0].max}");
let ml = conn.queryOne(Local, "select owner from q");
io.println("${ml.on} ${ml.max}");
`)
	want := "a 25\n1\n4 25\ntrue 25\ne 25\n4 25\ntrue 25\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityDBRowMapperConstructorDefaults(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;

func computed(): int { return 6 * 7; }

class Point {
    int x;
    int y;
    int z;
    list<string> tags;
    func Point(int x, int y = 7, int z = computed(), list<string> tags = []) {
        this.x = x;
        this.y = y;
        this.z = z;
        this.tags = tags;
    }
}

class Strict {
    int x;
    int y;
    func Strict(int x, int y) { this.x = x; this.y = y; }
}

let conn = db.Connection("sqlite", ":memory:");
conn.exec("create table pts (x integer, y integer)");
conn.exec("insert into pts values (1, 2)");
let a = conn.queryOne(Point, "select x from pts");
io.println("${a.x} ${a.y} ${a.z} ${a.tags}");
let b = conn.queryOne(Point, "select x, y from pts");
io.println("${b.x} ${b.y} ${b.z}");
for (p in conn.query("select x from pts").as(Point)) { io.println(p.y + p.z); }
try {
    conn.queryOne(Strict, "select x from pts");
} catch (ValueError e) {
    io.println(e.message);
}
`)
	want := "1 7 42 []\n1 2 42\n49\ndb: cannot map rows to Strict: field y has no column (expected \"y\")\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
