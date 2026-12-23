package bytecode_test

import "testing"

func TestParityNetAndSmtpConfigErrors_RaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import net;
import smtp;
import sockets;
import redis;
import messaging.stomp as stomp;
func show(func f): void {
    try { f(); io.println("accepted"); } catch (ValueError e) { io.println("ValueError ${e.message}"); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
dict<string, any> msg = {"from": "a@example.com", "to": "b@example.com", "subject": "s", "text": "t"};
any notDict = 5;
show(func(): void { net.connectTcp("127.0.0.1:9", notDict); });
show(func(): void { net.connectTcp("127.0.0.1:9", {"timeoutMs": "5"}); });
show(func(): void { net.dial("127.0.0.1", 9, {"timeoutMs": -1}); });
show(func(): void { sockets.dial("127.0.0.1", 9, {"timeoutMs": "x"}); });
show(func(): void { redis.connect("127.0.0.1:9", {"timeoutMs": "x"}); });
show(func(): void { stomp.connect({"host": "h\n", "port": 9, "destination": "/q"}); });
show(func(): void { smtp.send(notDict, msg); });
show(func(): void { smtp.send({"host": 5}, msg); });
show(func(): void { smtp.send({"host": "h", "port": "25"}, msg); });
show(func(): void { smtp.send({"host": "h", "timeoutMs": -1}, msg); });
show(func(): void { smtp.send({"host": "h", "requireTLS": "no"}, msg); });
show(func(): void { smtp.send({"host": "h", "tls": "yes"}, msg); });
show(func(): void { smtp.send({}, msg); });
show(func(): void { stomp.connect({"port": 9, "destination": "/q"}); });
`
	want := "ValueError net.connectTcp options must be a dict\n" +
		"ValueError net.connectTcp options.timeoutMs must be a non-negative int\n" +
		"ValueError net.dial options.timeoutMs must be a non-negative int\n" +
		"ValueError sockets.dial options.timeoutMs must be a non-negative int\n" +
		"ValueError redis: timeoutMs must be a non-negative int\n" +
		"ValueError messaging.stomp: opts.host must not contain CR, LF or NUL\n" +
		"ValueError smtp.send config must be dict\n" +
		"ValueError smtp.send config.host must be a string\n" +
		"ValueError smtp.send config.port must be int\n" +
		"ValueError smtp.send config.timeoutMs must be a non-negative int\n" +
		"ValueError smtp.send config.requireTLS must be bool\n" +
		"ValueError smtp.send config.tls must be bool or dict\n" +
		"RuntimeError smtp.send config.host is required\n" +
		"RuntimeError messaging.stomp: opts.host is required\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
