package bytecode_test

import "testing"

func TestParityAsyncNetConnectTcpTLS(t *testing.T) {
	pki := newTestPKI(t)
	addr := tlsListen(t, pki, false, serveFakeRedis)
	src := `import io;
import net;
import async.net as anet;
let conn = await anet.connectTcp("` + addr + `", {"timeoutMs": 2000, "tls": {"caCerts": ` + geblangString(pki.caPEM) + `, "serverName": "localhost"}});
net.write(conn, "*1\r\n$4\r\nPING\r\n");
net.setDeadline(conn, 2000);
io.println((net.read(conn, 64) as bytes).toString().trim());
net.close(conn);
try {
    await anet.connectTcp("` + addr + `", {"tls": true});
} catch (TlsError e) {
    io.println("untrusted: TlsError");
}
try {
    await anet.connectTcp("` + addr + `", {"tls": 1});
} catch (Error e) {
    io.println(e.message.contains("tls must be bool or dict"));
}
let plain = await anet.connectTcp("` + addr + `");
net.close(plain);
io.println("plain ok");
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if want := "+PONG\nuntrusted: TlsError\ntrue\nplain ok\n"; ev != want {
		t.Fatalf("got %q\nwant %q", ev, want)
	}
}
