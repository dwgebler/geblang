package bytecode_test

import "testing"

func TestParityMemoryStoresExpireOnMonotonicClock(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import json;
import time;
import web.cache as cache;
import web.session as session;

func inWindow(int deadline, int before): bool {
    return deadline >= before + 1000 && deadline <= time.monotonic() + 1000;
}

int before = time.monotonic();
let plain = cache.memoryCacheStore(1, 0);
plain.set("k", "v");
let bounded = cache.memoryCacheStore(1, 2);
bounded.set("k", "w");
let payload = json.parse(plain.store.get("k") as string) as dict<string, any>;
let memory = session.memorySessionStore(1);
let raw = memory.save({}, {"n": 1}, {})["headers"]["Set-Cookie"] as string;
string id = raw.substring(raw.indexOf("=") + 1, raw.indexOf(";"));
let record = memory.records.get(id) as dict<string, any>;
io.println([inWindow(payload["expiresAt"] as int, before), inWindow(record["expiresAt"] as int, before)]);
time.sleep(100);
io.println([plain.get("k"), bounded.get("k"), memory.load({"headers": {"Cookie": "geb_sid=" + id}})["n"]]);
time.sleep(1000);
io.println([plain.get("k") == null, bounded.get("k") == null, memory.load({"headers": {"Cookie": "geb_sid=" + id}}).isEmpty()]);
`)
	want := "[true, true]\n[\"v\", \"w\", 1]\n[true, true, true]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s", ev)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s", vm)
	}
}
