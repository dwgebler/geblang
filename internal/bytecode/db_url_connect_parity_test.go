package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityDatabaseURLSQLiteForms(t *testing.T) {
	dir := t.TempDir()
	src := strings.ReplaceAll(strings.ReplaceAll(`import io;
import db;
func roundTrip(db.Connection conn, string table): void {
    conn.exec("drop table if exists ${table}");
    conn.exec("create table ${table} (n int)");
    conn.exec("insert into ${table} values (?)", 7);
    io.println([conn.driver(), conn.queryOne("select n from ${table}")["n"]]);
}
roundTrip(db.connect("sqlite::memory:"), "a");
roundTrip(db.connect("sqlite://:memory:"), "b");
roundTrip(db.Connection("sqlite:DIR/plain.db"), "c");
roundTrip(db.connect("sqlite://DIR/slashes.db"), "d");
roundTrip(db.connect("sqlite:///RELDIR/abs.db"), "e");
roundTrip(db.Connection({"url": "sqlite:DIR/dict.db"}), "f");
roundTrip(db.connect({"driver": "sqlite", "url": "sqlite:DIR/dict.db"}), "g");
roundTrip(db.connect({"driver": "sqlite", "url": "DIR/raw.db"}), "h");
roundTrip(db.connect({"driver": "sqlite", "dsn": "DIR/raw.db"}), "i");
let again = db.connect("sqlite:DIR/plain.db");
io.println(again.queryOne("select n from c")["n"]);
`, "RELDIR", strings.TrimPrefix(dir, "/")), "DIR", dir)
	ev, vm := parityOutputsStdlib(t, src)
	want := strings.Repeat("[\"sqlite\", 7]\n", 9) + "7\n"
	if ev != want || vm != want {
		t.Fatalf("sqlite url forms:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDatabaseURLSQLiteOptions(t *testing.T) {
	dir := t.TempDir()
	src := strings.ReplaceAll(strings.ReplaceAll(`import io;
import db;
let conn = db.connect("sqlite:///RELDIR/opts.db?busyTimeoutMs=1234&wal=false&synchronous=full&foreignKeys=1&cacheSizeKb=2048&mmapSizeMb=1&tempStoreMemory=true&txLock=immediate");
io.println(conn.queryOne("pragma busy_timeout"));
io.println(conn.queryOne("pragma journal_mode"));
io.println(conn.queryOne("pragma synchronous"));
io.println(conn.queryOne("pragma foreign_keys"));
io.println(conn.queryOne("pragma cache_size"));
io.println(conn.queryOne("pragma mmap_size"));
io.println(conn.queryOne("pragma temp_store"));
let tx = conn.begin();
tx.commit();
let defaults = db.connect("sqlite:DIR/defaults.db");
io.println([defaults.queryOne("pragma busy_timeout")["timeout"], defaults.queryOne("pragma journal_mode")["journal_mode"]]);
let pooled = db.connect("sqlite:DIR/pool.db?maxOpenConns=5&connMaxLifetimeMs=60000&connMaxIdleTimeMs=1000&maxIdleConns=2");
io.println(pooled.stats()["maxOpenConnections"]);
let dictWins = db.Connection({"url": "sqlite:DIR/pool.db?maxOpenConns=3&busyTimeoutMs=100", "maxOpenConns": 2, "busyTimeoutMs": 900});
io.println([dictWins.stats()["maxOpenConnections"], dictWins.queryOne("pragma busy_timeout")["timeout"]]);
let urlOnly = db.Connection({"url": "sqlite:DIR/pool.db?maxOpenConns=6", "foreignKeys": true});
io.println([urlOnly.stats()["maxOpenConnections"], urlOnly.queryOne("pragma foreign_keys")["foreign_keys"]]);
for (u in ["sqlite:DIR/bad.db?synchronous=sometimes", "sqlite:DIR/bad.db?txLock=later", "sqlite:DIR/bad.db?maxIdleConns=-1"]) {
    try {
        db.connect(u);
    } catch (Error e) {
        io.println(e.message);
    }
}
`, "RELDIR", strings.TrimPrefix(dir, "/")), "DIR", dir)
	ev, vm := parityOutputsStdlib(t, src)
	want := `{"timeout": 1234}
{"journal_mode": "delete"}
{"synchronous": 2}
{"foreign_keys": 1}
{"cache_size": -2048}
{"mmap_size": 1048576}
{"temp_store": 2}
[5000, "wal"]
5
[2, 900]
[6, 1]
db.Connection synchronous must be OFF, NORMAL, FULL, or EXTRA
db.Connection txLock must be deferred, immediate, or exclusive
db.Connection maxIdleConns out of range
`
	if ev != want || vm != want {
		t.Fatalf("sqlite url options:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDatabaseURLErrorsMaskPasswords(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let bad = [
    "ftp://app:secret@host/db",
    "app.db",
    "sqlite:",
    "sqlite:app.db?_pragma=foreign_keys(1)",
    "sqlite:app.db?wal=maybe",
    "postgres://app:secret@host:port/db",
    "mysql://app:se%zzcret@host/db",
    "postgres://app:secret@host/db?maxOpenConns=lots",
];
for (u in bad) {
    try {
        db.connect(u);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
let dicts = [
    {"driver": "mysql", "url": "postgresql://app:secret@127.0.0.1:1/db"},
    {"driver": "sqlite", "url": "mysql://app:secret@127.0.0.1:1/db"},
    {"url": "sqlite::memory:", "dsn": ":memory:"},
    {"url": "sqlite::memory:", "connectionString": ":memory:"},
];
for (d in dicts) {
    try {
        db.Connection(d);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    db.connect(42);
} catch (Error e) {
    io.println(e.message);
}
`)
	want := `db.Connection unsupported database URL scheme "ftp"; expected sqlite:, postgres://, postgresql:// or mysql://
db.Connection database URL must start with sqlite:, postgres://, postgresql:// or mysql://
db.Connection sqlite database URL needs a file path or :memory:
db.Connection unknown sqlite database URL option "_pragma"
db.Connection database URL option wal must be true or false, got "maybe"
db.Connection malformed database URL (invalid host or port); percent-encode reserved characters (@ : / ? # %) in the user name and password
db.Connection malformed database URL (invalid percent-escape); percent-encode reserved characters (@ : / ? # %) in the user name and password
db.Connection database URL option maxOpenConns must be an integer, got "lots"
db.Connection options.driver "mysql" does not match the postgres database URL
db.Connection options.driver "sqlite" does not match the mysql database URL
db.Connection options.url with a scheme cannot be combined with options.dsn or options.connectionString
db.Connection options.url with a scheme cannot be combined with options.dsn or options.connectionString
db.Connection expects a database URL, an options dict, or driver and connection string
`
	if ev != want || vm != want {
		t.Fatalf("database url errors:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityDatabaseURLServerSchemesReachDriver(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
let targets = [
    "postgres://app:secret@127.0.0.1:1/db?sslmode=disable&maxOpenConns=4&connect_timeout=2",
    "postgresql://app:secret@127.0.0.1:1/db?sslmode=disable",
    "mysql://app:secret@127.0.0.1:1/db?maxOpenConns=4&timeout=2s",
];
for (u in targets) {
    try {
        db.connect(u);
        io.println("connected");
    } catch (IOError e) {
        io.println([typeof(e), e.message.contains("secret"), e.message.contains("refused")]);
    }
}
for (opts in [{"driver": "postgresql", "host": "127.0.0.1", "port": 1, "password": "secret"}, {"driver": "postgresql", "url": "postgresql://app:secret@127.0.0.1:1/db?sslmode=disable"}]) {
    try {
        db.Connection(opts);
    } catch (IOError e) {
        io.println([typeof(e), e.message.contains("secret"), e.message.contains("refused")]);
    }
}
try {
    db.connect("postgresql", "postgres://app:secret@127.0.0.1:1/db?sslmode=disable");
} catch (IOError e) {
    io.println([typeof(e), e.message.contains("secret"), e.message.contains("refused")]);
}
`)
	want := strings.Repeat("[IOError, false, true]\n", 6)
	if ev != want || vm != want {
		t.Fatalf("server url schemes:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
