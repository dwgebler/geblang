package bytecode_test

import "testing"

const generatorChainPrelude = `import io;
import async;
import collections;
import http;
import profile;

class Tree {
    list<Tree> kids = [];
    func add(Tree kid): Tree { this.kids.push(kid); return this; }
    func walk(): generator<int> { for (kid in this.kids) { for (v in kid.walk()) { yield v; } } yield 1; }
}
class Sub extends Tree { }
let tree = Sub();
for (i in 1..20) { tree = Sub().add(tree) as Sub; }

func numbers(): generator<int> { yield 1; yield 2; yield 3; }
func walk(int depth): generator<int> {
    if (depth == 0) { yield 1; return; }
    for (v in walk(depth - 1)) { yield v; }
}
func pass(generator<int> source): generator<int> { for (v in source) { yield v; } }
func held(int depth): generator<int> {
    if (depth == 0) { yield 1; return; }
    let inner = held(depth - 1);
    defer inner.close();
    inner.next();
    yield 1;
}
func pipeline(int depth, callable stage): any {
    any g = numbers();
    for (i in 1..depth) { g = stage(g); }
    return g;
}
int most = 0;
func watch(int i): void {
    if (i % 50 == 0) { int now = profile.memStats()["goroutines"]; if (now > most) { most = now; } }
}
func spin(int n, callable make): void {
    for (i in 1..n) { (make() as generator<int>).next(); watch(i); }
}
`

func TestDroppedGeneratorChains_StayBounded(t *testing.T) {
	cases := []struct{ name, body string }{
		{"recursion", "spin(2000, () => walk(20));"},
		{"tree of a subclass", "spin(2000, () => tree.walk());"},
		{"parameters", "spin(2000, () => pipeline(20, (generator<int> g) => pass(g)));"},
		{"locals with a defer", "spin(2000, () => held(20));"},
		{"generator expressions", "spin(2000, () => pipeline(20, (generator<int> g) => (x for x in g)));"},
		{"lazy collections", "spin(2000, () => pipeline(20, (generator<int> g) => pass(collections.lazyFilter(collections.lazyMap(g, (int x) => x), (int x) => true))));"},
		{"held by its own scope", "for (i in 1..30000) { let g = (x for x in [1, 2]); g.next(); watch(i); }"},
		{"tasks", "let tasks = [];\nfor (k in 1..4) { tasks.push(async.run(func(): void { spin(500, () => walk(20)); })); }\nfor (task in tasks) { await task; }"},
		{"isolated request", `let server = http.listen("127.0.0.1:0", func(http.Request request): http.Response { spin(2000, () => walk(20)); return http.response("${most}"); });
most = http.get("http://" + http.serverAddr(server)).text() as int;
http.close(server);`},
	}
	for _, c := range cases {
		ev, vm := parityOutputsStdlib(t, generatorChainPrelude+c.body+"\nio.println(most > 0 && most < 26000 ? \"bounded\" : \"${most}\");\n")
		if ev != "bounded\n" {
			t.Fatalf("%s: evaluator reached %s", c.name, ev)
		}
		if vm != "bounded\n" {
			t.Fatalf("%s: vm reached %s", c.name, vm)
		}
	}
}

func TestDroppedGeneratorChain_LeavesWhatAnotherHolderHas(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, generatorChainPrelude+`
int cleaned = 0;
func counting(): generator<int> { defer func(): void { cleaned += 1; }(); for (i in 1..5) { yield i; } }
let shared = [];
let calls = [];
func handing(generator<int> source): generator<int> {
    int seen = 0;
    calls.push(func(): string { seen += 1; return "${seen} ${source.next()}"; });
    for (v in source) { seen += 10; yield v; }
}
for (i in 1..300) {
    let inner = counting();
    let middle = i == 300 ? handing(pass(inner)) : pass(pass(inner));
    pass(middle).next();
    shared.push(inner);
}
profile.gc();
spin(300, () => walk(20));
profile.gc();
int sum = 0;
for (g in shared) { sum += (g as generator<int>).next(); }
io.println(sum);
let call = calls[0] as callable;
io.println(call());
io.println(call());
for (v in shared[299] as generator<int>) { io.println(v); }
io.println(cleaned);
for (g in shared) { (g as generator<int>).close(); }
io.println(cleaned);
call();
`)
	want := "600\n11 3\n12 4\n5\n1\n300\n"
	if ev != want {
		t.Fatalf("evaluator got %q", ev)
	}
	if vm != want {
		t.Fatalf("vm got %q", vm)
	}
}

func TestCrowdedGenerators_KeepTheirLocalsAcrossYields(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, generatorChainPrelude+`
class Box {
    int v = 0;
    func Box(int v) { this.v = v; }
    func add(int n): int { this.v += n; return this.v; }
    func items(): generator<any> {
        let self = this;
        int local = 10;
        func bump(int by_): int { local += by_; return local + self.v; }
        yield bump;
        yield self.add;
        yield (int x) => x * local;
        try {
            for (y in (z + local for z in [1, 2, 3])) { let twice = y * 2; yield y; yield twice; }
            throw RuntimeError("inner ${local}");
        } catch (RuntimeError e) {
            yield e.message;
        } finally {
            local += 100;
            yield "finally ${local}";
        }
        yield [k + local for k in numbers()];
    }
}
class SubBox extends Box { func SubBox(int v) { parent(v); } }
func run(): string {
    let out = [];
    let box = SubBox(3);
    for (v in box.items()) {
        if (v instanceof callable) { out.push((v as callable)(2)); out.push([5, 6].map(v as callable)); }
        else { out.push(v); }
    }
    out.push(box.v);
    return "${out}";
}
let alone = run();
let waiting = [];
for (i in 1..200) { let g = walk(1); g.next(); waiting.push(g); }
io.println(run());
let tasks = [];
for (i in 1..20) { tasks.push(async.run(run)); }
for (task in tasks) { if (await task != alone) { io.println("differs"); } }
for (g in waiting) { (g as generator<int>).close(); }
`)
	want := "[15, [20, 26], 5, [10, 16], 46, [115, 138], 24, 48, 25, 50, 26, 52, \"inner 23\", \"finally 123\", [124, 125, 126], 16]\n"
	if ev != want {
		t.Fatalf("evaluator got %q", ev)
	}
	if vm != want {
		t.Fatalf("vm got %q", vm)
	}
}
