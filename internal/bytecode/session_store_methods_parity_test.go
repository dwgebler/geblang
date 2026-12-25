package bytecode_test

import "testing"

func TestParitySessionHelpersCallInheritedAndAsyncStoreMethods(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import async;
import io;
import sys;
import web.session as session;

class Records {
    list<string> calls = [];
    func note(string name): void { this.calls.push("${name} ${sys.goroutineId()}"); }
    async func load(dict<string, any> request): dict<string, any> { this.note("load"); await async.sleep(1); return {}; }
    async func save(dict<string, any> response, dict<string, any> data, dict<string, any> options): dict<string, any> { this.note("save"); await async.sleep(1); return response; }
    async func clear(dict<string, any> response, dict<string, any> request): dict<string, any> { this.note("clear"); await async.sleep(1); return response; }
}
class Derived extends Records {}

let store = Derived();
string here = " ${sys.goroutineId()}";
session.regenerate(store, {}, {}, {}, {"id": "a"});
session.flashes(store, {});
io.println(store.calls.map(func(string c): string { return c.endsWith(here) ? c.split(" ")[0] : c; }));
`)
	want := "[\"clear\", \"save\", \"load\"]\n"
	if ev != want || vm != want {
		t.Fatalf("session helpers:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
