package bytecode_test

import "testing"

func TestParityWrongOptionValues_RaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import crypt;
import net;
import smtp;
func show(func f): void {
    try { f(); io.println("accepted"); } catch (ValueError e) { io.println("ValueError ${e.message}"); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
string u = "https://127.0.0.1:9/";
string tok = crypt.jwtSign({"sub": "x"}, "secret");
show(func(): void { crypt.jwtVerify(tok, "secret", {"issuer": null}); });
show(func(): void { crypt.jwtVerifyDetailed(tok, "secret", {"audience": 5}); });
show(func(): void { crypt.jwtVerify(tok, "secret", {"leewaySeconds": "30"}); });
show(func(): void { crypt.jwtSign({}, "s", {"alg": 5}); });
show(func(): void { http.requestWithOptions({"url": u, "blockPrivateNetworks": "true"}); });
show(func(): void { http.get(u, {}, {"followRedirects": "no"}); });
show(func(): void { http.requestStream({"url": 5}); });
show(func(): void { http.newClient({"connectTimeoutMs": "1"}); });
show(func(): void { http.newClient({}).request({"url": u, "retryStatuses": "500"}); });
show(func(): void { http.newClient({}).requestAsync({"url": u, "readTimeoutMs": "x"}); });
show(func(): void { http.newClient({"tls": {"caCerts": 5}}); });
show(func(): void { http.listen("127.0.0.1:0", func(Request r): any { return "x"; }, {"tls": {"selfSigned": "yes"}}); });
show(func(): void { net.connectTcp("127.0.0.1:9", {"tls": {"serverName": 5}}); });
show(func(): void { smtp.send({"host": "h", "tls": "yes"}, {"from": "a@b.c", "to": "d@e.f", "subject": "s", "text": "t"}); });
show(func(): void { http.requestWithOptions({}); });
`
	want := "ValueError crypt.jwtVerify opts.issuer must be a string\n" +
		"ValueError crypt.jwtVerifyDetailed opts.audience must be a string\n" +
		"ValueError crypt.jwtVerify opts.leewaySeconds must be a non-negative int\n" +
		"ValueError crypt.jwtSign opts.alg must be a string\n" +
		"ValueError http.requestWithOptions blockPrivateNetworks must be a bool\n" +
		"ValueError http.get options.followRedirects must be bool\n" +
		"ValueError http.requestStream options.url must be a string\n" +
		"ValueError http.newClient options.connectTimeoutMs must be a non-negative int\n" +
		"ValueError retryStatuses must be list<int>\n" +
		"ValueError Client.requestAsync options.readTimeoutMs must be a non-negative int\n" +
		"ValueError http.newClient tls.caCerts must be a PEM string or bytes\n" +
		"ValueError http.listen tls.selfSigned must be true or a list of hosts\n" +
		"ValueError net.connectTcp tls.serverName must be string\n" +
		"ValueError smtp.send config.tls must be bool or dict\n" +
		"RuntimeError http.requestWithOptions options.url is required\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
