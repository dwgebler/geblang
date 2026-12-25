package bytecode_test

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestNestedModuleCalls_LibraryEnteredAgainFromACallback_KeepsEveryWrite(t *testing.T) {
	modules := map[string]string{
		"lib.gb":  "module lib;\nint calls = 0;\nexport func run(any f): any { calls = calls + 1; any r = f(); calls = calls + 10; return r; }\nexport func total(): int { return calls; }\n",
		"home.gb": "module home;\nimport lib;\nint n = 0;\nfunc inc(): int { n = n + 1; return n; }\nexport func nest(): list<int> { n = 0; int inner = lib.run(func(): any { n = 10; lib.run(inc); return n; }); return [inner, n]; }\n",
	}
	source := `import home; import io; import lib;
int n = 0;
func inc(): int { n = n + 1; return n; }
class Box { func bump(): int { return inc(); } }
func nested(any f): string {
    n = 10;
    any inner = lib.run(func(): any { n = n + 100; lib.run(f); return n; });
    return "${inner} ${n}";
}
func deep(int level): any { n = n + 1; if (level > 0) { lib.run(func(): any { return deep(level - 1); }); n = n + 1; } return n; }
io.println(nested(inc));
io.println(nested(Box().bump));
io.println(nested(func(): any { n = n + 1; return n; }));
n = 0; lib.run(func(): any { return deep(4); }); io.println(n);
io.println(home.nest());
io.println(await async_nested());
async func async_nested(): string { return nested(inc); }
io.println(lib.total());
`
	want := "111 111\n111 111\n111 111\n9\n[11, 11]\n111 111\n165\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

// GEBLANG_FUZZ_SEED and GEBLANG_FUZZ_ITERS choose other programs.
func TestNestedModuleCalls_RandomCallTrees_ReadTheSameValues(t *testing.T) {
	seed, iterations := int64(1), 120
	if value, err := strconv.ParseInt(os.Getenv("GEBLANG_FUZZ_SEED"), 10, 64); err == nil {
		seed = value
	}
	if value, err := strconv.Atoi(os.Getenv("GEBLANG_FUZZ_ITERS")); err == nil {
		iterations = value
	}
	for i := range iterations {
		modules, source := randomCallTree(rand.New(rand.NewSource(seed + int64(i))))

		ev, vm := parityModuleOutputs(t, modules, source)

		if ev != vm {
			t.Fatalf("seed %d:\nevaluator: %s\nvm: %s\nmodules: %v\nmain:\n%s", seed+int64(i), ev, vm, modules, source)
		}
	}
}

// callTreeHelpers is each module's own set of ways to call a function, all of which change its variable c.
const callTreeHelpers = `
int c = 0;
func deco(callable f): callable { return func(any ... x): any { c = c + 3; any r = f(...x); reg.log.push("MOD d ${c}"); c = c + 1; return r; }; }
class Box {
    any f;
    func Box(any f) { this.f = f; }
    func m(): any { c = c * 2 + 1; any r = (this.f)(); reg.log.push("MOD m ${c}"); return r; }
    func __string(): string { c = c + 5; (this.f)(); reg.log.push("MOD s ${c}"); return "x"; }
    func __invoke(): any { c = c + 7; any r = (this.f)(); reg.log.push("MOD i ${c}"); return r; }
    @deco func dm(): any { c = c + 13; any r = (this.f)(); reg.log.push("MOD dm ${c}"); return r; }
    @deco static func ds(any f): any { c = c + 17; any r = f(); reg.log.push("MOD ds ${c}"); return r; }
    static func st(any f): any { c = c + 9; any r = f(); reg.log.push("MOD st ${c}"); return r; }
}
func run(any f): any { c = c * 2 + 1; any r = f(); reg.log.push("MOD r ${c}"); c = c + 1; return r; }
@deco func drun(any f): any { c = c + 11; any r = f(); c = c + 1; return r; }
async func arun(any f): any { return f(); }
func gen(any f): generator<int> { f(); yield 1; c = c + 1; yield 2; }
func guarded(any f): generator<any> { try { c = c * 2 + 1; yield c; f(); c = c + 1; yield c; } finally { c = c * 2 + 3; reg.log.push("MOD fin ${c}"); } }
func deferred(any f): generator<any> { defer late(f); c = c + 1; yield c; c = c + 2; yield c; }
func late(any f): void { c = c * 2 + 5; f(); reg.log.push("MOD late ${c}"); }
func nested(any f): generator<any> { c = c + 1; for (x in guarded(f)) { c = c * 2 + 1; yield x; } }
func mapped(any f): any { c = c + 1; return collections.lazyMap([1, 2], func(int x): any { c = c * 2 + x; f(); reg.log.push("MOD lazy ${c}"); return c; }); }
func kept(any f): any { c = c + 1; return collections.lazyFilter(guarded(f), func(any x): bool { c = c * 2 + 1; return true; }); }
func taken(any f): any { c = c + 1; return collections.take(guarded(f), 1); }
func step(any g): any { c = c + 21; any r = g.done() ? 0 : g.next(); c = c * 2 + 1; reg.log.push("MOD step ${c} ${r}"); return r; }
func shut(any g): any { c = c + 23; g.close(); c = c * 2 + 1; reg.log.push("MOD shut ${c}"); return 0; }
func leave(any g): any { c = c + 25; for (x in g) { c = c * 2 + 1; break; } reg.log.push("MOD leave ${c}"); return 0; }
func drain(any g): any { c = c + 27; for (x in g) { c = c * 2 + 1; reg.log.push("MOD drain ${c} ${x}"); } return 0; }
async func astep(any g): any { return step(g); }
func hold(any g): any { c = c + 1; reg.held.push(g); return 0; }
func unhold(any f): any { c = c + 1; if (reg.held.length() > 0) { any g = reg.held.pop(); f(g); } reg.log.push("MOD unhold ${c}"); return 0; }
func box(any f): any { return Box(f); }
func each(any f): any { return [1].map(func(int x): any { return f(); }); }
func safe(any f): any { try { return f(); } catch (Error e) { reg.log.push("MOD caught ${c}"); return 0; } }
`

// randomCallTree builds four files whose functions call each other as a tree, each call by a random route, and log their variable around it.
func randomCallTree(r *rand.Rand) (map[string]string, string) {
	files := []string{"main", "ma", "mb", "mc"}
	routes := []string{
		`FN();`, `reg.fs["VIA.run"](FN);`, `reg.fs["VIA.run"](FN);`, `reg.fs["VIA.drun"](FN);`, `await reg.fs["VIA.arun"](FN);`,
		`for (x in reg.fs["VIA.gen"](FN)) { c = c + 1; }`, `reg.fs["VIA.box"](FN).m();`, `reg.log.push("${reg.fs["VIA.box"](FN)}");`,
		`reg.fs["VIA.run"](reg.fs["VIA.box"](FN));`, `reg.fs["VIA.st"](FN);`, `reg.fs["VIA.ds"](FN);`,
		`reg.fs["VIA.box"](FN).dm();`, `reg.fs["VIA.run"](reg.fs["VIA.box"](FN).dm);`, `reg.fs["VIA.each"](FN);`, `reg.fs["VIA.safe"](FN);`,
		`reg.fs["VIA.run"](func(): any { c = c + 4; any z = FN(); c = c + 1; return z; });`,
		`reg.fs["VIA.run"](func(): any { c = c + 2; return reg.fs["VIA.run"](FN); });`,
	}
	// GEN is a generator or lazy stage made by one module and END a function of another that steps, drains or closes it, now or in a later call.
	stepped := []string{
		`any gI = GEN(FN); END(gI); END(gI);`, `any gI = GEN(FN); gI.next(); END(gI); gI.close();`, `reg.fs["VIA.run"](func(): any { any g = GEN(FN); g.next(); return END(g); });`,
		`any gI = GEN(FN); gI.next(); reg.fs["VIA.run"](func(): any { c = c + 3; END(gI); c = c + 1; return 0; });`, `any gI = GEN(FN); await reg.fs["VIA.astep"](gI); END(gI);`,
		`reg.fs["VIA.hold"](GEN(FN)); reg.fs["VIA.unhold"](END);`, `any gI = GEN(FN); gI.next(); reg.fs["VIA.hold"](gI);`, `reg.fs["VIA.hold"](GEN(FN));`, `reg.fs["VIA.unhold"](END);`, `reg.fs["VIA.run"](func(): any { return reg.fs["VIA.unhold"](END); });`,
		`any gI = GEN(FN); reg.log.push("${[1, 2].map(func(int x): any { return END(gI); })}");`,
	}
	generators, enders := []string{"gen", "guarded", "deferred", "nested", "mapped", "kept", "taken"}, []string{"step", "shut", "leave", "drain"}
	for _, route := range stepped {
		routes = append(routes, route, route)
	}
	count := 6 + r.Intn(10)
	home, calls := make([]string, count), make([]string, count)
	for i := range count {
		home[i] = files[r.Intn(len(files))]
		if i > 0 {
			parent := max(0, i-1-r.Intn(3))
			route := strings.NewReplacer("FN", fmt.Sprintf(`reg.fs["f%d"]`, i), "VIA", files[r.Intn(len(files))],
				"GEN", fmt.Sprintf(`reg.fs["%s.%s"]`, files[r.Intn(len(files))], generators[r.Intn(len(generators))]),
				"END", fmt.Sprintf(`reg.fs["%s.%s"]`, files[r.Intn(len(files))], enders[r.Intn(len(enders))]), "gI", fmt.Sprintf("g%d", i)).Replace(routes[r.Intn(len(routes))])
			calls[parent] += fmt.Sprintf("    %s reg.log.push(\"after f%d ${c}\"); c = c + 1;\n", route, i)
		}
	}
	home[0] = "main"
	bodies, setups := map[string]string{}, map[string]string{}
	for i := range count {
		throw := ""
		if i > 2 && r.Intn(8) == 0 {
			throw = "    throw RuntimeError(\"thrown\");\n"
		}
		bodies[home[i]] += fmt.Sprintf("func f%d(): any {\n    c = c * 2 + %d; reg.log.push(\"f%d ${c}\");\n%s%s    return %d;\n}\n", i, i%5+1, i, calls[i], throw, i)
		setups[home[i]] += fmt.Sprintf("    reg.fs[\"f%d\"] = f%d;\n", i, i)
	}
	sources := map[string]string{"reg.gb": "module reg;\nexport dict<string, any> fs = {};\nexport list<string> log = [];\nexport list<any> held = [];\n"}
	main := ""
	for _, file := range files {
		body := strings.ReplaceAll(callTreeHelpers, "MOD", file) + bodies[file] + "EXPORT func setup(): void {\n" + setups[file] + "    reg.fs[\"" + file + ".st\"] = Box.st;\n    reg.fs[\"" + file + ".ds\"] = Box.ds;\n"
		for _, helper := range []string{"run", "drun", "arun", "gen", "box", "each", "safe", "guarded", "deferred", "nested", "mapped", "kept", "taken", "step", "shut", "leave", "drain", "astep", "hold", "unhold"} {
			body += fmt.Sprintf("    reg.fs[\"%s.%s\"] = %s;\n", file, helper, helper)
		}
		body += "}\nEXPORT func cur(): int { return c; }\n"
		if file == "main" {
			main = "import async; import collections; import io; import ma; import mb; import mc; import reg;\n" + strings.ReplaceAll(body, "EXPORT ", "")
			continue
		}
		sources[file+".gb"] = "module " + file + ";\nimport collections;\nimport reg;\n" + strings.ReplaceAll(body, "EXPORT", "export")
	}
	starts := []string{"go();", "await async.run(go);", "func g(): generator<int> { go(); yield 1; go(); }\nfor (x in g()) {}", `reg.fs["ma.run"](go);`}
	main += "setup(); ma.setup(); mb.setup(); mc.setup();\nfunc go(): void { try { f0(); } catch (Error e) { reg.log.push(\"top ${c}\"); } }\n" + starts[r.Intn(len(starts))] +
		"\ngo();\nwhile (reg.held.length() > 0) { try { reg.held.pop().close(); } catch (Error e) { reg.log.push(\"held ${c}\"); } }\nfor (line in reg.log) { io.println(line); }\nio.println(\"${cur()} ${ma.cur()} ${mb.cur()} ${mc.cur()}\");\n"
	return sources, main
}
