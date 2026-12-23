package bytecode_test

import "testing"

func TestParityTLSUnknownKeys_RaiseValueErrorOnEverySurface(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import net;
import smtp;
func show(func f): void {
    try { f(); io.println("accepted"); } catch (ValueError e) { io.println(e.message); } catch (Error e) { io.println("${typeof(e)}"); }
}
let typo = {"minVerison": "1.3"};
show(func(): void { http.newClient({"tls": typo}); });
show(func(): void { http.listen("127.0.0.1:0", func(Request r): any { return "x"; }, {"tls": {"selfSigned": true, ...typo}}); });
show(func(): void { http.listen("127.0.0.1:0", func(Request r): any { return "x"; }, {"tls": {"selfSigned": true, "clientCA": "x"}}); });
show(func(): void { http.get("https://127.0.0.1:9/", {}, {"tls": typo}); });
show(func(): void { http.requestWithOptions({"url": "https://127.0.0.1:9/", "tls": typo}); });
show(func(): void { http.requestStream({"url": "https://127.0.0.1:9/", "tls": typo}); });
show(func(): void { net.connectTcp("127.0.0.1:9", {"tls": typo}); });
show(func(): void { net.connectTcp("127.0.0.1:9", {"tls": {"serverName": "x", "verify": true}}); });
show(func(): void { smtp.send({"host": "127.0.0.1", "port": 9, "startTLS": typo}, {"from": "a@b.c", "to": "d@e.f", "subject": "s", "text": "t"}); });
show(func(): void { http.newClient({"tls": {"serverName": "x"}}); });
show(func(): void { http.newClient({"tls": {"verify": true, "minVersion": "1.2", "caCertsOnly": false}}); });
`
	want := "http.newClient tls: unknown option \"minVerison\"\n" +
		"http.listen tls: unknown option \"minVerison\"\n" +
		"http.listen tls: unknown option \"clientCA\"\n" +
		"http.get tls: unknown option \"minVerison\"\n" +
		"http.requestWithOptions tls: unknown option \"minVerison\"\n" +
		"http.requestStream tls: unknown option \"minVerison\"\n" +
		"net.connectTcp tls: unknown option \"minVerison\"\n" +
		"IOError\n" +
		"smtp.send config.startTLS: unknown option \"minVerison\"\n" +
		"accepted\n" +
		"accepted\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
