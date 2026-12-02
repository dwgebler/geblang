package bytecode_test

import (
	"path/filepath"
	"strconv"
	"testing"
)

func TestParityWebSessionRotatesOnlyOnIdentityChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	ev, vm := parityOutputsStdlib(t, `import io;
import db;
import web.auth as auth;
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

class PlainStore {
    dict<string, dict<string, any>> records = {};
    int next = 0;
    func load(dict<string, any> request): dict<string, any> {
        string id = (request["headers"]["Cookie"] as string).substring(8);
        return this.records.contains(id) ? this.records[id] : {};
    }
    func save(dict<string, any> response, dict<string, any> data, dict<string, any> options): dict<string, any> {
        this.next += 1;
        string id = "p" + (this.next as string);
        this.records[id] = data;
        return {"headers": {"Set-Cookie": "geb_sid=" + id + "; Path=/"}};
    }
    func clear(dict<string, any> response, dict<string, any> request): dict<string, any> {
        this.records.delete((request["headers"]["Cookie"] as string).substring(8));
        return response;
    }
}

func sid(dict<string, any> response): string {
    let raw = response["headers"]["Set-Cookie"];
    let last = (raw instanceof list ? (raw as list<any>)[(raw as list<any>).length() - 1] : raw) as string;
    return last.substring(last.indexOf("=") + 1, last.indexOf(";"));
}

func req(string id): dict<string, any> {
    return {"headers": {"Cookie": "geb_sid=" + id}};
}

func probe(any store): list<any> {
    let anon = sid(store.save({}, {"cart": 1}, {}) as dict<string, any>);
    let flashed = sid(session.withFlash(store, {}, req(anon), "ok", "hi", {}));
    let user = sid(auth.login(store, {}, {"name": "Ada"}, {}, req(anon)));
    let regen = sid(store.regenerate({}, {"user": {"name": "Ada"}, "admin": true}, {}, req(user)) as dict<string, any>);
    let out = auth.logout(store, {}, req(regen));
    return [flashed == anon, user != anon, store.load(req(anon)).isEmpty(), auth.currentUser(store, req(user)).isEmpty(), store.load(req(regen)).isEmpty(), sid(out)];
}

io.println(probe(session.fileSessionStore(`+strconv.Quote(dir)+`, 60)));
io.println(probe(session.databaseSessionStore(db.Connection("sqlite", ":memory:"), "s", 60).install()));
io.println(probe(session.redisSessionStore(FakeRedis(), "s:", 60)));
let plain = PlainStore();
let first = sid(plain.save({}, {"cart": 1}, {}));
let rotated = sid(session.regenerate(plain, {}, {"user": "ada"}, {}, req(first)));
io.println([first, rotated, plain.records.contains(first)]);
`)
	want := "[true, true, true, true, true, \"\"]\n[true, true, true, true, true, \"\"]\n[true, true, true, true, true, \"\"]\n[\"p1\", \"p2\", false]\n"
	if ev != want || vm != want {
		t.Fatalf("session identity rotation:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
