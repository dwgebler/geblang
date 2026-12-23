package bytecode_test

import "testing"

func TestParityHTTPRequestFunctions_RejectUnknownOptionKeys(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import async.http as ahttp;
let url = "http://127.0.0.1:9/";
let client = http.newClient({"timeoutMs": 1000});
for (f in [
    func(): any { return http.requestWithOptions({"url": url, "blockPrivateNetwork": true}); },
    func(): any { return http.get(url, {}, {"blockPrivateNetwork": true}); },
    func(): any { return http.post(url, "x", {}, {"timeoutMS": 5}); },
    func(): any { return http.postJson(url, {}, {}, {1: true}); },
    func(): any { return http.request("GET", url, "", {}, {"tsl": {}}); },
    func(): any { return http.requestStream({"url": url, "maxResponseBytes": 4}); },
    func(): any { return http.newClient({"blockPrivateNetwork": true}); },
    func(): any { return client.request({"url": url, "blockPrivateNetworks": true}); },
    func(): any { return client.requestAsync({"url": url, "retries": 2}); },
    func(): any { return client.fetchAll([{"url": url}], {"limt": 2}); },
    func(): any { return client.fetchStream([{"url": url, "timeoutMs": 5}]); },
    func(): any { return http.fetchAll([{"url": url, "query": "a"}]); },
    func(): any { return http.getAll([url], {"limit": 1, "parallel": 2}); },
    func(): any { return http.fetchStream([{"url": url, "verb": "GET"}]); },
    func(): any { return await ahttp.requestWithOptions({"url": url, "blockPrivateNetwork": true}); }
]) {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
`
	want := `http.requestWithOptions: unknown option "blockPrivateNetwork"
http.get: unknown option "blockPrivateNetwork"
http.post: unknown option "timeoutMS"
http.postJson: unknown option 1
http.request: unknown option "tsl"
http.requestStream: unknown option "maxResponseBytes"
http.newClient: unknown option "blockPrivateNetwork"
Client.request: unknown option "blockPrivateNetworks"
Client.requestAsync: unknown option "retries"
Client.fetchAll: unknown option "limt"
Client.fetchStream request spec: unknown option "timeoutMs"
http.fetchAll request spec: unknown option "query"
http.getAll: unknown option "parallel"
http.fetchStream request spec: unknown option "verb"
http.requestWithOptions: unknown option "blockPrivateNetwork"
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
