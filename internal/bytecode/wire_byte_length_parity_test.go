package bytecode_test

import "testing"

func TestParityWireProtocolsFrameByByteLength(t *testing.T) {
	// Arrange
	source := `import io;
import net;
import async;
import bytes;
import redis;
import messaging;

func show(string raw): string {
    return raw.replace("\r", "\\r").replace("\n", "\\n").replace("\u{0}", "\\0");
}

let redisListener = net.listenTcp("127.0.0.1:0");
let redisServer = async.run(func(): void {
    let conn = net.accept(redisListener);
    net.setDeadline(conn, 5000);
    let raw = net.read(conn, 65536) as bytes;
    net.write(conn, "$" + (raw.length() as string) + "\r\n");
    net.write(conn, raw);
    net.write(conn, "\r\n");
    while (!(net.read(conn, 65536) as bytes).isEmpty()) { }
    net.close(conn);
    net.close(redisListener);
});
let r = redis.connect(net.localAddr(redisListener) as string);
io.println(show(r.get("café") as string));
r.close();
await redisServer;

let stompListener = net.listenTcp("127.0.0.1:0");
let stompServer = async.run(func(): string {
    let conn = net.accept(stompListener);
    net.setDeadline(conn, 5000);
    string seen = "";
    while (!seen.contains("CONNECT")) { seen = seen + bytes.toString(net.read(conn, 65536) as bytes); }
    net.write(conn, "CONNECTED\nversion:1.2\n\n\u{0}");
    string sent = "";
    while (!sent.contains("SEND") || !sent.endsWith("\u{0}")) { sent = sent + bytes.toString(net.read(conn, 65536) as bytes); }
    net.close(conn);
    net.close(stompListener);
    return sent.substring(sent.indexOf("SEND"), sent.length());
});
let q = messaging.connect({"driver": "stomp", "host": "127.0.0.1", "port": (net.localAddr(stompListener) as string).split(":")[1].toInt(), "destination": "/queue/q"});
q.publishWithId("é✓", "m-1");
io.println(show(await stompServer));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "*2\\r\\n$3\\r\\nGET\\r\\n$5\\r\\ncafé\\r\\n\n" +
		"SEND\\ndestination:/queue/q\\ncontent-type:text/plain\\ncontent-length:5\\ngeblang-message-id:m-1\\n\\né✓\\0\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
