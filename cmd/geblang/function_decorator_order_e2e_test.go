package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestFunctionDecoratorOrderAndRunOnceAcrossCachedBuiltAndServedPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: fn_decorator_order\nversion: 0.0.0\n",
		"tally.gb": `module tally;
int applied = 0;
export func count(any target): any {
    applied = applied + 1;
    return target;
}
export func countWrap(any target): any {
    applied = applied + 1;
    return func(): string { return "w(" + target() + ")"; };
}
export func total(): int { return applied; }
`,
		"runner.gb": `module runner;
export func callOnce(any svc): string { return svc.handle(); }
`,
		"routes.gb": `module routes;
list<string> events = [];
string base = "/v1";
func route(any target, string path): any {
    events.push(base + path);
    return target;
}
string early = items();
@route("/items")
export func items(): string { return "items"; }
export func summary(): string { return "${early} ${events}"; }
`,
		"app.gb": `module app;
import http;
import io;
import routes;
import runner;
import tally;
from tally import count, countWrap;
@countWrap
func helper(): string { return "h"; }
@count
class Svc {
    @count
    func handle(): string { return helper(); }
}
export func main(): void {
    io.println(routes.summary());
    io.println(tally.total());
    let server = http.listen("127.0.0.1:19347", func(any req): dict<string, any> {
        return {"status": 200, "body": runner.callOnce(Svc())};
    });
    let base = "http://" + http.serverAddr(server) + "/";
    list<string> urls = [];
    for (int i in zrange(24)) {
        urls.push(base);
    }
    let results = await http.getAll(urls, {"limit": 8});
    int ok = 0;
    for (any r in results) {
        if (r.text() == "w(h)") {
            ok = ok + 1;
        }
    }
    http.close(server);
    io.println("served ${ok} applied ${tally.total()}");
}
`,
		"runner_main.gb": "import app; app.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const want = "items [\"/v1/items\"]\n3\nserved 24 applied 3\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner_main.gb"}, {"run", "runner_main.gb"}, {"--disable-vm", "runner_main.gb"}} {
		run(bin, args...)
	}
	executable := filepath.Join(dir, "fn-decorator-order")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"tally.gb", "runner.gb", "routes.gb", "app.gb", "runner_main.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
