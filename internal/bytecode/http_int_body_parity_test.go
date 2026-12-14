package bytecode_test

import "testing"

func TestParityIntegerHTTPBodiesNeverReadOpenFiles(t *testing.T) {
	// Arrange
	source := `import io;
import http;

string path = io.tempFile("secret");
io.writeText(path, "secret-api-key");
let secret = io.open(path, "r");

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    if (req["path"] == "/handle") { return {"status": 200, "body": secret}; }
    if (req["path"] == "/cast") { return {"status": 200, "body": (req["query"] as string) as int}; }
    return {"status": 200, "body": 1};
});
string base = "http://" + http.serverAddr(server);

io.println(http.get(base + "/literal").text());
io.println(http.get(base + "/cast?1").text());
let viaHandle = http.get(base + "/handle");
io.println("${viaHandle.status()} [${viaHandle.text()}]");
try {
    http.post(base + "/literal", "3" as int);
} catch (Error e) {
    io.println(e.message);
}
try {
    http.requestWithOptions({"method": "POST", "url": base + "/literal", "body": 1});
} catch (Error e) {
    io.println(e.message);
}
try {
    http.requestStream({"method": "POST", "url": base + "/literal", "body": 4});
} catch (Error e) {
    io.println(e.message);
}
http.shutdown(server);
io.close(secret);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "1\n1\n500 []\nhttp.post body must be string, bytes, or IOStream (got int)\nhttp.requestWithOptions body must be string, bytes, or IOStream (got int)\nhttp.requestStream body must be string, bytes, or IOStream (got int)\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
