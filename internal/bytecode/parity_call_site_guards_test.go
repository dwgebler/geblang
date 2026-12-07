package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

var callSiteGuardDonors = map[string]string{
	"guardbase.gb": `module guardbase;
export class Box {
    func get(): string { return "base"; }
    func call(): string { return this.get(); }
}
export class Leaf extends Box {
    func get(): string { return "leaf"; }
}
export func viaParam(Box b): string { return b.get(); }
`,
	"guardsub.gb": `module guardsub;
import guardbase;
export class Box extends guardbase.Box {
    func get(): string { return "sub"; }
}
`,
	"guardkeep.gb": `module guardkeep;
export let kept = [];
export let armed = [false];
`,
	"flaky.gb": `module flaky;
import guardkeep;
export class Box {
    func get(): string { return "flaky"; }
}
export func probe(Box b): string { return b.get(); }
init {
    guardkeep.kept.push(Box());
    if (!guardkeep.armed[0]) {
        guardkeep.armed[0] = true;
        throw ValueError("first load");
    }
}
`,
}

func writeCallSiteGuardDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range callSiteGuardDonors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityGuardedMethodSitesMissForOtherClasses(t *testing.T) {
	source := `import io;
import guardbase;
import guardsub;
import guardkeep;

class Local extends guardbase.Box {
    func get(): string { return "local"; }
}

for (int i = 0; i < 3; i++) {
    io.println(guardbase.Box().call() + " " + guardbase.Leaf().call() + " " + guardsub.Box().call() + " " + Local().call());
    io.println(guardbase.viaParam(guardsub.Box()) + " " + guardbase.viaParam(guardbase.Box()) + " " + guardbase.viaParam(Local()));
}
try {
    import flaky;
} catch (ValueError e) {
    io.println("caught ${e.message}");
}
try {
    import flaky;
    io.println(flaky.probe(guardkeep.kept[1]) + " " + flaky.probe(guardkeep.kept[0]));
} catch (Error e) {
    io.println("second ${e.class}: ${e.message}");
}
`
	want := "base leaf sub local\nsub base local\n" +
		"base leaf sub local\nsub base local\n" +
		"base leaf sub local\nsub base local\n" +
		"caught first load\nflaky flaky\n"
	ev, vm := parityOutputsModulesDir(t, writeCallSiteGuardDonors(t), source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityGuardedMethodSitesInIsolatedRequests(t *testing.T) {
	source := `import io;
import http;
import guardbase;

export class Counter {
    int n = 0;
    func Counter() {}
    func bump(): int {
        this.n = this.n + 1;
        return this.n;
    }
}

class Sub extends Counter {
    func bump(): int { return 100; }
}

let shared = Counter();
Counter other = Sub();
let boxes = [guardbase.Box(), guardbase.Leaf()];

func handler(dict<string, any> req): dict<string, any> {
    int a = shared.bump();
    int b = shared.bump();
    int c = other.bump();
    return {"status": 200, "body": "${a} ${b} ${c} ${boxes[0].call()} ${boxes[1].call()}", "headers": {}};
}

let server = http.listen("127.0.0.1:0", handler);
let base = "http://" + http.serverAddr(server);
io.println(http.get(base + "/").text());
io.println(http.get(base + "/").text());
http.close(server);
io.println("program ${shared.bump()} ${other.bump()}");
`
	want := "1 2 100 base leaf\n1 2 100 base leaf\nprogram 1 100\n"
	ev, vm := parityOutputsModulesDir(t, writeCallSiteGuardDonors(t), source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityClosureValueCalls(t *testing.T) {
	source := `import io;
import errors;

func adder(int base): callable {
    return func(int x): int { return x + base; };
}

func named(int x): int {
    if (x < 0) {
        throw ValueError("neg ${x}");
    }
    return x * 2;
}

func generic<T>(T v): callable {
    return func(T w): string { return "${v}${w}"; };
}

func deco(any f): any {
    return func(int x): int { return f(x) + 1000; };
}

@deco
func decorated(int x): int { return x; }

func run(callable f, int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) {
        total = total + f(i);
    }
    return total;
}

io.println(run(adder(1), 4));
io.println(run(named, 4));
io.println(run(decorated, 2));
io.println(run(func(int x): int { return x; }, 5));
callable g = generic<string>("a");
io.println(g("b"));
callable f = named;
try {
    f(-1);
} catch (ValueError e) {
    io.println("${e.message} ${errors.frames(e)[0]["function"]}");
}
callable lit = func(int x): int { if (x < 0) { throw ValueError("lit"); } return x; };
try {
    lit(-1);
} catch (ValueError e) {
    io.println("${e.message} ${errors.frames(e)[0]["function"]}");
}
`
	want := "10\n12\n2001\n10\nab\nneg -1 named\nlit <closure>\n"
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
