package bytecode_test

import "testing"

func TestParityNullOrWrongHeaders_RaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
func show(func f): void {
    try { f(); io.println("accepted"); } catch (ValueError e) { io.println("ValueError ${e.message}"); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
string u = "http://127.0.0.1:9/";
Client c = http.newClient({});
show(func(): void { c.get(u, null); });
show(func(): void { c.post(u, "b", 5); });
show(func(): void { c.request({"url": u, "headers": null}); });
show(func(): void { c.requestAsync({"url": u, "headers": null}); });
show(func(): void { c.getAsync(u, null); });
show(func(): void { c.postAsync(u, "b", "x"); });
show(func(): void { c.fetchAll([{"url": u, "headers": null}]); });
show(func(): void { c.fetchStream([{"url": u, "headers": 1}]); });
show(func(): void { http.fetchAll([{"url": u, "headers": null}]); });
show(func(): void { http.fetchStream([{"url": u, "headers": null}]); });
show(func(): void { http.get(u, null); });
`
	want := "ValueError Client.get headers must be dict or http.Headers\n" +
		"ValueError Client.post headers must be dict or http.Headers\n" +
		"ValueError Client.request headers must be dict or http.Headers\n" +
		"ValueError Client.requestAsync headers must be dict or http.Headers\n" +
		"ValueError Client.getAsync headers must be dict or http.Headers\n" +
		"ValueError Client.postAsync headers must be dict or http.Headers\n" +
		"ValueError Client.fetchAll request spec headers must be dict or http.Headers\n" +
		"ValueError Client.fetchStream request spec headers must be dict or http.Headers\n" +
		"ValueError http.fetchAll request spec headers must be dict or http.Headers\n" +
		"ValueError http.fetchStream request spec headers must be dict or http.Headers\n" +
		"ValueError http.get headers must be dict or http.Headers\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
