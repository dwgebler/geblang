package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Each program runs in its own process: a lost lock ends the process, and locking stays on once a program needs it.
const churningBox = `import async; import async.channel as ch; import http; import io; import log; import net; import web; import websocket;
class Box {
    dict<string, int> d = {}; list<any> l = [7]; set<string> s = {"a"}; any v = 7;
    func churn(int start): int {
        int bad = 0;
        for (int i = start; i < start + 6000; i++) {
            let k = "k${i % 23}"; let old = "k${(i + 9) % 23}";
            this.d[k] = i; this.d.remove(old);
            this.s.add(k); this.s.remove(old);
            this.l[0] = i % 2 == 0 ? 7 : "abc"; any first = this.l[0]; if (first != 7 && first != "abc") { bad++; }
            this.l.push(7); if (this.l.length() > 30) { this.l.pop(); this.l.pop(); }
            this.v = i % 2 == 0 ? 7 : "abc"; any field = this.v; if (field != 7 && field != "abc") { bad++; }
            if (i % 20 == 0) {
                for (e in this.s) { string text = e; }
                for (e, n in this.d) { string text = e; int number = n; }
                this.l.filter(func(any e): bool { return e == 7; });
                string all = "${this.d}${this.s}${this.l}";
            }
        }
        return bad;
    }
}
let client = http.newClient({});
func ask(string url, int count): list<any> { list<any> out = []; for (int i = 0; i < count; i++) { out.push(client.getAsync(url)); } return out; }
`

const boxThroughChannel = `let pipe = ch.Channel<any>(8); let shared = Box();
func work(): string { return "bad ${(pipe.recv() as Box).churn(1)}"; }
let app = web.new(); web.get(app, "/web", func(dict<string, any> r): any { return {"status": 200, "body": work()}; });
func handle(http.Request r): any {
    if (r.path == "/plain") { return http.response(work()); }
    if (r.path == "/stream") { return http.stream(func(http.StreamHandle s): void { http.streamWrite(s, work()); http.streamClose(s); }); }
    if (r.path == "/socket") { return websocket.upgrade(func(any c): void { websocket.sendText(c, work()); websocket.close(c); }); }
    return web.handle(app, r);
}
let server = http.listen("127.0.0.1:0", handle); let addr = http.serverAddr(server);
let tcp = net.serve("127.0.0.1", 0, func(any s): void { io.write(s["stream"], work()); io.close(s["stream"]); });
func finish(func open, func read): void {
    list<any> opened = []; for (i in 1..3) { opened.push(open()); }
    for (i in 1..3) { pipe.send(shared); }
    int bad = shared.churn(5);
    for (o in opened) { io.println(read(o)); }
    io.println("bad ${bad}");
}
`

