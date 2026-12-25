package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const freshChainDonor = `module freshchaindonor;
import store;
export let log = store.Store();
export func note(string line): void { log.set("lines", (log.get("lines") ?? "") + line + ";"); }
export class Base {
    string name;
    func Base(string name) { this.name = name; }
    func ~Base() { note("${this.name} ${room(20)}"); }
}
export func room(int n): int { return n == 0 ? 0 : 1 + room(n - 1); }
export func overflow(int n): int { return overflow(n + 1) + 1; }
export func holding(string name): int { let held = Base(name); return overflow(0); }
`

const freshChainPrelude = `import io;
import async;
import http;
import freshchaindonor as donor;
func room(int n): int { return n == 0 ? 0 : 1 + room(n - 1); }
func overflow(int n): int { return overflow(n + 1) + 1; }
class Local { string name; func Local(string name) { this.name = name; } func ~Local() { io.println("${this.name} ${room(20)}"); } }
class Sub extends donor.Base { func Sub(string name) { parent(name); } }
class Chatty extends donor.Base { func Chatty(string name) { parent(name); } func ~Chatty() { io.println("${this.name} ${donor.room(20)}"); } }
`

func TestDestructorsAfterCallDepthErrorRunOnFreshChain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "freshchaindonor.gb"), []byte(freshChainDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, body, want string }{
		{"top level", "let a = Local(\"a\"); let b = Chatty(\"b\");\noverflow(0);", "b 20\na 20\n"},
		{"inside a call", "func f(): int { let a = Local(\"a\"); return overflow(0); }\nf();", "a 20\n"},
		{"inside a callback", "let a = Local(\"a\");\n[1].map(func(int k): int { let b = Chatty(\"b\"); return donor.overflow(0); });", "b 20\na 20\n"},
		{"inside a task", "let a = Local(\"a\");\nawait async.run(func(): int { let b = Chatty(\"b\"); return overflow(0); });", "b 20\na 20\n"},
		{"inside a generator", "func g(): generator<int> { let b = Local(\"b\"); yield 1; yield overflow(0); }\nlet it = g();\nit.next();\nit.next();", "b 20\n"},
	}
	for _, c := range cases {
		ev, vm := depthLimitOutputs(t, dir, freshChainPrelude+c.body, 60)
		if !strings.HasPrefix(ev, c.want) || strings.Contains(ev, "destructor for") {
			t.Fatalf("%s: evaluator got %q", c.name, ev)
		}
		if ev != vm {
			t.Fatalf("%s: evaluator %q, vm %q", c.name, ev, vm)
		}
	}
}

func TestDestructorsOfOverflowingRequestRun(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "freshchaindonor.gb"), []byte(freshChainDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	body := `let server = http.listen("127.0.0.1:0", func(http.Request request): http.Response {
    let own = Sub("sub");
    if (request.path == "/own") { overflow(0); }
    if (request.path == "/module") { donor.holding("held"); }
    return http.response("fine");
});
for (path in ["/own", "/module", "/none"]) {
    io.println(http.get("http://" + http.serverAddr(server) + path).status());
}
http.close(server);
io.println(donor.log.get("lines"));
`
	ev, vm := depthLimitOutputs(t, dir, freshChainPrelude+body, 60)
	want := "500\n500\n200\nsub 20;held 20;sub 20;sub 20;\n"
	if ev != want {
		t.Fatalf("evaluator got %q", ev)
	}
	if vm != want {
		t.Fatalf("vm got %q", vm)
	}
}

func TestDestructorRunByDelKeepsTheCallersDepth(t *testing.T) {
	source := freshChainPrelude + `class Deep { func ~Deep() { room(40); io.println("done"); } }
func at(int n): void { if (n > 0) { at(n - 1); return; } let d = Deep(); del d; }
at(5);
at(30);
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "freshchaindonor.gb"), []byte(freshChainDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := depthLimitOutputs(t, dir, source, 60)
	if !strings.HasPrefix(ev, "done\nuncaught FatalError: maximum call depth exceeded (60)") {
		t.Fatalf("evaluator got %q", ev)
	}
	if ev != vm {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}
