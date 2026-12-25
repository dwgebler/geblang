package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestServerRequestNativesAcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: natives\nversion: 0.0.1\n",
		"site.gb": `module site;
import async;
import db;
import http;
import store;
export let signals = store.Store();
export string user = "nobody";
export let conn = db.Connection("sqlite", ":memory:");
export class Doc { func __serialize(): any { return {"user": user}; } }
export class Row { int id; func Row(int id) { this.id = id; } func label(): string { return "${this.id} ${user}"; } }
export class Held { bool open = true; func ~Held() { this.open = false; } }
export class Route { func __invoke(http.Request r): any { return http.response("route " + r.path); } }
func write(): string {
    let tx = conn.begin();
    async.await(async.sleep(2));
    tx.commit();
    return "written";
}
export func handle(http.Request r): any {
    user = "alice";
    if (r.path == "/json") { return http.jsonResponse(Doc()); }
    if (r.path == "/row") { return http.response((conn.queryOne(Row, "select 7 as id") as Row).label()); }
    if (r.path == "/slow") { signals.set("arrived", true); async.await(async.sleep(60)); return http.response("finished"); }
    let held = Held();
    return http.stream(func(any s): void { http.streamWrite(s, "${held.open} ${write()}"); });
}
`,
		"app.gb": `module app;
import async;
import http;
import io;
import site;
import web;
class Sub extends site.Route { }
class LocalRow extends site.Row { func LocalRow(int id) { parent(id); } }
export func main(list<string> args): int {
    let server = http.listen("127.0.0.1:0", site.handle);
    let url = "http://" + http.serverAddr(server);
    for (path in ["/json", "/row"]) { io.println(http.get(url + path).text()); }
    list<any> streams = [];
    for (i in range(1, 4)) { streams.push(async.run(func(): string { return http.get(url + "/stream").text(); })); }
    for (s in streams) { io.println(async.await(s)); }
    let slow = async.run(func(): string { return http.get(url + "/slow").text(); });
    while (site.signals.get("arrived") != true) { async.await(async.sleep(2)); }
    let stop = async.run(func(): void { http.shutdown(server, 5000); });
    io.println(async.await(slow));
    http.wait(server);
    async.await(stop);
    let app = web.new();
    web.get(app, "/object", Sub());
    let routed = http.listen("127.0.0.1:0", func(http.Request r): any { return web.handle(app, r); });
    io.println(http.get("http://" + http.serverAddr(routed) + "/object").text());
    http.close(routed);
    io.println("${site.user} ${(site.conn.queryOne(LocalRow, "select 8 as id") as LocalRow).label()}");
    return 0;
}
`,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		command := exec.Command(path, args...)
		command.Dir = dir
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	want := "{\"user\":\"alice\"}\n7 alice\ntrue written\ntrue written\ntrue written\ntrue written\nfinished\nroute /object\nnobody 8 nobody\n"

	// Act, Assert
	for _, args := range [][]string{{"--vm-strict", "app.gb"}, {"--vm-strict", "app.gb"}, {"--disable-vm", "app.gb"}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v: got %q, want %q", args, got, want)
		}
	}
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "natives")
	run(bin, "build", "--entry", "app", "--out", out, dir)
	if got := run(out); got != want {
		t.Fatalf("built output = %q, want %q", got, want)
	}
}