func sharedContainerPrograms() map[string]string {
	get := func(path string) string {
		return churningBox + boxThroughChannel + `finish(func(): any { return client.getAsync("http://" + addr + "` + path + `"); }, func(any t): string { return (await t).body as string; });
http.close(server); net.closeListener(tcp["handle"]);
`
	}
	held := func(setup, use string) string {
		return churningBox + setup + `
let server = http.listen("127.0.0.1:0", func(http.Request r): any { ` + use + ` });
for (t in ask("http://" + http.serverAddr(server), 4)) { io.println((await t).body); }
http.close(server);
`
	}
	return map[string]string{
		"http handler":    get("/plain"),
		"web route":       get("/web"),
		"stream callback": get("/stream"),
		"websocket": churningBox + boxThroughChannel + `finish(func(): any { return websocket.connect("ws://" + addr + "/socket"); }, func(any c): string { return websocket.readText(c); });
http.close(server); net.closeListener(tcp["handle"]);
`,
		"net connection": churningBox + boxThroughChannel + `finish(func(): any { return net.dial("127.0.0.1", (tcp["localAddr"] as string).split(":")[1] as int); }, func(any c): string { return "${io.readAll(c["stream"])}"; });
http.close(server); net.closeListener(tcp["handle"]);
`,
		"sent by a request": churningBox + `let pipe = ch.Channel<any>(1);
let server = http.listen("127.0.0.1:0", func(http.Request r): any { let mine = Box(); pipe.send(mine); return http.response("bad ${mine.churn(3)}"); });
let asked = ask("http://" + http.serverAddr(server), 1);
io.println("bad ${(pipe.recv() as Box).churn(5)}");
io.println((await asked[0]).body);
http.close(server);
`,
		"captured by a sent closure": held(`let pipe = ch.Channel<any>(4);
func counter(): callable { let b = Box(); return func(): int { return b.churn(2); }; }
let churn = counter(); for (i in 1..4) { pipe.send(churn); }`, `let f = pipe.recv(); return http.response("bad ${f()}");`),
		"result of a finished task": held(`let done = async.run(func(): Box { return Box(); }); await done;`,
			`return http.response("bad ${((await done) as Box).churn(1)}");`),
		"yielded by a generator": held(`func boxes(): generator<any> { let b = Box(); while (true) { yield b; } }
let g = boxes();`, `return http.response("bad ${(g.next() as Box).churn(1)}");`),
		"log handler": held(`class Keep { Box b = Box(); int bad = 0; func handle(string level, string message, any fields): void { this.bad = this.b.churn(2); if (this.bad > 0) { io.println("bad ${this.bad}"); } } }
let logger = log.custom(Keep());`, `log.info(logger, "x"); return http.response("bad 0");`),
		"batch request being sent": churningBox + `let server = http.listen("127.0.0.1:0", func(http.Request r): any { return http.response("ok"); }); let url = "http://" + http.serverAddr(server);
for (int n = 0; n < 40; n++) {
    dict<string, any> headers = {}; for (int i = 0; i < 40; i++) { headers["X-H${i}"] = "v"; }
    let spec = {"url": url, "headers": headers}; let sent = http.fetchAll([spec, spec, spec, spec]);
    for (int i = 0; i < 300; i++) { headers["X-N${i % 40}"] = "w"; headers.remove("X-N${(i + 9) % 40}"); }
    await sent;
}
io.println("bad 0"); http.close(server);
`,
		"copied while the program changes it": churningBox + `let shared = Box();
let server = http.listen("127.0.0.1:0", func(http.Request r): any { return http.response("bad ${shared.churn(1)}"); }); let url = "http://" + http.serverAddr(server);
for (int n = 0; n < 5; n++) { let asked = ask(url, 4); io.println("bad ${shared.churn(n)}"); for (t in asked) { io.println((await t).body); } }
http.close(server);
`,
	}
}

func runWithDeadline(t *testing.T, bin string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v\n%.2000s", args, err, out)
	}
	return string(out)
}

func TestIsolatedRequests_ContainerReachedByTwo_KeepsSingleOperationsSafe(t *testing.T) {
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	for name, source := range sharedContainerPrograms() {
		for _, mode := range []string{"--vm-strict", "--disable-vm"} {
			t.Run(name+mode, func(t *testing.T) {
				// Arrange
				path := filepath.Join(t.TempDir(), "main.gb")
				if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
					t.Fatal(err)
				}

				// Act
				out := runWithDeadline(t, bin, "run", mode, path)

				// Assert
				if out == "" || strings.Trim(strings.ReplaceAll(out, "bad 0\n", ""), "\n") != "" {
					t.Fatalf("got:\n%s", out)
				}
			})
		}
	}
}

func TestSignalHandler_ProgramChangingItsContainers_ReadsWholeValues(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("SIGUSR1 is not a Windows signal")
	}
	// Arrange
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	source := `import async.atomic as at; import io; import sys;
class O { any v = 7; }
dict<string, int> d = {}; list<any> l = [7, 7]; set<int> s = {1}; let o = O(); let seen = at.AtomicInt(0);
sys.onSignal("SIGUSR1", func(string name): void {
    int bad = 0;
    for (k, v in d) { string text = k; int number = v; }
    for (e in s) { int number = e; }
    for (e in l) { if (e != 7 && e != "abc") { bad++; } }
    if (o.v != 7 && o.v != "abc") { bad++; }
    if (bad > 0) { io.println("bad ${bad}"); }
    seen.add(1);
});
int i = 0;
while (seen.load() < 1500) {
    if (i % 30 == 0) { sys.raise("SIGUSR1"); }
    d["k${i % 60}"] = i; d.remove("k${(i + 9) % 60}");
    s.add(i % 50); s.remove((i + 7) % 50);
    l[i % 2] = i % 3 == 0 ? 7 : "abc"; l.push(7); if (l.length() > 40) { l.clear(); l.push(7); l.push(7); }
    o.v = i % 2 == 0 ? 7 : "abc";
    i++;
}
io.println("done");
`
	path := filepath.Join(t.TempDir(), "main.gb")
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--vm-strict", "--disable-vm"} {
		// Act
		out := runWithDeadline(t, bin, "run", mode, path)

		// Assert
		if out != "done\n" {
			t.Fatalf("%s got:\n%s", mode, out)
		}
	}
}
