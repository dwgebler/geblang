package bytecode_test

import (
	"testing"

	"geblang/internal/native"
)

const continuationProgram = `import async; import async.channel as channel; import http; import io; import net; import reflect; import sys; import websocket;
let events = channel.Channel(50);
class R {
    string n; bool open = true;
    func R(string n) { this.n = n; }
    func ~R() { this.open = false; events.send("closed ${this.n}"); }
    func write(any s): void { let c = R("in " + this.n); http.streamWrite(s, "${this.n} ${this.open}"); }
    func over(any s): void { this.write(s); }
    func over(int s): void { }
}
class Kid extends R { func Kid(string n) { parent(n); } }
func show(int count): void { for (i in 0..<count) { io.println(events.recv()); } }
func drain(): void { await async.sleep(50); while (true) { let got = events.tryRecv(); if (got == null) { return; } io.println(got); } }
func get(any v, string p): string { return http.get("http://" + http.serverAddr(v) + p).text(); }
`

func TestObjectLifetime_IsolatedEntries_EachOwnItsObjects(t *testing.T) {
	programs := map[string]string{
		"http.serve": `let v = http.listen("127.0.0.1:0", func(http.Request q): any { return http.response("x"); });
let addr = http.serverAddr(v);
http.close(v);
async.run(func(): void { http.serve(addr, func(http.Request q): any { let o = R("made"); return http.response("ok"); }); });
for (i in 0..<100) { try { http.get("http://" + addr + "/"); break; } catch (Error e) { await async.sleep(20); } }
`,
		"http.listen": `let v = http.listen("127.0.0.1:0", func(http.Request q): any { let o = R("made"); return http.response("ok"); });
get(v, "/");
`,
		"net.serve": `let served = net.serve("127.0.0.1", 0, func(any c): void { let o = R("made"); });
let c = net.connectTcp(served["localAddr"] as string);
`,
		"sys.onSignal": `sys.onSignal("SIGUSR2", func(string s): void { let o = R("made"); });
sys.raise("SIGUSR2");
`,
	}
	for _, entry := range native.IsolatedEntries {
		name := entry.Module + "." + entry.Function
		t.Run(name, func(t *testing.T) {
			body, ok := programs[name]
			if !ok {
				t.Fatalf("no program covers the server entry %s", name)
			}
			want := "closed made\nend\n"

			ev, vm := parityModuleOutputs(t, nil, continuationProgram+body+"show(1);\nio.println(\"end\");\n")

			if ev != want {
				t.Fatalf("evaluator: got %q, want %q", ev, want)
			}
			if vm != want {
				t.Fatalf("vm: got %q, want %q", vm, want)
			}
		})
	}
}

