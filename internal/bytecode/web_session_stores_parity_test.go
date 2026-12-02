package bytecode_test

import "testing"

func TestParityWebSessionMemoryAndCookieStores(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import web.session as session;

func sid(dict<string, any> response): string {
    let raw = response["headers"]["Set-Cookie"] as string;
    return raw.substring(raw.indexOf("=") + 1, raw.indexOf(";"));
}

func req(string value): dict<string, any> {
    return {"headers": {"Cookie": "geb_sid=" + value}};
}

let memory = session.memorySessionStore(60, 2);
let a = sid(memory.save({}, {"n": "a"}, {}));
let b = sid(memory.save({}, {"n": "b"}, {}));
let kept = sid(memory.save({}, {"n": "b2"}, {}, req(b)));
let c = sid(memory.save({}, {"n": "c"}, {}));
let r = sid(memory.regenerate({}, {"n": "r"}, {}, req(c)));
io.println([kept == b, memory.load(req(a)).isEmpty(), memory.load(req(b))["n"], memory.load(req(c)).isEmpty(), memory.load(req(r))["n"], memory.size()]);

let key = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff";
let other = "ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100";
let cookie = session.cookieSessionStore(key, 60);
let value = sid(cookie.save({}, {"user": "ada"}, {}));
let parts = value.split(".");
let rotated = session.cookieSessionStore([other, key], 60);
io.println([cookie.load(req(value))["user"], cookie.load(req(parts[0] + "." + parts[2] + "." + parts[1])).isEmpty(), rotated.load(req(value))["user"], cookie.load(req(sid(rotated.save({}, {"x": 1}, {})))).isEmpty()]);

for (cfg in [{"driver": "memory", "bogus": 1}, {"driver": "cookie"}, {"driver": "nope"}]) {
    try {
        session.storeFromConfig(cfg);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    cookie.save({}, {"blob": "x".repeat(5000)}, {});
} catch (ValueError e) {
    io.println(e.message.contains("4096-byte limit"));
}
io.println([memory instanceof session.SessionStore, cookie instanceof session.SessionStore]);
`)
	want := "[true, true, \"b2\", true, \"r\", 2]\n" +
		"[\"ada\", true, \"ada\", true]\n" +
		"session config: unknown option 'bogus' for driver 'memory' (allowed: driver, ttl, cookieName, maxSessions, sweepIntervalSeconds)\n" +
		"session config: the cookie driver requires 'keys'\n" +
		"session config: unknown driver 'nope' (expected file, memory, redis, database or cookie)\n" +
		"true\n" +
		"[true, true]\n"
	if ev != want || vm != want {
		t.Fatalf("session stores:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
