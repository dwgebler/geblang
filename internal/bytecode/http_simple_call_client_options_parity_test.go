package bytecode_test

import "testing"

func TestParityHTTPSimpleCalls_TakeTheRequestWithOptionsClientOptions(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let server = http.listen("127.0.0.1:0", func(Request req): any {
    if (req.path == "/hop") {
        return http.redirect("/big");
    }
    return "0123456789";
});
let base = "http://" + http.serverAddr(server);
for (f in [
    func(): any { return http.get(base + "/hop", {}, {"followRedirects": false}).status; },
    func(): any { return http.get(base + "/hop", {}, {"followRedirects": true}).text(); },
    func(): any { return http.post(base + "/big", "x", {}, {"maxResponseBytes": 4}).text(); },
    func(): any { return http.postJson(base + "/big", {"a": 1}, {}, {"maxResponseBytes": 10, "timeoutMs": 10000}).text(); },
    func(): any { return http.request("GET", base + "/hop", "", {}, {"followRedirects": false, "maxResponseBytes": 1}).status; },
    func(): any { return http.request("GET", base + "/hop", "", {}, {"maxResponseBytes": 1}).text(); },
    func(): any { return http.get(base + "/big", {}, {"connectTimeoutMs": 10000, "readTimeoutMs": 10000, "retries": 2}).text(); },
    func(): any { return http.get(base + "/big", {}, {"timeoutMs": -1}); },
    func(): any { return http.get(base + "/big", {}, {"headers": {"X": "1"}}); },
    func(): any { return http.request("GET", base + "/big", "", {}, {"method": "PUT"}); }
]) {
    try {
        io.println(f());
    } catch (Error e) {
        io.println("${typeof(e)}: ${e.message}");
    }
}
http.close(server);
`
	want := "302\n0123456789\nIOError: http response body exceeds 4 bytes\n0123456789\n" +
		"302\nIOError: http response body exceeds 1 bytes\nValueError: http.get: unknown option \"retries\"\n" +
		"ValueError: http.get options.timeoutMs must be a non-negative int\n" +
		"ValueError: http.get options cannot set headers; pass it as an argument\n" +
		"ValueError: http.request options cannot set method; pass it as an argument\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
