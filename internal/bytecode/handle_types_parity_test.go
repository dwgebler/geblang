package bytecode_test

import "testing"

func TestParityHandles_EachKind_HasItsOwnOpaqueType(t *testing.T) {
	// Arrange
	source := `import io;
import db;
import http;
import web;
import net;
import sys;
import trace;
import watch;
import websocket;
import async;
import async.channel as ch;

func show(string label, any value, bool matches): void {
    io.println("${label}: ${typeof(value)} ${matches} ${value instanceof int}");
}

string path = io.tempFile("handle");
let file = io.open(path, "r");
show("io.open", file, file instanceof io.FileHandle);
io.close(file);

let conn = db.open("sqlite", ":memory:");
show("db.open", conn, conn instanceof db.ConnectionHandle);
let tx = db.begin(conn);
show("db.begin", tx, tx instanceof db.TransactionHandle);
db.rollback(tx);
let stmt = db.prepare(conn, "select 1");
show("db.prepare", stmt, stmt instanceof db.StatementHandle);
db.stmtClose(stmt);
db.close(conn);

let app = web.new();
show("web.new", app, app instanceof web.AppHandle);

let seenStream = ch.Channel<any>(1);
let seenSocket = ch.Channel<any>(1);
let server = http.listen("127.0.0.1:0", func(dict<string, any> req): any {
    if (req["path"] == "/ws") {
        return websocket.upgrade(func(any ws): void {
            seenSocket.send(ws);
            websocket.sendText(ws, "hi");
        });
    }
    return http.stream(func(any stream): void {
        seenStream.send(stream);
        http.streamWrite(stream, "chunk");
    });
}, {"shareHandler": true});
show("http.listen", server, server instanceof http.ServerHandle);
string addr = http.serverAddr(server);
io.println(http.get("http://" + addr + "/stream").text());
any stream = seenStream.recv();
show("http.stream", stream, stream instanceof http.StreamHandle);
let ws = websocket.connect("ws://" + addr + "/ws");
show("websocket.connect", ws, ws instanceof websocket.WebSocketHandle);
io.println(websocket.readText(ws));
websocket.close(ws);
any upgraded = seenSocket.recv();
show("websocket.upgrade", upgraded, upgraded instanceof websocket.WebSocketHandle);
http.close(server);

let listener = net.listenTcp("127.0.0.1:0");
show("net.listenTcp", listener, listener instanceof net.ListenerHandle);
let accepted = async.run(func(): any { return net.accept(listener); });
let socket = net.connectTcp(net.localAddr(listener) as string);
show("net.connectTcp", socket, socket instanceof net.SocketHandle);
let peer = await accepted;
show("net.accept", peer, peer instanceof net.SocketHandle);
net.close(peer);
net.close(socket);
net.close(listener);
let udp = net.listenUdp("127.0.0.1:0");
show("net.listenUdp", udp, udp instanceof net.SocketHandle);
net.close(udp);
let served = net.serve("127.0.0.1", 0, func(dict<string, any> c): void { });
show("net.serve", served["handle"], served["handle"] instanceof net.NetServerHandle);
net.closeListener(served["handle"]);

let proc = sys.start("true");
show("sys.start", proc, proc instanceof sys.ProcessHandle);
sys.processWait(proc);

let span = trace.start("work");
show("trace.start", span, span instanceof trace.SpanHandle);
trace.end(span);

let watcher = watch.start(path, func(dict<string, any> event): void { });
show("watch.start", watcher, watcher instanceof watch.WatcherHandle);
watch.stop(watcher);
io.remove(path);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "io.open: FileHandle true false\n" +
		"db.open: ConnectionHandle true false\n" +
		"db.begin: TransactionHandle true false\n" +
		"db.prepare: StatementHandle true false\n" +
		"web.new: AppHandle true false\n" +
		"http.listen: ServerHandle true false\n" +
		"chunk\n" +
		"http.stream: StreamHandle true false\n" +
		"websocket.connect: WebSocketHandle true false\n" +
		"hi\n" +
		"websocket.upgrade: WebSocketHandle true false\n" +
		"net.listenTcp: ListenerHandle true false\n" +
		"net.connectTcp: SocketHandle true false\n" +
		"net.accept: SocketHandle true false\n" +
		"net.listenUdp: SocketHandle true false\n" +
		"net.serve: NetServerHandle true false\n" +
		"sys.start: ProcessHandle true false\n" +
		"trace.start: SpanHandle true false\n" +
		"watch.start: WatcherHandle true false\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandles_WrapperObjects_HoldOpaqueHandles(t *testing.T) {
	// Arrange
	source := `import io;
import db;
import http;
import process;
import file;
import streams;
import sockets;
import proc;

string path = io.tempFile("wrapped");
let f = file.open(path);
io.println(typeof(f.handle));
f.close();
let s = streams.open(path);
io.println(typeof(s.handle));
s.close();
io.remove(path);

let c = db.connect("sqlite", ":memory:");
io.println(typeof(c.handle));
let tx = c.begin();
io.println(typeof(tx.handle));
tx.rollback();
let stmt = c.prepare("select 1");
io.println(typeof(stmt.handle));
stmt.close();
c.close();

io.println(typeof(http.newClient().handle));
io.println(typeof(http.newCookieJar().handle));

let started = process.start("true");
io.println(typeof(started.handle));
started.wait();
let spawned = proc.spawn("true");
io.println(typeof(spawned.handle));
spawned.wait();

let listener = sockets.serve("127.0.0.1", 0, func(any socket): void { });
io.println(typeof(listener.handle));
listener.close();
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "FileHandle\nFileHandle\nConnectionHandle\nTransactionHandle\nStatementHandle\nHttpClientHandle\nCookieJarHandle\nProcessHandle\nProcessHandle\nNetServerHandle\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandles_IntsAndForeignKinds_AreTypeErrors(t *testing.T) {
	// Arrange
	source := `import io;
import db;
import http;
import web;
import net;
import sys;
import trace;
import watch;
import websocket;

func attempt(string label, callable body): void {
    try {
        body();
        io.println("${label}: accepted");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)}: ${e.message}");
    }
}

any n = "3" as int;
string path = io.tempFile("kinds");
any file = io.open(path, "r");
any conn = db.open("sqlite", ":memory:");

attempt("io.read int", func(): void { io.read(n, 1); });
attempt("io.close int", func(): void { io.close(n); });
attempt("io.seek int", func(): void { io.seek(n, 0); });
attempt("io.read db", func(): void { io.read(conn, 1); });
attempt("db.query int", func(): void { db.query(n, "select 1"); });
attempt("db.query file", func(): void { db.query(file, "select 1"); });
attempt("db.commit conn", func(): void { db.commit(conn); });
attempt("db.stmtClose conn", func(): void { db.stmtClose(conn); });
attempt("http.close int", func(): void { http.close(n); });
attempt("http.serverAddr file", func(): void { http.serverAddr(file); });
attempt("http.streamWrite int", func(): void { http.streamWrite(n, "x"); });
attempt("web.get int", func(): void { web.get(n, "/", func(any r): any { return r; }); });
attempt("net.read int", func(): void { net.read(n, 1); });
attempt("net.read file", func(): void { net.read(file, 1); });
attempt("net.accept int", func(): void { net.accept(n); });
attempt("net.close int", func(): void { net.close(n); });
attempt("net.closeListener int", func(): void { net.closeListener(n); });
attempt("sys.processWait int", func(): void { sys.processWait(n); });
attempt("trace.end int", func(): void { trace.end(n); });
attempt("watch.stop int", func(): void { watch.stop(n); });
attempt("websocket.sendText int", func(): void { websocket.sendText(n, "x"); });
attempt("websocket.close file", func(): void { websocket.close(file); });

io.close(file);
db.close(conn);
io.remove(path);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "io.read int: TypeError: io.read expects io.FileHandle, got int\n" +
		"io.close int: TypeError: io.close expects io.FileHandle, got int\n" +
		"io.seek int: TypeError: io.seek expects io.FileHandle, got int\n" +
		"io.read db: TypeError: io.read expects io.FileHandle, got ConnectionHandle\n" +
		"db.query int: TypeError: db.query expects db.ConnectionHandle, got int\n" +
		"db.query file: TypeError: db.query expects db.ConnectionHandle, got FileHandle\n" +
		"db.commit conn: TypeError: db.commit expects db.TransactionHandle, got ConnectionHandle\n" +
		"db.stmtClose conn: TypeError: db.stmtClose expects db.StatementHandle, got ConnectionHandle\n" +
		"http.close int: TypeError: http.close expects http.ServerHandle, got int\n" +
		"http.serverAddr file: TypeError: http.serverAddr expects http.ServerHandle, got FileHandle\n" +
		"http.streamWrite int: TypeError: http.streamWrite expects http.StreamHandle, got int\n" +
		"web.get int: TypeError: web.get expects web.AppHandle, got int\n" +
		"net.read int: TypeError: net.read expects net.SocketHandle, got int\n" +
		"net.read file: TypeError: net.read expects net.SocketHandle, got FileHandle\n" +
		"net.accept int: TypeError: net.accept expects net.ListenerHandle, got int\n" +
		"net.close int: TypeError: net.close expects net.SocketHandle or net.ListenerHandle, got int\n" +
		"net.closeListener int: TypeError: net.closeListener expects net.NetServerHandle, got int\n" +
		"sys.processWait int: TypeError: sys.processWait expects process.ProcessHandle, got int\n" +
		"trace.end int: TypeError: trace.end expects trace.SpanHandle, got int\n" +
		"watch.stop int: TypeError: watch.stop expects watch.WatcherHandle, got int\n" +
		"websocket.sendText int: TypeError: websocket.sendText expects websocket.WebSocketHandle, got int\n" +
		"websocket.close file: TypeError: websocket.close expects websocket.WebSocketHandle, got FileHandle\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityHandles_FileHandle_IsAStreamSource(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import csv;
import yaml;
import xml;
import cli;
import http;

class Wrapper { any handle; func Wrapper(any h) { this.handle = h; } }

dict<string, string> contents = {"json": "[1, 2]", "csv": "a,b\n1,2\n", "yaml": "a: 1\n", "xml": "<a>1</a>"};
func reader(string format, any src): any {
    if (format == "json") { return json.reader(src); }
    if (format == "csv") { return csv.reader(src); }
    if (format == "yaml") { return yaml.reader(src); }
    return xml.reader(src);
}
func attempt(string format, any src): string {
    try {
        let r = reader(format, src);
        r.close();
        return "ok";
    } catch (Error e) {
        return e.message;
    }
}
for (format in ["json", "csv", "yaml", "xml"]) {
    string path = io.tempFile(format);
    io.writeText(path, contents[format]);
    let handle = io.open(path, "r");
    io.println("${format} handle: ${attempt(format, handle)}");
    io.seek(handle, 0);
    io.println("${format} wrapped handle: ${attempt(format, Wrapper(handle))}");
    io.println("${format} wrapped int: ${attempt(format, Wrapper(3))}");
    io.close(handle);
    io.remove(path);
}

string path = io.tempFile("sink");
let out = io.open(path, "w");
io.println(json.write({"a": 1}, out));
cli.withContext({"stdout": out}, func(): void { io.println("captured"); });
io.close(out);
io.println(io.readText(path));

let input = io.open(path, "r");
cli.withContext({"stdin": input}, func(): void { io.println(io.stdinReadLine()); });
io.close(input);
try {
    cli.withContext({"stdout": 3}, func(): void { io.println("leaked"); });
} catch (Error e) {
    io.println("${typeof(e)}: ${e.message}");
}

let server = http.listen("127.0.0.1:0", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "got " + (req["body"] as string)};
});
string url = "http://" + http.serverAddr(server);
let body = io.open(path, "r");
io.println(http.post(url, body).text());
io.seek(body, 0);
io.println(http.requestWithOptions({"method": "PUT", "url": url, "body": body}).text());
io.close(body);
http.close(server);
io.remove(path);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := ""
	for _, format := range []string{"json", "csv", "yaml", "xml"} {
		want += format + " handle: ok\n" + format + " wrapped handle: ok\n" +
			format + " wrapped int: " + format + ".reader source must be string, bytes, IOBuffer, or IOStream (got Wrapper)\n"
	}
	want += "7\n{\"a\":1}captured\n\n{\"a\":1}captured\nTypeError: cli.withContext expects io.FileHandle, got int\n" +
		"got {\"a\":1}captured\n\ngot {\"a\":1}captured\n\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
