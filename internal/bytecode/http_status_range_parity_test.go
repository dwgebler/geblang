package bytecode_test

import "testing"

func TestParityOutOfRangeResponseStatusAnswers500(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import web.http as wh;

string path = io.tempFile("served");
io.writeText(path, "file");
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    int status = (req["query"] as string).toInt();
    if (req["path"] == "/stream") {
        dict<string, any> streamed = http.stream(func(http.StreamHandle handle): void {
            http.streamWrite(handle, "x");
            http.streamClose(handle);
        });
        streamed["status"] = status;
        return streamed;
    }
    if (req["path"] == "/file") {
        return wh.serveFile(path, {"status": status});
    }
    return {"status": status, "body": "x"};
});
string base = "http://" + http.serverAddr(server);
for (route in ["/plain", "/stream", "/file"]) {
    for (status in [1, 99999, -5, 201]) {
        io.println("${route} ${status}: ${http.get(base + route + "?" + (status as string)).status}");
    }
}
io.println("stream body: " + http.get(base + "/stream?201").text());
http.shutdown(server);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := ""
	for _, route := range []string{"/plain", "/stream", "/file"} {
		want += route + " 1: 500\n" + route + " 99999: 500\n" + route + " -5: 500\n" + route + " 201: 201\n"
	}
	want += "stream body: x\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
