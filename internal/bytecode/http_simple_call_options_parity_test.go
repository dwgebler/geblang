package bytecode_test

import "testing"

func TestParityHTTPSimpleCalls_TakeBlockPrivateNetworksAndTLSOptions(t *testing.T) {
	// Arrange
	source := `import io;
import http;
let plain = http.listen("127.0.0.1:0", func(Request req): any { return "ok"; });
let secure = http.listen("127.0.0.1:0", func(Request req): any { return "tls"; }, {"tls": {"selfSigned": true}});
let url = "http://" + http.serverAddr(plain) + "/";
let surl = "https://" + http.serverAddr(secure) + "/";
let block = {"blockPrivateNetworks": true};
let trust = {"tls": {"caCerts": http.serverCert(secure)}};
for (f in [
    func(): any { return http.get(url, {}, {}); },
    func(): any { return http.get(url, {}, block); },
    func(): any { return http.post(url, "x", {}, block); },
    func(): any { return http.postJson(url, {"a": 1}, {}, block); },
    func(): any { return http.request("PUT", url, "x", {}, block); },
    func(): any { return http.get(surl, {}, trust); },
    func(): any { return http.post(surl, "x", {}, trust); },
    func(): any { return http.postJson(surl, {"a": 1}, {}, trust); },
    func(): any { return http.request("GET", surl, "", {}, trust); },
    func(): any { return http.get(url, {}, {"retries": 2}); },
    func(): any { return http.get(url, {}, {"tls": {"minVersion": "1.1"}}); }
]) {
    try {
        io.println((f() as Response).text());
    } catch (Error e) {
        io.println(e.message.contains("non-public address") ? "refused" : "${typeof(e)}: ${e.message}");
    }
}
http.close(plain);
http.close(secure);
`
	want := "ok\nrefused\nrefused\nrefused\nrefused\ntls\ntls\ntls\ntls\n" +
		"ValueError: http.get: unknown option \"retries\"\n" +
		"ValueError: http.get tls.minVersion must be \"1.2\" or \"1.3\"\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
