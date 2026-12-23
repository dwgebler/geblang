package bytecode_test

import "testing"

func TestParityHTTPClientOptions_NegativeLimitsRaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let url = "http://127.0.0.1:9/";
let client = http.newClient({"timeoutMs": 1000});
for (f in [
    func(): any { return http.newClient({"timeoutMs": -1}); },
    func(): any { return http.newClient({"maxIdleConns": -1}); },
    func(): any { return client.request({"url": url, "timeoutMs": -5}); },
    func(): any { return client.request({"url": url, "retries": -1}); },
    func(): any { return client.request({"url": url, "retryBackoffMs": -1}); },
    func(): any { return client.request({"url": url, "retryBackoffMaxMs": -1}); },
    func(): any { return client.requestAsync({"url": url, "timeoutMs": -1}); },
    func(): any { return http.fetchAll([url], {"limit": -1}); },
    func(): any { return http.getAll([url], {"limit": -2}); },
    func(): any { return client.fetchAll([url], {"limit": -1}); },
    func(): any { return http.requestStream({"url": url, "timeoutMs": -1}); },
    func(): any { return http.requestWithOptions({"url": url, "timeoutMs": -1}); },
    func(): any { return http.requestWithOptions({"url": url, "connectTimeoutMs": -1}); },
    func(): any { return client.setTimeout(-1); },
    func(): any { return http.request(url).timeout(-1); },
    func(): any { return http.request(url).withTimeout(-1); }
]) {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
io.println(typeof(http.newClient({"timeoutMs": 0, "maxIdleConns": 0})));
`
	want := `http.newClient options.timeoutMs must be a non-negative int
http.newClient options.maxIdleConns must be a non-negative int
Client.request options.timeoutMs must be a non-negative int
Client.request options.retries must be a non-negative int
Client.request options.retryBackoffMs must be a non-negative int
Client.request options.retryBackoffMaxMs must be a non-negative int
Client.requestAsync options.timeoutMs must be a non-negative int
http.fetchAll options.limit must be a non-negative int
http.getAll options.limit must be a non-negative int
Client.fetchAll options.limit must be a non-negative int
http.requestStream options.timeoutMs must be a non-negative int
http.requestWithOptions options.timeoutMs must be a non-negative int
http.requestWithOptions options.connectTimeoutMs must be a non-negative int
Client.setTimeout argument must be a non-negative int
Builder.timeout argument must be a non-negative int
Builder.withTimeout argument must be a non-negative int
Client
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
