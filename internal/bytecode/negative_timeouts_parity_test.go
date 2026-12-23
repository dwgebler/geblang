package bytecode_test

import (
	"testing"

	"geblang/internal/native"
)

func TestParityNegativeTimeouts_RaiseValueError(t *testing.T) {
	// Arrange
	native.SetBrowserEnabled(true)
	defer native.SetBrowserEnabled(false)
	source := `import io;
import net;
import ssh;
import process;
import ext;
import pcre;
import db;
import trace;
import http;
import browser;
import kafka;
import watch;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
let listener = net.listenTcp("127.0.0.1:0");
let conn = net.connectTcp(net.localAddr(listener));
show(func(): any { return net.setDeadline(conn, -1); });
net.close(conn);
net.close(listener);
show(func(): any { return ssh.connect("u@127.0.0.1", {"port": 9, "password": "x", "insecureSkipHostKey": true, "timeoutMs": -1}); });
show(func(): any { return process.run("true", [], {"timeoutMs": -1}); });
show(func(): any { return ext.callWithOptions(null, "f", {"timeoutMs": -1}); });
show(func(): any { return ext.callWithOptions(null, "f", {"maxResponseBytes": -1}); });
show(func(): any { return pcre.compile("a", "", {"timeoutMs": -1}); });
let d = db.connect("sqlite::memory:");
show(func(): any { return d.queryWithTimeout(-1, "select 1"); });
show(func(): any { return d.configure({"connMaxLifetimeMs": -1}); });
show(func(): any { return db.connect("sqlite::memory:?connMaxIdleTimeMs=-5"); });
show(func(): any { return trace.exportOtlp("http://127.0.0.1:9/", {"timeoutMs": -1}); });
show(func(): any { return browser.launch({"timeoutMs": -1}); });
let reader = kafka.reader({"brokers": ["127.0.0.1:1"], "topic": "t", "groupId": "g"});
show(func(): any { return kafka.read(reader, -1); });
kafka.close(reader);
show(func(): any { return watch.wait(".", -1); });
let server = http.listen("127.0.0.1:0", func(http.Request r): http.Response { return http.response("ok"); });
show(func(): any { return http.shutdown(server, -1); });
http.close(server);
`
	want := `net.setDeadline timeout milliseconds must be >= 0
ssh.connect options.timeoutMs must be a non-negative int
process.run options.timeoutMs must be >= 0
ext.callWithOptions: timeoutMs must be non-negative
ext.callWithOptions: maxResponseBytes must be non-negative
pcre.compile: options.timeoutMs must be a non-negative int
timeoutMs must be a positive integer within duration range
db.Connection.configure connMaxLifetimeMs out of range
db.Connection connMaxIdleTimeMs out of range
trace.exportOtlp opts.timeoutMs must be a non-negative int
browser.launch: timeoutMs must be a non-negative int
kafka.read: timeoutMs must be a non-negative int
watch.wait timeoutMs must be >= 0 and intervalMs must be > 0
http.shutdown timeoutMs must be non-negative
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
