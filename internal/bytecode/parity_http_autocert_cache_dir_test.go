package bytecode_test

import "testing"

// Without a per-user cache dir, autoCert stored ACME keys in a predictable shared temp directory.
func TestParityAutoCertRequiresPrivateCacheDir(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
func noop(dict<string, any> r): dict<string, any> { return {"status": 200}; }
try {
    http.listen("127.0.0.1:0", noop, {"tls": {"autoCert": "example.com"}});
    io.println("started");
} catch (Error e) {
    io.println(e.message.contains("set tls.autoCertCacheDir to a private directory"));
}
let s = http.listen("127.0.0.1:0", noop, {"tls": {"autoCert": "example.com", "autoCertCacheDir": io.tempDir("geb-acme-")}});
http.close(s);
io.println("explicit dir ok");
`)
	want := "true\nexplicit dir ok\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
