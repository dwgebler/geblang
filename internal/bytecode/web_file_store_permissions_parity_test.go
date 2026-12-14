package bytecode_test

import "testing"

func TestParityFileSessionAndCacheStoresArePrivate(t *testing.T) {
	// Arrange
	source := `import io;
import web.session as session;
import web.cache as cache;

string sessions = io.tempDir("sessperm") + "/sessions";
session.FileSessionStore(sessions, 3600, "sid").save({"status": 200, "headers": {}, "body": ""}, {"user": 1}, {});
string cached = io.tempDir("cacheperm") + "/cache";
cache.FileCacheStore(cached, 60).set("key", "value");
for (dir in [sessions, cached]) {
    list<string> modes = [];
    for (name in io.listDir(dir)) {
        modes.push("${io.stat(dir + "/" + name)["mode"]}");
    }
    io.println("${io.stat(dir)["mode"]} ${modes.join(",")}");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "448 384\n448 384\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