func TestObjectLifetime_HandlersObjects_EndOnceAfterTheReturnedCallback(t *testing.T) {
	source := continuationProgram + `
func handle(http.Request q): any {
    let own = Kid("own");
    if (q.path == "/dict") { return { "stream": (any s) => { http.streamWrite(s, "${own.open}"); } }; }
    if (q.path == "/method") { return http.stream(own.write); }
    if (q.path == "/overload") { return http.stream(own.over); }
    if (q.path == "/reflect") { return http.stream(reflect.method(own, "write")); }
    if (q.path == "/task") { return http.stream(async (any s) => { await async.sleep(5); http.streamWrite(s, "${own.open}"); }); }
    if (q.path == "/throw") { return http.stream((any s) => { http.streamWrite(s, "${own.open}"); throw ValueError("x"); }); }
    if (q.path == "/async") { return (async func(): any { let inner = R("inner"); return http.stream((any s) => { http.streamWrite(s, "${inner.open} ${own.open}"); }); })(); }
    if (q.path == "/ws") { return websocket.upgrade((any c) => { websocket.sendText(c, "${own.open}"); }); }
    return http.stream((any s) => { http.streamWrite(s, "${own.open}"); });
}
let v = http.listen("127.0.0.1:0", handle);
for (p in ["/plain", "/plain", "/dict", "/method", "/overload", "/reflect", "/task", "/throw", "/async"]) {
    io.println(p + " " + get(v, p));
    drain();
}
let c = websocket.connect("ws://" + http.serverAddr(v) + "/ws");
io.println(websocket.readText(c));
websocket.close(c);
show(1);
drain();
http.close(v);
io.println("end");
`
	want := "/plain true\nclosed own\n/plain true\nclosed own\n/dict true\nclosed own\n" +
		"/method own true\nclosed in own\nclosed own\n/overload own true\nclosed in own\nclosed own\n/reflect own true\nclosed in own\nclosed own\n" +
		"/task true\nclosed own\n/throw true\nclosed own\n/async true true\nclosed inner\nclosed own\n" +
		"true\nclosed own\nend\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_StreamRefusedAtCapacity_StillEndsTheRequest(t *testing.T) {
	source := continuationProgram + `
let gate = channel.Channel(1);
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    let own = R(q.path);
    return http.stream((any s) => { http.streamWrite(s, "${own.open}"); events.send("streaming"); gate.recv(); });
}, {"maxStreams": 1});
let first = async.run(func(): string { return get(v, "/a"); });
show(1);
io.println(http.get("http://" + http.serverAddr(v) + "/b").status);
show(1);
gate.send(true);
io.println(await first);
show(1);
http.close(v);
`
	want := "streaming\n503\nclosed /b\ntrue\nclosed /a\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_GeneratorConsumedInAStreamCallback_EndsWithTheRequest(t *testing.T) {
	modules := map[string]string{"rows.gb": `module rows;
export func each(any make): generator<any> { for (i in 1..3) { yield make("row${i}"); } }
`}
	source := continuationProgram + `import rows;
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    let source = rows.each((string n) => R(n));
    if (q.path == "/started") { source.next(); }
    return http.stream((any s) => { for (r in source) { http.streamWrite(s, "${r.n} ${r.open} "); } });
});
for (p in ["/fresh", "/started"]) { io.println(get(v, p)); show(3); }
drain();
http.close(v);
`
	want := "row1 true row2 true row3 true \nclosed row3\nclosed row2\nclosed row1\n" +
		"row2 true row3 true \nclosed row3\nclosed row2\nclosed row1\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_GeneratorThatOutlivesItsRequest_LeavesItsObjectsToTheProgram(t *testing.T) {
	source := `import async.channel as channel; import http; import io;
let kept = channel.Channel(1);
class R { string n; func R(string n) { this.n = n; } func ~R() { io.println("closed ${this.n}"); } }
func rows(): generator<R> { for (i in 1..3) { yield R("row${i}"); } }
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    let source = rows();
    source.next();
    kept.send(source);
    return http.response("ok");
});
http.get("http://" + http.serverAddr(v) + "/").text();
for (r in kept.recv() as generator<R>) { io.println(r.n); }
http.close(v);
io.println("end");
`
	want := "closed row1\nrow2\nrow3\nend\nclosed row3\nclosed row2\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_SysExitInARequestsDestructor_KeepsTheResponse(t *testing.T) {
	source := continuationProgram + `
class Exiter { func ~Exiter() { events.send("exiting"); sys.exit(3); } }
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    let first = R("own");
    let e = Exiter();
    if (q.path == "/stream") { return http.stream((any s) => { http.streamWrite(s, "streamed"); }); }
    return http.response("finished");
});
for (p in ["/", "/stream", "/"]) {
    let r = http.get("http://" + http.serverAddr(v) + p);
    io.println("${r.status} ${r.text()}");
    show(2);
}
http.close(v);
io.println("end");
`
	want := "200 finished\nexiting\nclosed own\n200 streamed\nexiting\nclosed own\n200 finished\nexiting\nclosed own\nend\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
