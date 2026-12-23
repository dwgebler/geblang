package bytecode_test

import "testing"

func TestParityArgumentTypeErrors_CryptHTTPMessagingTelemetryAreValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
import http;
import websocket;
import web;
import metrics;
import trace;
import db;
import kafka;
func show(string tag, func(): any f): void {
    try {
        f();
        io.println(tag + " accepted");
    } catch (Error e) {
        io.println("${tag} ${typeof(e)}: ${e.message}");
    }
}
any bad = 5;
show("rsa", func(): any { return crypt.generateRsaKey("x" as any); });
show("selfsigned", func(): any { return crypt.generateSelfSignedCert(bad); });
show("csr", func(): any { return crypt.generateCsr(bad); });
show("sign", func(): any { return crypt.signCertificate(bad); });
show("argon", func(): any { return crypt.argon2idHash("p", bad); });
show("pwhash", func(): any { return crypt.passwordHash("p", bad); });
show("jwk", func(): any { return crypt.jwk("k", bad); });
show("get", func(): any { return http.get(bad); });
show("post", func(): any { return http.post(bad, "b"); });
show("request-method", func(): any { return http.request(bad, "http://x", ""); });
show("request-body", func(): any { return http.request("POST", "http://127.0.0.1:9", bad); });
show("ws-url", func(): any { return websocket.connect(bad); });
show("ws-key", func(): any { return websocket.connect("ws://127.0.0.1:9", {}, {"maxMesageBytes": 1}); });
show("build", func(): any { return http.build(bad); });
let c = http.newClient();
show("client.get", func(): any { return c.get(bad); });
show("client.setBaseUrl", func(): any { return c.setBaseUrl(bad); });
show("client.setDefaultHeader", func(): any { return c.setDefaultHeader("a", bad); });
show("client.attachCookieJar", func(): any { return c.attachCookieJar(bad); });
show("builder.header", func(): any { return http.build("http://x").header("a", bad); });
let h = http.Headers({});
show("headers.get", func(): any { return h.get(bad); });
show("headers.set", func(): any { return h.set("a", bad); });
let app = web.new();
show("web.route", func(): any { return web.route(app, bad, "/", func(dict<string, any> r): any { return ""; }); });
show("web.handle", func(): any { return web.handle(app, bad); });
show("counter", func(): any { return metrics.counter("c", bad); });
show("trace", func(): any { return trace.start("s", {}, bad); });
show("dbconf", func(): any { return db.configure(db.open("sqlite", ":memory:"), bad); });
show("kafka", func(): any { return kafka.writer(bad); });
`
	want := `rsa ValueError: crypt.generateRsaKey expects an integer argument
selfsigned ValueError: crypt.generateSelfSignedCert options must be dict
csr ValueError: crypt.generateCsr options must be dict
sign ValueError: crypt.signCertificate options must be dict
argon ValueError: crypt.argon2idHash options must be dict
pwhash ValueError: crypt.passwordHash opts must be dict
jwk ValueError: crypt.jwk opts must be a dict
get ValueError: http.get URL must be string
post ValueError: http.post URL must be string
request-method ValueError: http.request method must be string
request-body ValueError: http.request body must be string, bytes, or IOStream (got int)
ws-url ValueError: websocket.connect URL must be string
ws-key ValueError: websocket.connect: unknown option "maxMesageBytes"
build ValueError: http.build url must be string
client.get ValueError: Client.get url must be string
client.setBaseUrl ValueError: Client.setBaseUrl argument must be string
client.setDefaultHeader ValueError: Client.setDefaultHeader value must be string
client.attachCookieJar ValueError: Client.attachCookieJar argument must be a CookieJar instance
builder.header ValueError: Builder.header value must be string
headers.get ValueError: http.Headers.get name must be string
headers.set ValueError: http.Headers.set value must be string
web.route ValueError: web.route method must be string
web.handle ValueError: web.handle request must be dict
counter ValueError: metrics.counter opts must be dict
trace ValueError: trace.start opts must be dict
dbconf ValueError: db.configure options must be dict
kafka ValueError: kafka.writer: opts must be dict
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
