package bytecode_test

import (
	"strings"
	"testing"
)

// reentryModules has home, whose objects lib uses, and kid, which subclasses home's classes; every hook doubles seen and adds one.
func reentryModules() map[string]string {
	return map[string]string{
		"lib.gb": `module lib;
import async; import clone; import json; import reflect;
export func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
export func use(string op, any o): any {
    if (op == "plain") { return o.plain(); }
    if (op == "named") { return o.named(b: 1); }
    if (op == "deco") { return o.deco(); }
    if (op == "default") { return o.dflt(); }
    if (op == "async") { return await o.later(); }
    if (op == "string") { return "${o}"; }
    if (op == "equal") { return o == o; }
    if (op == "index") { return o[0]; }
    if (op == "get") { return o.zork; }
    if (op == "call") { return o.zork(1); }
    if (op == "json") { return json.stringify(o); }
    if (op == "map") { return [1].map(o.one); }
    if (op == "clone") { clone.deep(o); return 0; }
    if (op == "reflect") { return reflect.method(o, "plain")(); }
    if (op == "gen") { any r = 0; for (x in o.gen()) { r = x; } return r; }
    if (op == "new") { o(); return 0; }
    if (op == "static") { return o.st(); }
    if (op == "getStatic") { return o.zork; }
    if (op == "setStatic") { o.zork = 1; return 0; }
    if (op == "callStatic") { return o.zork(1); }
    if (op == "parse") { json.parseAs("{}", o); return 0; }
    if (op == "del") { let k = o; del k; return 0; }
    return null;
}
@wrap export func decorated(string op, any o): any { return use(op, o); }
export async func later(string op, any o): any { return use(op, o); }
export func gen(string op, any o): generator<any> { yield use(op, o); }
`,
		"home.gb": `module home;
import async; import io; import lib; from lib import wrap;
int seen = 0;
func hit(): int { seen = seen * 2 + 1; return seen; }
interface Def { func dflt(): int { return hit(); } }
export class Node implements Def {
    func plain(): int { return hit(); } func named(int a = 1, int b = 2): int { return hit(); } func one(int x): int { return hit(); }
    @wrap func deco(): int { return hit(); } async func later(): int { return hit(); } func gen(): generator<int> { yield hit(); }
    func __string(): string { return "n${hit()}"; } func __eq(Node o): bool { hit(); return true; } func __index(int i): int { return hit(); }
    func __get(string n): any { return hit(); } func __call(string n, list<any> a): any { return hit(); }
    func __serialize(): dict<string, any> { return {"s": hit()}; } func __clone(): void { hit(); }
}
export class Kind {
    int made = 0;
    func Kind() { this.made = hit(); }
    static func st(): int { return hit(); } static func __getStatic(string n): any { return hit(); }
    static func __setStatic(string n, any v): void { hit(); } static func __callStatic(string n, list<any> a): any { return hit(); }
}
export class Gone { func Gone() {} func ~Gone() { hit(); } }
const list<string> OBJECT = ["plain", "named", "deco", "default", "async", "string", "equal", "index", "get", "call", "json", "map", "clone", "reflect", "gen"];
const list<string> CLASS = ["new", "static", "getStatic", "setStatic", "callStatic", "parse"];
func each(any node, any kind, callable gone, callable run): list<string> {
    list<string> wrong = [];
    for (op in OBJECT) { seen = 10; run(op, node); if (seen != 21) { wrong.push("${op} ${seen}"); } }
    for (op in CLASS) { seen = 10; run(op, kind); if (seen != 21) { wrong.push("${op} ${seen}"); } }
    seen = 10; run("del", gone()); if (seen != 21) { wrong.push("del ${seen}"); }
    return wrong;
}
func viaGen(string op, any o): any { any r = 0; for (x in lib.gen(op, o)) { r = x; } return r; }
func inGen(any node, any kind, callable gone): generator<any> { yield each(node, kind, gone, lib.use); }
async func inAsync(any node, any kind, callable gone): list<string> { return each(node, kind, gone, lib.use); }
export func report(any node, any kind, callable gone): void {
    io.println("sync ${each(node, kind, gone, lib.use)}");
    io.println("decorated ${each(node, kind, gone, lib.decorated)}");
    io.println("async ${each(node, kind, gone, func(string op, any o): any { return await lib.later(op, o); })}");
    io.println("task ${each(node, kind, gone, func(string op, any o): any { return await async.run(func(): any { return lib.use(op, o); }); })}");
    io.println("generator ${each(node, kind, gone, viaGen)}");
    for (r in inGen(node, kind, gone)) { io.println("in a generator ${r}"); }
    io.println("in a task ${await inAsync(node, kind, gone)}");
}
export func own(): void { report(Node(), Kind, func(): any { return Gone(); }); }
`,
		"kid.gb": `module kid;
import home;
export class Node extends home.Node {}
export class Kind extends home.Kind {}
export class Gone extends home.Gone {}
`,
		"loading.gb": `module loading;
import home;
init { home.own(); }
`,
	}
}

func reentryReport(times int) string {
	report := ""
	for _, name := range []string{"sync", "decorated", "async", "task", "generator", "in a generator", "in a task"} {
		report += name + " []\n"
	}
	return strings.Repeat(report, times)
}

func TestModuleReentry_ObjectUsedByAnotherModule_SharesItsModulesVariables(t *testing.T) {
	want := reentryReport(3)

	ev, vm := parityModuleOutputs(t, reentryModules(), `import home; import kid; import loading;
home.own();
home.report(kid.Node(), kid.Kind, func(): any { return kid.Gone(); });
`)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestModuleReentry_EntryScriptObjectUsedByAModule_SharesItsVariables(t *testing.T) {
	modules := reentryModules()
	source := strings.Replace(modules["home.gb"], "module home;\n", "", 1)
	source = strings.ReplaceAll(source, "export ", "") + "own();\n"
	want := reentryReport(1)

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": modules["lib.gb"]}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestStaticMethods_InheritedAcrossModules_KeepTypeArgumentsThroughAClassValue(t *testing.T) {
	modules := map[string]string{
		"base.gb": "module base;\nexport class T { static func pick<A>(A x): string { return \"picked ${x}\"; } static func __callStatic(string n, any a): any { return \"hook ${n} ${a}\"; } }\n",
		"mid.gb":  "module mid;\nimport base;\nexport class M extends base.T {}\n",
	}
	source := `import io; import mid;
class L extends mid.M {}
func use(any c): void {
    io.println("${c.pick<int>(1)} ${c.pick<string>(x: "a")} ${c.zork(1)} ${c.zork<int>(1)}");
    try { c.pick<int>("a"); } catch (Error e) { io.println(e.message); }
}
use(mid.M); use(L);
`
	want := strings.Repeat("picked 1 picked a hook zork [1] hook zork [1]\nT.pick expects int for parameter 'x', got string\n", 2)

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
