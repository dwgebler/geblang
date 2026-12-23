package bytecode_test

import "testing"

func TestParityHTTPClientTLSServerName_VerifiesAgainstGivenName(t *testing.T) {
	// Arrange
	source := `import io;
import http;
func show(string label, func f): void {
    try { f(); io.println("${label} ok"); } catch (Error e) { io.println("${label} ${typeof(e)}"); }
}
let server = http.listen("127.0.0.1:0", func(Request r): any { return "hi"; }, {
    "tls": {"selfSigned": ["api.internal.test"]},
    "onError": func(string m): void {},
});
string ca = http.serverCert(server);
string u = "https://" + http.serverAddr(server) + "/";
dict<string, any> named = {"caCerts": ca, "caCertsOnly": true, "serverName": "api.internal.test"};
dict<string, any> unnamed = {"caCerts": ca, "caCertsOnly": true};
show("newClient named", func(): void { http.newClient({"tls": named}).get(u); });
show("newClient unnamed", func(): void { http.newClient({"tls": unnamed}).get(u); });
show("requestWithOptions named", func(): void { http.requestWithOptions({"url": u, "tls": named}); });
show("requestWithOptions unnamed", func(): void { http.requestWithOptions({"url": u, "tls": unnamed}); });
show("requestStream named", func(): void { http.requestStream({"url": u, "tls": named}).close(); });
show("get named", func(): void { http.get(u, {}, {"tls": named}); });
show("get unnamed", func(): void { http.get(u, {}, {"tls": unnamed}); });
show("other name", func(): void { http.get(u, {}, {"tls": {"caCerts": ca, "caCertsOnly": true, "serverName": "other.test"}}); });
try { http.newClient({"tls": {"serverName": 5}}); } catch (ValueError e) { io.println(e.message); }
http.close(server);
`
	want := "newClient named ok\n" +
		"newClient unnamed TlsError\n" +
		"requestWithOptions named ok\n" +
		"requestWithOptions unnamed TlsError\n" +
		"requestStream named ok\n" +
		"get named ok\n" +
		"get unnamed TlsError\n" +
		"other name TlsError\n" +
		"http.newClient tls.serverName must be string\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
