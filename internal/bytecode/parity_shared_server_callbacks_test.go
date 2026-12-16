package bytecode_test

import "testing"

func TestParitySharedServerCallbacksKeepProgramState(t *testing.T) {
	prog := `
import crypt;
import http;
import io;
import sys;
import websocket;

class Tally {
    list<string> seen = [];
}

let tally = Tally();
func streaming(dict<string, any> req): dict<string, any> {
    return http.stream(func(http.StreamHandle handle): void {
        tally.seen.push("stream");
        http.streamWrite(handle, "ok");
        http.streamClose(handle);
    });
}
func socket(dict<string, any> req): dict<string, any> {
    return websocket.upgrade(func(any conn): void {
        tally.seen.push("socket");
        websocket.sendText(conn, "hi");
    });
}
for (shared in [true, false]) {
    let s1 = http.listen("127.0.0.1:0", streaming, {"shareHandler": shared});
    let body = http.get("http://" + http.serverAddr(s1) + "/").text();
    http.close(s1);
    let s2 = http.listen("127.0.0.1:0", socket, {"shareHandler": shared});
    let conn = websocket.connect("ws://" + http.serverAddr(s2) + "/", {});
    let reply = websocket.readText(conn);
    websocket.close(conn);
    http.close(s2);
    io.println("${shared} ${body} ${reply} ${tally.seen}");
}
let caBundle = crypt.generateSelfSignedCert({"subject": {"commonName": "CA"}, "key": crypt.generateEcKey("P-256")});
let s3 = http.listen("127.0.0.1:0", streaming, {
    "tls": {"selfSigned": true, "clientCa": caBundle["cert"], "clientAuth": "require"},
    "onError": func(string msg): void { tally.seen.push("error"); },
});
try {
    http.newClient({"tls": {"verify": false}}).get("https://" + http.serverAddr(s3) + "/");
} catch (Error e) {}
for (int i = 0; i < 200 && !tally.seen.contains("error"); i += 1) {
    sys.sleep(10);
}
http.close(s3);
io.println(tally.seen.contains("error"));
`
	want := "true ok hi [\"stream\", \"socket\"]\nfalse ok hi [\"stream\", \"socket\"]\ntrue\n"
	ev, vm := parityOutputsStdlib(t, prog)
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nVM=%q\nwant %q", ev, vm, want)
	}
}
