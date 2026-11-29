package bytecode_test

import "testing"

func TestParityIoLockModesAndHttpHeaders(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import sys;
let path = io.tempDir() + "/parity_lock_mode.txt";
io.writeText(path, "x");
let a = io.open(path, "r");
let b = io.open(path, "r");
io.lock(a, "shared");
let sharedTogether = io.tryLock(b, "shared");
io.unlock(b);
let exclusiveBlocked = !io.tryLock(b);
io.unlock(a);
io.close(a);
io.close(b);
io.remove(path);
let server = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
    return {"status": 200, "body": (request["headers"] as dict<string, any>)["X-Token"] ?? "none"};
});
sys.sleep(20);
let reply = http.get("http://" + http.serverAddr(server) + "/", {"X-Token": "t"}).text();
http.shutdown(server);
io.println([sharedTogether, exclusiveBlocked, reply]);
`)
	want := "[true, true, \"t\"]\n"
	if ev != want || vm != want {
		t.Fatalf("lock modes / http headers:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
