package bytecode_test

import (
	"testing"
	"time"
)

func TestParityHTTPListenAndServe_RejectUnknownOptionKeys(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let h = func(Request r): any { return "ok"; };
let listen = http.listen;
for (f in [
    func(): any { return http.listen("127.0.0.1:0", h, {"maxConcurent": 2}); },
    func(): any { return http.serve("127.0.0.1:0", h, {"maxBodyByte": 10}); },
    func(): any { return listen("127.0.0.1:0", h, {"autoOptions": true}); },
    func(): any { return http.listen("127.0.0.1:0", h, {3: true}); }
]) {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
let s = http.listen("127.0.0.1:0", h, {"maxConcurrent": 2, "queueSize": 1, "onOverload": "wait", "maxStreams": 4, "readHeaderTimeoutMs": 500, "shareHandler": false, "debug": false});
io.println(http.get("http://" + http.serverAddr(s) + "/").text());
http.close(s);
`
	want := `http.listen: unknown option "maxConcurent"
http.serve: unknown option "maxBodyByte"
http.listen: unknown option "autoOptions"
http.listen: unknown option 3
ok
`

	// Act
	var eval, vm string
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		eval, vm = parityOutputsStdlib(t, source)
	}()
	// An accepted unknown key makes http.serve block instead of raising.
	select {
	case <-finished:
	case <-time.After(30 * time.Second):
		t.Fatalf("listen/serve with an unknown option key did not return within 30s")
	}
	if t.Failed() {
		return
	}

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
