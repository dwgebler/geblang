package bytecode_test

import "testing"

func TestParityIPSetCountsDroppedConnections(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import net;

func send(string addr, string request): int {
    let c = net.connectTcp(addr);
    net.setDeadline(c, 5000);
    int got = 0;
    try {
        net.write(c, request as bytes);
        got = net.read(c, 4).length();
    } catch (IOError e) {}
    net.close(c);
    return got;
}
func ok(dict<string, any> r): dict<string, any> { return {"status": 200, "body": "ok"}; }
string plain = "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\n\r\n";

let set = net.ipSet();
let srv = http.listen("127.0.0.1:0", ok, {"ipBlocklist": set, "trustedProxies": ["127.0.0.1/32"]});
string addr = http.serverAddr(srv);
io.println("allowed: ${send(addr, plain)} dropped ${set.dropped()}");
set.contains("127.0.0.1");
set.add("198.51.100.7");
io.println("forwarded: ${send(addr, "GET / HTTP/1.1\r\nHost: a\r\nX-Forwarded-For: 198.51.100.7\r\n\r\n")} dropped ${set.dropped()}");
set.add("127.0.0.1");
io.println("connect: ${send(addr, "")} dropped ${set.dropped()}");
set.clear();
io.println("after clear: ${send(addr, plain)} dropped ${set.dropped()}");
http.close(srv);

let tcpSet = net.ipSet(["127.0.0.1"]);
let tsrv = net.serve("127.0.0.1", 0, func(dict<string, any> sock): void {}, {"ipBlocklist": tcpSet});
send(tsrv["localAddr"] as string, "");
io.println("net.serve: ${tcpSet.dropped()} other set ${set.dropped()}");
net.closeListener(tsrv["handle"]);
`)
	want := "allowed: 4 dropped 0\nforwarded: 0 dropped 1\nconnect: 0 dropped 2\nafter clear: 4 dropped 2\nnet.serve: 1 other set 2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
