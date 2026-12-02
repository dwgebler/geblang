package bytecode_test

import "testing"

// sockets.serve could not pass pool options to net.serve, and accepted sockets had no idle deadline.
func TestParitySocketsServeOptionsAndIdleTimeout(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import sockets;
import async.channel as ch;
let results = ch.Channel<string>(1);
let idle = sockets.serve("127.0.0.1", 0, func(sockets.Socket conn): void {
    try { conn.readLine(); results.send("read returned"); }
    catch (TimeoutError e) { results.send("TimeoutError"); }
}, {"idleTimeoutMs": 200});
let silent = sockets.dial("127.0.0.1", idle.localAddr().split(":")[1] as int);
io.println(results.recv());
silent.close();
idle.close();

let release = ch.Channel<bool>(1);
let busy = sockets.serve("127.0.0.1", 0, func(sockets.Socket conn): void {
    conn.writeln("busy");
    release.recv();
}, {"maxConcurrent": 1, "queueSize": 0, "onOverload": "reject"});
int port = busy.localAddr().split(":")[1] as int;
let first = sockets.dial("127.0.0.1", port);
io.println(first.readLine());
let second = sockets.dial("127.0.0.1", port);
io.println("rejected: [${second.readAll()}]");
second.close();
release.send(true);
first.close();
busy.close();
`)
	want := "TimeoutError\nbusy\nrejected: []\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
