package bytecode_test

import "testing"

func TestParityStreamWrapperRequestBodiesUploadFiles(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import file;
import streams;

class Upload extends streams.IOStream {
    func Upload(string path) { parent(io.open(path, "r")); }
}
class Forged { any handle; func Forged(any h) { this.handle = h; } }

string path = io.tempFile("upload");
io.writeText(path, "payload");
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "got " + (req["body"] as string)};
});
string url = "http://" + http.serverAddr(server);

let a = streams.open(path);
io.println(http.requestWithOptions({"method": "POST", "url": url, "body": a}).text());
let b = streams.open(path);
io.println(http.post(url, b).text());
let c = Upload(path);
io.println(http.requestWithOptions({"method": "PUT", "url": url, "body": c}).text());
let d = streams.open(path);
let s = http.requestStream({"method": "POST", "url": url, "body": d});
io.println(s.read());
s.close();
io.println(http.post(url, streams.memory("in memory")).text());
let f = file.open(path);
io.println(http.post(url, f).text());
f.close();
let raw = io.open(path, "r");
io.println(http.post(url, raw).text());
io.println(io.readAll(raw) == "");
io.seek(raw, 0);
io.println(http.post(url, Forged(raw)).text());
io.close(raw);
try {
    http.post(url, Forged(3));
} catch (Error e) {
    io.println(e.message);
}
http.shutdown(server);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "got payload\ngot payload\ngot payload\ngot payload\ngot in memory\ngot payload\ngot payload\ntrue\ngot payload\nhttp.post body must be string, bytes, or IOStream (got Forged)\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
