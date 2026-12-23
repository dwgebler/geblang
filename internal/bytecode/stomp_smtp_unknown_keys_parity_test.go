package bytecode_test

import "testing"

func TestParityStompSmtp_RejectUnknownOptionKeys(t *testing.T) {
	// Arrange
	source := `import io;
import messaging;
import smtp;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    } catch (Error e) {
        io.println("dialled");
    }
}
dict<string, any> base = {"driver": "stomp", "host": "127.0.0.1", "port": 9, "destination": "/queue/q"};
dict<string, any> bad = base.copy();
bad["timeout"] = 5;
show(func(): any { return messaging.connect(bad); });
show(func(): any { return messaging.topic(bad); });
dict<string, any> good = base.copy();
good["timeoutMs"] = 200;
good["maxFrameBytes"] = 1024;
good["tls"] = false;
show(func(): any { return messaging.connect(good); });
dict<string, any> msg = {"to": ["a@example.com"], "from": "b@example.com", "text": "hi"};
show(func(): any { return smtp.send({"host": "127.0.0.1", "port": 9, "user": "x"}, msg); });
show(func(): any { return smtp.send({"host": "127.0.0.1", "port": 9, "startTLS": false, "requireTLS": false, "timeoutMs": 200}, msg); });
show(func(): any { return smtp.message({"to": ["a@example.com"], "text": "hi", "body": "x"}); });
show(func(): any { return smtp.message({"to": ["a@example.com"], "attachments": [{"filename": "a", "content": "x", "mime": "t"}]}); });
show(func(): any { return smtp.message({7: "x"}); });
show(func(): any { return smtp.message({"to": ["a@example.com"], "text": "hi", "attachments": [{"filename": "a", "content": "x", "contentID": "c"}]}); });
`
	want := `messaging.stomp: unknown option "timeout"
messaging.stomp: unknown option "timeout"
dialled
smtp.send config: unknown option "user"
dialled
smtp.message message: unknown option "body"
smtp.message attachment: unknown option "mime"
smtp.message message: unknown option 7
accepted
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
