package bytecode_test

import (
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
)

// The compiler treats these catalogued handle results as proven, so each needs evidence that it returns its kind or throws.
var reviewedHandleResults = map[string]string{
	"amqp.channel":      "returns native.AMQPChannelHandle or an error (eval_messaging.go amqpChannel)",
	"amqp.dial":         "returns native.AMQPConnectionHandle or an error (eval_messaging.go amqpDial)",
	"db.begin":          "probed",
	"db.open":           "probed",
	"db.prepare":        "probed",
	"ext.connect":       "returns registerExtHandle (native.ExtensionHandle) or an error (ext.go extConnect)",
	"ext.load":          "returns registerExtHandle (native.ExtensionHandle) or an error (ext.go extLoad)",
	"http.listen":       "probed",
	"io.open":           "probed",
	"kafka.reader":      "returns native.KafkaReaderHandle or an error (eval_messaging.go kafkaReader)",
	"kafka.writer":      "returns native.KafkaWriterHandle or an error (eval_messaging.go kafkaWriter)",
	"net.accept":        "probed",
	"net.connectTcp":    "probed",
	"net.dialUdp":       "probed",
	"net.listenTcp":     "probed",
	"net.listenUdp":     "probed",
	"trace.start":       "probed",
	"watch.start":       "probed",
	"web.new":           "probed",
	"websocket.connect": "returns storeWebSocket (native.WebSocketHandle) or an error (eval_http_client.go websocketConnect)",
}

func catalogHandleResults() map[string]string {
	out := map[string]string{}
	for _, module := range native.NativeModuleList() {
		doc, ok := native.StdlibModuleDoc(module)
		if !ok {
			continue
		}
		for name, fn := range doc.Functions {
			class := strings.TrimPrefix(strings.TrimSpace(fn.Result), module+".")
			if kind, ok := native.HandleKindNamed(class); ok && kind.Module == module && doc.Classes[class] != "" {
				out[module+"."+name] = class
			}
		}
	}
	return out
}

func TestHandleResultCatalog_EveryHandleResult_IsReviewed(t *testing.T) {
	// Arrange
	results := catalogHandleResults()

	// Act
	var unreviewed, stale []string
	for name := range results {
		if _, ok := reviewedHandleResults[name]; !ok {
			unreviewed = append(unreviewed, name)
		}
	}
	for name := range reviewedHandleResults {
		if _, ok := results[name]; !ok {
			stale = append(stale, name)
		}
	}
	sort.Strings(unreviewed)
	sort.Strings(stale)

	// Assert
	if len(unreviewed) > 0 {
		t.Fatalf("catalogued handle results without evidence they return that handle or throw: %v", unreviewed)
	}
	if len(stale) > 0 {
		t.Fatalf("reviewed handle results no longer catalogued as handles: %v", stale)
	}
}

func TestParityHandleResultCatalog_ProbedNatives_ReturnDeclaredKind(t *testing.T) {
	// Arrange
	source := `import io;
import net;
import http;
import db;
import trace;
import watch;
import web;

func show(string label, any v): void {
    io.println("${label} ${typeof(v)}");
}
let file = io.open(io.tempFile("hr"), "r");
show("io.open", file);
let listener = net.listenTcp("127.0.0.1:0");
show("net.listenTcp", listener);
let client = net.connectTcp(net.localAddr(listener));
show("net.connectTcp", client);
let accepted = net.accept(listener);
show("net.accept", accepted);
let udp = net.listenUdp("127.0.0.1:0");
show("net.listenUdp", udp);
let udpOut = net.dialUdp(net.localAddr(udp));
show("net.dialUdp", udpOut);
let server = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> { return {"status": 200, "body": ""}; });
show("http.listen", server);
let conn = db.open("sqlite", ":memory:");
show("db.open", conn);
show("db.prepare", db.prepare(conn, "select 1"));
show("db.begin", db.begin(conn));
show("trace.start", trace.start("probe"));
let watcher = watch.start(io.tempDir(), func(dict<string, any> e): void { });
show("watch.start", watcher);
show("web.new", web.new());
watch.stop(watcher);
http.shutdown(server);
for (handle in [client, accepted, udp, udpOut, listener]) {
    net.close(handle);
}
io.close(file);
`
	results := catalogHandleResults()

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(ev), "\n") {
		name, kind, _ := strings.Cut(line, " ")
		got[name] = kind
	}
	for name, evidence := range reviewedHandleResults {
		if evidence != "probed" {
			continue
		}
		if got[name] != results[name] {
			t.Fatalf("%s returned %q, catalogue declares %q", name, got[name], results[name])
		}
	}
}
