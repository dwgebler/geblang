package bytecode_test

import (
	"fmt"
	"strings"
	"testing"

	"geblang/internal/bytecode"
)

const leaseDonor = `module lease_donor;
import async;
import io;

int counter = 0;
string trail = "";
any stored = null;

export func get(int a): int { return a + 1; }
export func none(): int { return 42; }
export func six(int a, int b, int c, int d, int e, int f): int { return a + b + c + d + e + f; }
export func twice(float x): float { return x + x; }
export func plus(decimal d): decimal { return d + 0.5; }
export func scaled(int a, int factor = 10): int { return a * factor; }
export func summed(int... xs): int {
    int s = 0;
    for (x in xs) {
        s = s + x;
    }
    return s;
}
export func ident<T>(T v): T { return v; }
export async func later(int v): int { return v * 2; }
export func counting(int n): any {
    for (int i = 0; i < n; i++) {
        yield i;
    }
}
export func depth(int n): int {
    if (n == 0) {
        return 0;
    }
    return 1 + depth(n - 1);
}
export func bump(): int {
    counter = counter + 1;
    return counter;
}
export func count(): int { return counter; }
export func failAfterWrite(int v): int {
    counter = counter + v;
    throw ValueError("fail ${v}");
}
export func deferred(bool fail): int {
    defer func() { trail = trail + "d"; }();
    trail = trail + "b";
    if (fail) {
        throw ValueError("deferred");
    }
    return 1;
}
export func trailText(): string { return trail; }
export func register(any f): void { stored = f; }
export func fire(): int { return stored() as int; }
export func bumpInTask(): int {
    return async.await(async.run(func(): int { counter = counter + 1; return counter; })) as int;
}
export func bumpInGenerator(): any {
    counter = counter + 1;
    yield counter;
}
func first(int v): int { return v + 100; }
func second(int v): int { return v + 200; }
export any handler = first;
export func swapHandler(): void { handler = second; }
export func doubled(any f): any { return func(int v): int { return (f(v) as int) * 2; }; }
@doubled
export func decorated(int v): int { return v + 1; }

export class Res {
    string name;
    func Res(string name) { this.name = name; }
    func ~Res() { io.println("~" + this.name); }
}
export func makeRes(string name): string {
    let r = Res(name);
    return r.name;
}
`

const leaseRelay = `module lease_relay;
import lease_donor as donor;

export func relaySum(int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) {
        total = total + donor.get(i);
    }
    return total;
}
export func relayBumps(int n): int {
    for (int i = 0; i < n; i++) {
        donor.bump();
    }
    return donor.count();
}
`

func TestParityLeasedModuleCalls(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_donor.gb": leaseDonor, "lease_relay.gb": leaseRelay})
	live, taken := bytecode.ModuleLeases("lease_donor", "lease_relay")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_donor as donor;
import lease_relay as relay;

int total = 0;
for (int i = 0; i < 20; i++) {
    total = total + donor.get(i) + donor.none();
}
io.println(total);
io.println(donor.six(1, 2, 3, 4, 5, 6));
io.println("${donor.twice(3)} ${typeof(donor.twice(3))}");
io.println("${donor.plus(2)} ${typeof(donor.plus(2))}");
io.println("${donor.scaled(3)} ${donor.scaled(3, 2)}");
io.println("${donor.summed()} ${donor.summed(1, 2, 3)}");
io.println("${donor.ident("x")} ${donor.ident(4)}");
io.println(await donor.later(4));
io.println(donor.decorated(5));
int seen = 0;
for (v in donor.counting(4)) {
    seen = seen + v;
}
io.println(seen);
io.println(donor.depth(300));
for (int i = 0; i < 2; i++) {
    try {
        donor.get("x" as any);
    } catch (Error e) {
        io.println(e.message);
    }
}
for (int i = 0; i < 5; i++) {
    donor.bump();
}
io.println(donor.count());
io.println(donor.bumpInTask());
for (v in donor.bumpInGenerator()) {
    io.println(v);
}
io.println(donor.count());
try {
    donor.failAfterWrite(10);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(donor.count());
io.println(donor.bump());
io.println(donor.deferred(false));
try {
    donor.deferred(true);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(donor.deferred(false));
io.println(donor.trailText());
donor.register(func(): int {
    donor.bump();
    return donor.bump();
});
io.println(donor.fire());
io.println(donor.fire());
io.println(donor.count());
io.println(donor.handler(1));
donor.swapHandler();
io.println(donor.handler(2));
io.println(relay.relaySum(10));
io.println(relay.relayBumps(3));
io.println(donor.bump());
io.println(donor.makeRes("a"));
io.println(donor.makeRes("b"));
io.println(donor.trailText());
`)
	want := "1050\n21\n6 float\n2.5 decimal\n30 6\n0 6\nx 4\n8\n12\n6\n300\n" +
		"get expects int for parameter 'a', got string\nget expects int for parameter 'a', got string\n" +
		"5\n6\n7\n7\nfail 10\n17\n18\n1\ndeferred\n1\nbdbdbd\n20\n22\n22\n101\n202\n55\n25\n26\na\nb\nbdbdbd\n~b\n~a\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	if got, _ := bytecode.ModuleLeases("lease_donor", "lease_relay"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
	if _, total := bytecode.ModuleLeases("lease_donor", "lease_relay"); total <= taken {
		t.Fatal("no call took a leased worker")
	}
}

func TestParityLeasedWorkersCapPerCaller(t *testing.T) {
	files, names := map[string]string{}, []string{}
	var source strings.Builder
	source.WriteString("import io;\n")
	for i := 0; i < 10; i++ {
		names = append(names, fmt.Sprintf("lease_cap%d", i))
		files[fmt.Sprintf("lease_cap%d.gb", i)] = fmt.Sprintf("module lease_cap%d;\nexport func f(int a): int { return a + %d; }\n", i, i)
		fmt.Fprintf(&source, "import lease_cap%d;\n", i)
	}
	source.WriteString("int total = 0;\nfor (int round = 0; round < 3; round++) {\n")
	for i := 0; i < 10; i++ {
		fmt.Fprintf(&source, "    total = total + lease_cap%d.f(round);\n", i)
	}
	source.WriteString("}\nio.println(total);\n")
	dir := writeParityModules(t, files)
	live, taken := bytecode.ModuleLeases(names...)
	ev, vm := parityOutputsModulesDir(t, dir, source.String())
	if ev != "165\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	if _, total := bytecode.ModuleLeases(names...); total-taken != 8 {
		t.Fatalf("one caller took %d leases, want the cap of 8", total-taken)
	}
	if got, _ := bytecode.ModuleLeases(names...); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}

func TestParityLeasedCallsFromConcurrentTasks(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_donor.gb": leaseDonor, "lease_relay.gb": leaseRelay})
	live, _ := bytecode.ModuleLeases("lease_donor", "lease_relay")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import lease_donor as donor;
import lease_relay as relay;

let tasks = [];
for (int t = 0; t < 16; t++) {
    tasks.push(async.run(func(): int {
        int s = 0;
        for (int i = 0; i < 200; i++) {
            s = s + donor.get(i);
            donor.bump();
        }
        return s + relay.relaySum(10);
    }));
}
int total = 0;
for (task in tasks) {
    total = total + (async.await(task) as int);
}
io.println(total);
io.println(donor.count() > 0);
`)
	if ev != "322480\ntrue\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	if got, _ := bytecode.ModuleLeases("lease_donor", "lease_relay"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}
