package bytecode_test

import "testing"

const parentClosureModule = `module kin;
import io;
class Root {
    string a;
    func Root(string a = "none") { this.a = a; }
    func hi(): string { return "Root.hi"; }
    func ~Root() { io.println("~Root ${this.a}"); }
}
export class Mid extends Root {
    func Mid() { Runner().run(() => { parent("made"); }); }
    func hi(): string { return "Mid.hi"; }
    func arrow(): any { return () => parent.hi(); }
    func nested(): any { func inner(): any { return () => { func deep(): string { return parent.hi(); } return deep(); }; } return inner(); }
    func gen(): any { return func(): generator<string> { yield parent.hi(); }; }
    func task(): any { return async func(): string { return parent.hi(); }; }
    func arg(any f = () => parent.hi()): any { return f; }
    func ~Mid() { io.println("~Mid"); Runner().run(() => { parent(); }); io.println("~Mid end"); }
}
export class RunnerBase { func hi(): string { return "RunnerBase.hi"; } func ~RunnerBase() { io.println("~RunnerBase"); } }
export class Runner extends RunnerBase {
    func Runner() { parent(); }
    func hi(): string { return "Runner.hi"; }
    func run(any f): any { return f(); }
    func mapped(any f): any { return [1].map((int x) => f())[0]; }
    func ~Runner() { }
}
`

func TestParentInAClosure_RunFromAnotherClass_UsesTheClassItWasWrittenIn(t *testing.T) {
	modules := map[string]string{"kin.gb": parentClosureModule}
	source := `import http; import io; import kin;
class Leaf extends kin.Mid { func Leaf() { parent(); } func hi(): string { return "Leaf.hi"; } }
let leaf = Leaf();
let runner = kin.Runner();
io.println(leaf.a);
for (f in [leaf.arrow(), leaf.nested(), leaf.arg()]) {
    io.println("${f()} ${runner.run(f)} ${runner.mapped(f)}");
}
for (x in runner.run(leaf.gen())) { io.println(x); }
io.println(await runner.run(leaf.task()));
let v = http.listen("127.0.0.1:0", func(http.Request q): any { return http.response(runner.run(leaf.arrow()) as string); });
io.println(http.get("http://" + http.serverAddr(v) + "/").text());
http.close(v);
io.println("end");
`
	line := "Root.hi Root.hi Root.hi\n"
	want := "made\n" + line + line + line + "Root.hi\nRoot.hi\nRoot.hi\nend\n" +
		"~RunnerBase\n~Mid\n~Root made\n~Mid end\n~Root made\n~RunnerBase\n~RunnerBase\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
