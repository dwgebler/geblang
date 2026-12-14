package bytecode_test

import "testing"

func TestParityHTTPServerRejectsHandlesAsResponseBodies(t *testing.T) {
	// Arrange
	source := `import io;
import http;

string path = io.tempFile("body");
io.writeText(path, "contents");
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    if (req["path"] == "/bare") {
        return io.open(path, "r");
    }
    if (req["path"] == "/bytes") {
        return {"status": 200, "body": io.readBytes(path)};
    }
    return {"status": 200, "body": io.open(path, "r")};
});
string url = "http://" + http.serverAddr(server);
for (p in ["/dict", "/bare", "/bytes"]) {
    let r = http.get(url + p);
    io.println("${p}: ${r.status()} [${r.text()}]");
}
http.close(server);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "/dict: 500 []\n/bare: 500 []\n/bytes: 200 [contents]\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
