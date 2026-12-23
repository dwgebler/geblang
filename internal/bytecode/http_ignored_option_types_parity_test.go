package bytecode_test

import "testing"

func TestParityIgnoredWrongOptionTypes_RaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import crypt;
import net;
func show(func f): void {
    try { f(); io.println("accepted"); } catch (ValueError e) { io.println("ValueError ${e.message}"); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
string u = "https://127.0.0.1:9/";
Client c = http.newClient({});
show(func(): void { http.requestWithOptions({"url": u, "method": 5}); });
show(func(): void { http.requestStream({"url": u, "method": null}); });
show(func(): void { http.newClient({"timeoutMs": "5"}); });
show(func(): void { http.newClient({"baseUrl": 5}); });
show(func(): void { http.newClient({"headers": "x"}); });
show(func(): void { http.newClient({"keepAlive": "no"}); });
show(func(): void { http.newClient({"maxIdleConns": "2"}); });
show(func(): void { http.newClient({"proxy": 5}); });
show(func(): void { http.newClient({"proxyFromEnv": "true"}); });
show(func(): void { c.request({"url": u, "method": 5}); });
show(func(): void { c.request({"url": u, "body": 5}); });
show(func(): void { c.request({"url": u, "timeoutMs": "5"}); });
show(func(): void { c.request({"url": u, "retries": "2"}); });
show(func(): void { c.request({"url": u, "retryBackoffMs": "2"}); });
show(func(): void { c.request({"url": u, "retryBackoffMaxMs": "2"}); });
show(func(): void { c.requestAsync({"url": u, "method": 5}); });
show(func(): void { c.requestAsync({"url": u, "body": 5}); });
show(func(): void { c.requestAsync({"url": u, "timeoutMs": "5"}); });
show(func(): void { http.fetchAll([], {"limit": "2"}); });
show(func(): void { http.getAll([], {"limit": "2"}); });
show(func(): void { c.fetchAll([], {"limit": "2"}); });
show(func(): void { http.fetchAll([{"url": u, "method": 5}]); });
show(func(): void { c.fetchStream([{"url": u, "body": 5}]); });
show(func(): void { http.newClient({"tls": {"verify": "false"}}); });
show(func(): void { http.newClient({"tls": {"caCertsOnly": "true"}}); });
show(func(): void { http.requestWithOptions({"url": u, "tls": {"verify": 0}}); });
show(func(): void { net.connectTcp("127.0.0.1:9", {"tls": {"caCertsOnly": "true"}}); });
show(func(): void { http.listen("127.0.0.1:0", func(Request r): any { return "x"; }, {"tls": {"autoCert": "example.com", "autoCertEmail": 5}}); });
show(func(): void { crypt.jwtSign({}, "secret", {"kid": 5}); });
`
	want := "ValueError http.requestWithOptions options.method must be a string\n" +
		"ValueError http.requestStream options.method must be a string\n" +
		"ValueError http.newClient options.timeoutMs must be an int\n" +
		"ValueError http.newClient options.baseUrl must be a string\n" +
		"ValueError http.newClient headers must be dict or http.Headers\n" +
		"ValueError http.newClient options.keepAlive must be a bool\n" +
		"ValueError http.newClient options.maxIdleConns must be an int\n" +
		"ValueError http.newClient options.proxy must be a string\n" +
		"ValueError http.newClient options.proxyFromEnv must be a bool\n" +
		"ValueError Client.request options.method must be a string\n" +
		"ValueError Client.request options.body must be a string\n" +
		"ValueError Client.request options.timeoutMs must be an int\n" +
		"ValueError Client.request options.retries must be an int\n" +
		"ValueError Client.request options.retryBackoffMs must be an int\n" +
		"ValueError Client.request options.retryBackoffMaxMs must be an int\n" +
		"ValueError Client.requestAsync options.method must be a string\n" +
		"ValueError Client.requestAsync options.body must be a string\n" +
		"ValueError Client.requestAsync options.timeoutMs must be an int\n" +
		"ValueError http.fetchAll options.limit must be an int\n" +
		"ValueError http.getAll options.limit must be an int\n" +
		"ValueError Client.fetchAll options.limit must be an int\n" +
		"ValueError http.fetchAll request spec method must be a string\n" +
		"ValueError Client.fetchStream request spec body must be a string\n" +
		"ValueError http.newClient tls.verify must be a bool\n" +
		"ValueError http.newClient tls.caCertsOnly must be a bool\n" +
		"ValueError http.requestWithOptions tls.verify must be a bool\n" +
		"ValueError net.connectTcp tls.caCertsOnly must be a bool\n" +
		"ValueError http.listen tls.autoCertEmail must be a string\n" +
		"ValueError crypt.jwtSign opts.kid must be a string\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
