package bytecode_test

import "testing"

func TestObjectLifetime_ModuleLoadedAgainAfterAFailedImport_KeepsBothLoadsDestructors(t *testing.T) {
	modules := map[string]string{
		"tries.gb": "module tries;\nint n = 0;\nexport func next(): int { n = n + 1; return n; }\n",
		"base.gb":  "module base;\nimport io;\nexport class Base { func ~Base() { io.println(\"~Base\"); } }\n",
		"bad.gb": `module bad;
import base; import io; import tries;
class Own extends base.Base {
    string n;
    func Own(string n) { this.n = n; }
    func ~Own() { io.println("~Own ${this.n}"); let late = Late(); }
}
class Late { func ~Late() { io.println("~Late"); } }
func helper(int t): void { let h = Own("helper${t}"); }
init {
    let t = tries.next();
    helper(t);
    let gone = Own("gone${t}");
    del gone;
    if (t < 2) { throw ValueError("bad init ${t}"); }
}
`,
		"outer.gb": "module outer;\nimport bad; import io;\nclass Never { func ~Never() { io.println(\"never\"); } }\nlet n = Never();\n",
	}
	source := `import io;
func load(): void {
    try { import outer; io.println("loaded"); } catch (Error e) { io.println("caught ${e.message}"); }
}
load();
load();
io.println("end");
`
	want := "~Own gone1\n~Base\ncaught bad init 1\n~Own gone2\n~Base\nloaded\nend\n" +
		"never\n~Late\n~Own helper2\n~Base\n~Late\n~Own helper1\n~Base\n~Late\n~Late\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_ModuleThatFailedToLoadInARequest_DestroysItsObjectsWithTheRequest(t *testing.T) {
	modules := map[string]string{"bad.gb": `module bad;
import io;
int left = 0;
class Own { func Own() { left = left + 1; } func ~Own() { left = left - 1; io.println("~Own ${left}"); } }
init { let a = Own(); let b = Own(); throw ValueError("bad init"); }
`}
	source := `import http; import io;
let v = http.listen("127.0.0.1:0", func(http.Request q): any {
    try { import bad; return http.response("loaded"); } catch (Error e) { return http.response("caught ${e.message}"); }
});
for (i in 0..<2) { io.println(http.get("http://" + http.serverAddr(v) + "/").text()); }
http.close(v);
io.println("end");
`
	want := "~Own 1\n~Own 0\ncaught bad init\n~Own 1\n~Own 0\ncaught bad init\nend\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestObjectLifetime_ObjectThatEscapedAFailedImport_KeepsItsMethodsAndDestructor(t *testing.T) {
	modules := map[string]string{
		"reg.gb": "module reg;\nlist<any> kept = [];\nexport func keep(any o): void { kept.push(o); }\nexport func all(): list<any> { return kept; }\n",
		"bad.gb": `module bad;
import io; import reg;
int calls = 0;
func count(): int { calls = calls + 1; return calls; }
class Base { func hello(): string { return "hello ${count()}"; } }
class Own extends Base { func ~Own() { io.println("~Own ${count()}"); } }
init { reg.keep(Own()); reg.keep(Own()); throw ValueError("bad init"); }
`}
	source := `import io; import reg;
try { import bad; } catch (Error e) { io.println(e.message); }
let first = reg.all()[0];
io.println(first.hello());
io.println(reg.all()[1].hello());
del first;
io.println("end");
`
	want := "bad init\nhello 1\nhello 2\n~Own 3\nend\n~Own 4\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
