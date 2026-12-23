package bytecode_test

import "testing"

func TestParityNetSocketsRedis_RejectUnknownOptionKeys(t *testing.T) {
	// Arrange
	source := `import io;
import net;
import sockets;
import redis;
import async.net as anet;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
show(func(): any { return net.connectTcp("127.0.0.1:9", {"timeout": 5}); });
show(func(): any { return net.dial("127.0.0.1", 9, {"tsl": true}); });
show(func(): any { return sockets.dial("127.0.0.1", 9, {"timeOutMs": 1}); });
show(func(): any { return net.serve("127.0.0.1", 0, func(dict<string, any> s): void {}, {"maxConn": 1}); });
show(func(): any { return net.serve("127.0.0.1", 0, func(dict<string, any> s): void {}, {7: 1}); });
show(func(): any { return sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {}, {"idleTimeout": 1}); });
show(func(): any { return redis.connect("127.0.0.1:9", {"timeout": 5}); });
show(func(): any { return await anet.connectTcp("127.0.0.1:9", {"tlss": true}); });
let server = net.serve("127.0.0.1", 0, func(dict<string, any> s): void {}, {"maxConcurrent": 2, "queueSize": 1, "onOverload": "reject", "shareHandler": false, "ipBlocklist": null, "idleTimeoutMs": 100, "maxConnections": 5});
let port = server["localAddr"].split(":")[1] as int;
let c = net.dial("127.0.0.1", port, {"tls": false, "timeoutMs": 1000});
io.println(c["remoteAddr"] == server["localAddr"]);
net.close(c["handle"]);
net.closeListener(server["handle"]);
`
	want := `net.connectTcp: unknown option "timeout"
net.dial: unknown option "tsl"
sockets.dial: unknown option "timeOutMs"
net.serve: unknown option "maxConn"
net.serve: unknown option 7
sockets.serve: unknown option "idleTimeout"
redis.connect: unknown option "timeout"
net.connectTcp: unknown option "tlss"
true
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
