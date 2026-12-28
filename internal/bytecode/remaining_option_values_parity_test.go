package bytecode_test

import "testing"

func TestParityOptionValues_RemainingWrongValuesRaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import messaging;
import crypt;
import http;
import net;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println("ValueError " + e.message);
    } catch (Error e) {
        io.println("${typeof(e)}");
    }
}
func stomp(string key, any value): dict<string, any> {
    dict<string, any> opts = {"driver": "stomp", "host": "127.0.0.1", "port": 9, "destination": "/queue/q", "timeoutMs": 200};
    opts[key] = value;
    return opts;
}
show(func(): any { return messaging.connect(stomp("port", true)); });
show(func(): any { return messaging.connect(stomp("port", 70000)); });
show(func(): any { return messaging.connect(stomp("port", 0)); });
show(func(): any { return messaging.connect(stomp("host", 1)); });
show(func(): any { return messaging.connect(stomp("login", 5)); });
show(func(): any { return messaging.connect(stomp("passcode", false)); });
show(func(): any { return messaging.connect(stomp("ackMode", "client_individual")); });
show(func(): any { return messaging.topic(stomp("destination", 3)); });
show(func(): any { return messaging.connect({"driver": "stomp", "port": 9, "destination": "/q"}); });
show(func(): any { return crypt.generateSelfSignedCert({"keyType": "dsa"}); });
show(func(): any { return crypt.generateSelfSignedCert({"notBefore": "yesterday"}); });
show(func(): any { return crypt.generateSelfSignedCert({"notBefore": "2999-01-01T00:00:00Z"}); });
show(func(): any { return crypt.jwtSign({"a": 1}, "secret", {"alg": "hs256"}); });
show(func(): any { return crypt.jwtSign({"a": 1}, "secret", {"alg": "HS1024"}); });
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 3}); });
show(func(): any { return crypt.bcryptHash("pw", 3); });
show(func(): any { return http.newClient({"tls": {"caCertsOnly": true}}); });
show(func(): any { return net.connectTcp("127.0.0.1:9", {"tls": {"caCertsOnly": true}}); });
show(func(): any { return http.newClient({"tls": {"caCertsOnly": false}}); });
io.println(crypt.jwtSign({"a": 1}, "secret", {"alg": "HS384"}).split(".").length());
io.println(crypt.bcryptHash("pw", 4).startsWith("$2a$04$"));
`
	want := "ValueError messaging.stomp: opts.port must be an int from 1 to 65535\n" +
		"ValueError messaging.stomp: opts.port must be an int from 1 to 65535\n" +
		"ValueError messaging.stomp: opts.port must be an int from 1 to 65535\n" +
		"ValueError messaging.stomp: opts.host must be a string\n" +
		"ValueError messaging.stomp: opts.login must be a string\n" +
		"ValueError messaging.stomp: opts.passcode must be a string\n" +
		"ValueError messaging.stomp: opts.ackMode must be \"auto\", \"client\" or \"client-individual\"\n" +
		"ValueError messaging.stomp: opts.destination must be a string\n" +
		"RuntimeError\n" +
		"ValueError crypt.generateSelfSignedCert unsupported keyType \"dsa\"; use RSA2048, RSA4096, EC-P256, EC-P384, EC-P521, or Ed25519\n" +
		"ValueError crypt.generateSelfSignedCert notBefore must be an RFC 3339 time such as 2026-01-02T15:04:05Z, got \"yesterday\"\n" +
		"ValueError crypt.generateSelfSignedCert notBefore must be before the end of the validity period\n" +
		"ValueError crypt.jwtSign opts.alg \"hs256\" is not supported; use HS256, HS384, HS512, RS256, RS384, RS512, PS256, PS384, PS512, ES256, ES384, ES512 or EdDSA, spelled exactly\n" +
		"ValueError crypt.jwtSign opts.alg \"HS1024\" is not supported; use HS256, HS384, HS512, RS256, RS384, RS512, PS256, PS384, PS512, ES256, ES384, ES512 or EdDSA, spelled exactly\n" +
		"ValueError crypt.passwordHash: bcrypt cost must be at least 4\n" +
		"ValueError crypt.bcryptHash: bcrypt cost must be at least 4\n" +
		"ValueError http.newClient tls.caCertsOnly needs tls.caCerts\n" +
		"ValueError net.connectTcp tls.caCertsOnly needs tls.caCerts\n" +
		"accepted\n" +
		"3\n" +
		"true\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
