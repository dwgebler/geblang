package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeIsolatedEvaluatorGapDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	donors := map[string]string{
		"lib.gb": `module lib;
import store;
export let n = 0;
let kept = store.Store();
export func bump(): int {
    n = n + 1;
    return n;
}
export func get(): int {
    return n;
}
export func keep(): void {
    kept.set("f", func(): int {
        n = n + 1;
        return n;
    });
}
export func stored(): callable {
    return kept.get("f");
}
export class Base {
    int at = 0;
    func Base() {
        n = n + 1;
        this.at = n;
    }
}
export class Counter extends Base {
    int seen = 0;
    func Counter() {
        parent();
        n = n + 1;
        this.seen = n;
    }
}
`,
		"later.gb": `module later;
import lib;
export func touch(): int {
    return lib.bump();
}
`,
	}
	for name, src := range donors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityIsolatedRequestStoredClosureUsesRequestCopy(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedEvaluatorGapDonors(t), `import io;
import http;
import lib;
lib.keep();
func handler(dict<string, any> req): dict<string, any> {
    let a = lib.stored()();
    let b = lib.bump();
    return {"status": 200, "body": "${a} ${b} ${lib.get()} ${lib.n}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program: ${lib.get()} ${lib.n}");
`)
	want := "1 2 2 2\n1 2 2 2\nprogram: 0 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityModuleLoadedInRequestSharesRequestCopy(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedEvaluatorGapDonors(t), `import io;
import http;
import lib;
func handler(dict<string, any> req): dict<string, any> {
    import later;
    let a = lib.bump();
    let b = later.touch();
    let c = lib.bump();
    return {"status": 200, "body": "${a} ${b} ${c} ${lib.get()}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program: ${lib.get()}");
`)
	want := "1 2 3 3\n1 2 3 3\nprogram: 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityImportedConstructorsUseRequestCopy(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedEvaluatorGapDonors(t), `import io;
import http;
import lib;
class Local extends lib.Base {
    func Local() {
        parent();
    }
}
func handler(dict<string, any> req): dict<string, any> {
    let a = lib.bump();
    let base = lib.Base();
    let counter = lib.Counter();
    let local = Local();
    return {"status": 200, "body": "${a} ${base.at} ${counter.at} ${counter.seen} ${local.at} ${lib.get()} ${lib.n}", "headers": {}};
}
let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program: ${lib.get()} ${lib.n}");
`)
	want := "1 2 3 4 5 5 5\n1 2 3 4 5 5 5\nprogram: 0 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityNetConnectionsUseRequestCopies(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeIsolatedEvaluatorGapDonors(t), `import io;
import net;
import lib;
lib.keep();
func handler(dict<string, any> sock): void {
    import later;
    let a = lib.stored()();
    let b = later.touch();
    let counter = lib.Counter();
    io.write(sock["stream"], "${a} ${b} ${counter.at} ${counter.seen} ${lib.get()}");
    io.close(sock["stream"]);
}
let server = net.serve("127.0.0.1", 0, handler);
let parts = (server["localAddr"] as string).split(":");
let port = parts[parts.length() - 1] as int;
let first = net.dial("127.0.0.1", port);
io.println(io.readAll(first["stream"]));
let second = net.dial("127.0.0.1", port);
io.println(io.readAll(second["stream"]));
net.closeListener(server["handle"]);
io.println("program: ${lib.get()}");
`)
	want := "1 2 3 4 4\n1 2 3 4 4\nprogram: 0\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
