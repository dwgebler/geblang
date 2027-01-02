package bytecode_test

import (
	"testing"

	"geblang/internal/evaluator"
)

func TestHTTPResponse_ReadsBackAsItIsSentParity(t *testing.T) {
	// Arrange
	source := `
import http;
import io;

let buffer = io.buffer();
io.write(buffer, "held");
list<any> bodies = [5, 12345678901234567890123, 2.50, true, [1, "a"], "s", bytes.fromString("hi"), buffer];
let server = http.listen("127.0.0.1:0", func(http.Request r): http.Response {
    let body = bodies[r.query("i").toInt()];
    return r.path == "/with" ? http.response("x").withBody(body) : http.response(body);
});
string base = "http://" + http.serverAddr(server);
for (int i = 0; i < bodies.length(); i++) {
    for (path in ["/new", "/with"]) {
        let built = path == "/with" ? http.response("x").withBody(bodies[i]) : http.response(bodies[i]);
        string sent = http.get("${base}${path}?i=${i}").text();
        io.println("${sent} ${built.text() == sent} ${built.bytes() == bytes.fromString(sent)}");
    }
}
io.println(http.response(bytes.fromString("{\"a\": 1}")).json()["a"]);
io.println(http.parseJson(http.response(bytes.fromString("[7]")))[0]);
io.println(typeof(http.response(5).body()));
let received = http.get(base + "/new?i=0").withBody(buffer);
io.println("${received.text()} ${received.bytes().length()}");
http.close(server);
`
	want := ""
	for _, sent := range []string{"5", "12345678901234567890123", "2.5", "true", `[1, "a"]`, "s", "hi", "held"} {
		want += sent + " true true\n" + sent + " true true\n"
	}
	want += "1\n7\nstring\nheld 4\n"

	// Act: the class of received responses belongs to the first evaluator made, here one without the buffer
	evaluator.CachedNativeModuleSymbols()
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
