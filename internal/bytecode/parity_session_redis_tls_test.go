package bytecode_test

import "testing"

func TestParitySessionRedisDriverTLS(t *testing.T) {
	pki := newTestPKI(t)
	addr := tlsListen(t, pki, false, serveFakeRedis)
	src := `import io;
import redis;
import web.session as session;
let store = session.storeFromConfig({"driver": "redis", "address": "` + addr + `", "timeoutMs": 1500, "tls": {"caCerts": ` + geblangString(pki.caPEM) + `, "serverName": "localhost"}}) as session.RedisSessionStore;
let client = store.client as redis.Client;
io.println(client.ping());
io.println(client.timeoutMs);
client.close();
try {
    session.storeFromConfig({"driver": "redis", "address": "` + addr + `", "tls": true});
} catch (TlsError e) {
    io.println("untrusted: TlsError");
}
try {
    session.storeFromConfig({"driver": "redis", "client": session.memorySessionStore(), "tls": true});
} catch (ValueError e) {
    io.println(e.message.contains("apply only with 'address'"));
}
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if want := "true\n1500\nuntrusted: TlsError\ntrue\n"; ev != want {
		t.Fatalf("got %q\nwant %q", ev, want)
	}
}
