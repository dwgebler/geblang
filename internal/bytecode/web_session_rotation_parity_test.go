package bytecode_test

import (
	"path/filepath"
	"strconv"
	"testing"
)

func TestParityWebSessionSaveKeepsTheSessionId(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import web.session as session;

class FakeRedis {
    dict<string, string> data = {};
    func set(string key, string value): bool { this.data[key] = value; return true; }
    func expire(string key, int seconds): bool { return true; }
    func get(string key): any { return this.data.contains(key) ? this.data[key] : null; }
    func del(string key): int { this.data.delete(key); return 1; }
    func eval(string script, list<string> keys, list<string> args): any {
        this.data[keys[0]] = args[0];
        for (k in keys.slice(1)) { if (this.data.contains(k)) { this.data.delete(k); } }
        return 1;
    }
}

func sid(dict<string, any> response): string {
    let raw = response["headers"]["Set-Cookie"] as string;
    return raw.substring(raw.indexOf("=") + 1, raw.indexOf(";"));
}

func req(string id): dict<string, any> {
    return {"headers": {"Cookie": "geb_sid=" + id}};
}

func probe(any store): list<any> {
    let first = store.save({}, {"n": 1}, {}) as dict<string, any>;
    let old = sid(first);
    let second = store.save({}, {"n": 2}, {}, req(old)) as dict<string, any>;
    let cookie = second["headers"]["Set-Cookie"] as string;
    return [sid(second) == old, store.load(req(old))["n"], cookie.contains("HttpOnly"), cookie.contains("SameSite=Lax")];
}

io.println(probe(session.fileSessionStore(`+strconv.Quote(dir)+`, 60)));
io.println(probe(session.databaseSessionStore(db.Connection("sqlite", ":memory:"), "s", 60).install()));
io.println(probe(session.redisSessionStore(FakeRedis(), "s:", 60)));
`)
	want := "[true, 2, true, true]\n[true, 2, true, true]\n[true, 2, true, true]\n"
	if ev != want || vm != want {
		t.Fatalf("session save in place:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
