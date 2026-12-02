package bytecode_test

import "testing"

// GEBLANG_DEBUG used to put stack traces and source in 500 bodies sent to remote clients.
func TestParityHTTPEnvDebugDoesNotRenderRemotely(t *testing.T) {
	t.Setenv("GEBLANG_DEBUG", "1")
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
func failing(dict<string, any> r): dict<string, any> { throw ValueError("secret detail"); }
let quiet = http.listen("127.0.0.1:0", failing);
let a = http.get("http://${http.serverAddr(quiet)}/");
io.println("${a["status"]} ${(a["body"] as string).trim()}");
http.close(quiet);
let loud = http.listen("127.0.0.1:0", failing, {"debug": true});
let b = http.get("http://${http.serverAddr(loud)}/");
io.println("${b["status"]} ${(b["body"] as string).contains("uncaught ValueError: secret detail")}");
http.close(loud);
`)
	want := "500 Internal Server Error\n500 true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
