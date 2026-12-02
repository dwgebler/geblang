package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeParityModules(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityFunctionDecoratorsRunInSourceOrder(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"fdo_donor.gb": `module fdo_donor;

list<string> events = ["donor-start"];
string base = "/v1";

func route(any target, string path): any {
    events.push("route " + base + path);
    return target;
}

export func wrap(any target): any {
    events.push("wrap");
    return func(): string { return "w(" + target() + ")"; };
}

string early = handler();

@route("/items")
@wrap
export func handler(): string { return "items"; }

string late = handler();

export func order(): list<string> { return events; }
export func calls(): list<string> { return [early, late]; }
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import fdo_donor;

list<string> events = [];
string prefix = "/api";

func route(any target, string path): any {
    events.push("route " + prefix + path);
    return target;
}

func tag(any target, string label): any {
    events.push("tag " + label);
    return func(): string { return label + "(" + target() + ")"; };
}

func note(any target): any {
    events.push("note");
    return target;
}

events.push("start");
io.println(greet());
any early = greet;

@route("/greet")
@tag("w")
func greet(): string { return "hi"; }

@note
func plain(): string { return "p"; }

events.push("after");
io.println(greet());
io.println(early());
any late = greet;
io.println(late());
io.println(plain());
io.println(events);
io.println(fdo_donor.order());
io.println(fdo_donor.calls());
io.println(fdo_donor.handler());
`)
	want := `hi
w(hi)
hi
w(hi)
p
["start", "tag w", "route /api/greet", "note", "after"]
["donor-start", "wrap", "route /v1/items"]
["items", "w(items)"]
w(items)
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityFunctionDecoratorReadsVariableDeclaredAbove(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
list<string> calls = [];
func note(any target): any { calls.push("x"); return target; }
@note
func f(): string { return "f"; }
io.println(calls);
io.println(f());
`)
	want := "[\"x\"]\nf\n"
	if ev != want || vm != want {
		t.Fatalf("decorator after initialiser:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}

func TestParityMainModuleDecoratorsRunOnceForWorkers(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"once_tally.gb": `module once_tally;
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
		"once_runner.gb": `module once_runner;
import async;
export func callOnce(any svc): string { return svc.handle(); }
export func callMany(any svc, int n): list<string> {
    list<any> tasks = [];
    for (int i in zrange(n)) {
        tasks.push(async.run(func(): string { return svc.handle(); }));
    }
    list<string> out = [];
    for (any t in tasks) {
        out.push(await t);
    }
    return out;
}
export func invoke(any f): string { return f(); }
`,
	})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import once_runner;
import once_tally;
from once_tally import count, countWrap;

@countWrap
func helper(): string { return "h"; }

@count
class Svc {
    @count
    func handle(): string { return helper(); }
}

io.println(once_tally.total());
io.println(once_runner.callOnce(Svc()));
io.println(once_runner.callMany(Svc(), 8));
list<any> tasks = [];
for (int i in zrange(4)) {
    tasks.push(async.run(func(): string { return once_runner.callOnce(Svc()) + once_runner.invoke(helper); }));
}
for (any t in tasks) {
    io.println(await t);
}
io.println(once_tally.total());
`)
	want := "3\nw(h)\n[\"w(h)\", \"w(h)\", \"w(h)\", \"w(h)\", \"w(h)\", \"w(h)\", \"w(h)\", \"w(h)\"]\nw(h)w(h)\nw(h)w(h)\nw(h)w(h)\nw(h)w(h)\n3\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
