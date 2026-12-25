package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const decoratedNameCalls = `import io;
import async;

int wraps = 0;
int bodies = 0;

func counted(callable f): callable {
    return func(any ...args): any { wraps += 1; return f(...args); };
}

@counted func direct(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + direct(d - 1); }
@counted func named(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + named(extra: 1, d: d - 1); }
@counted func spread(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + spread(...[d - 1]); }
@counted func deferred(int d, int extra = 0): int { if (d > 0) { defer deferred(d - 1); } return d; }
@counted func value(int d, int extra = 0): int { let f = value; return d <= 0 ? 0 : 1 + f(d - 1); }
@counted func arrow(int d, int extra = 0): int { let f = (int n) => arrow(n); return d <= 0 ? 0 : 1 + f(d - 1); }
func helper(int d): int { return helped(d); }
@counted func helped(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + helper(d - 1); }
@counted func even(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + odd(d - 1); }
@counted func odd(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + even(d - 1); }
@counted func over(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + over(d - 1); }
@counted func over(string s, int extra = 0): int { return over(2); }
@counted func inTask(int d, int extra = 0): int {
    if (d <= 0) { return 0; }
    let t = async.run(func(): int { return inTask(d - 1); });
    return 1 + await t;
}
@counted async func later(int d, int extra = 0): int { return d <= 0 ? 0 : 1 + await later(d - 1); }
@counted func steps(int d, int extra = 0): generator<int> {
    yield d;
    if (d > 0) { for (x in steps(d - 1)) { yield x; } }
}
@counted func generic<T>(T d, int n): int { return n <= 0 ? 0 : 1 + generic<T>(d, n - 1); }
@memoize func fib(int n): int { bodies += 1; return n < 2 ? n : fib(n - 1) + fib(...[n - 2]); }

func report(string name, any result): void {
    io.println("${name} ${result} ${wraps}");
    wraps = 0;
}

report("direct", direct(3));
report("named", named(d: 3));
report("spread", spread(...[3]));
report("deferred", deferred(3));
report("value", value(3));
report("arrow", arrow(3));
report("helped", helped(3));
report("even", even(3));
report("over", over("x"));
report("inTask", inTask(3));
report("later", await later(3));
report("spreadLater", await later(...{"extra": 1, "d": 3}));
list<int> seen = [];
for (x in steps(...[3])) { seen.push(x); }
report("steps", seen);
report("generic", generic("x", 3));
report("fib", fib(25));
io.println("bodies ${bodies}");
report("callback", [3].map(func(int d): int { return direct(d); }));
report("again", direct(3));
`

const decoratedNameCallsWant = `direct 3 4
named 3 4
spread 3 4
deferred 3 4
value 3 4
arrow 3 4
helped 3 4
even 3 4
over 2 4
inTask 3 4
later 3 4
spreadLater 3 4
steps [3, 2, 1, 0] 4
generic 3 4
fib 75025 0
bodies 26
callback [3] 4
again 3 4
`

func TestDecoratedFunctionCalledByNameAlwaysRunsItsDecorator(t *testing.T) {
	ev, vm := parityOutputs(t, decoratedNameCalls)
	if ev != decoratedNameCallsWant {
		t.Fatalf("evaluator got:\n%s", ev)
	}
	if vm != decoratedNameCallsWant {
		t.Fatalf("vm got:\n%s", vm)
	}
}

func TestDecoratedFunctionCalledByNameFromACachedChunk(t *testing.T) {
	program := parser.New(lexer.New(decoratedNameCalls)).ParseProgram()
	chunk, err := bytecode.Compile(program, []byte(decoratedNameCalls), "parity")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	stored, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	loaded, err := bytecode.Decode(stored)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	var out bytes.Buffer
	if err := bytecode.NewVM(loaded, &out).Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.String() != decoratedNameCallsWant {
		t.Fatalf("got:\n%s", out.String())
	}
}

func TestDecoratedHooksAndParentMethodsRunTheirDecorators(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import async;

list<string> calls = [];

func traced(callable f, string tag): callable {
    return func(any ...args): any { calls.push(tag); return f(...args); };
}

class Base {
    static any stored = 0;
    int n = 0;
    func Base(int n) { this.n = n; }
    @traced("add") func __add(any o): any { return this.n + 1; }
    @traced("eq") func __eq(any o): bool { return false; }
    @traced("lt") func __lt(any o): bool { return true; }
    @traced("neg") func __neg(): any { return -this.n; }
    @traced("bitnot") func __bitnot(): any { return 2; }
    @traced("bitand") func __bitand(any o): any { return 3; }
    @traced("get") func __get(string k): any { return k; }
    @traced("set") func __set(string k, any v): void {}
    @traced("getStatic") static func __getStatic(string k): any { return k; }
    @traced("setStatic") static func __setStatic(string k, any v): void { Base.stored = v; }
    @traced("callStatic") static func __callStatic(string k, any args): any { return k; }
    @traced("rec") func rec(int d): int { return d <= 0 ? 0 : 1 + this.rec(d - 1); }
    @traced("srec") static func srec(int d): int { return d <= 0 ? 0 : 1 + Base.srec(...[d - 1]); }
    @traced("each") func each(int d): generator<int> { yield d; }
    @traced("later") async func later(int d): int { return d; }
}

class Child extends Base {
    func Child(int n) { parent(n); }
    func rec(int d): int { return 10 + parent.rec(d); }
    func each(int d): generator<int> { for (x in parent.each(d)) { yield x + 1; } }
    async func later(int d): int { return 1 + await parent.later(d); }
}

class Lazy {
    async func __add(any o): int { return 3; }
    func __neg(): generator<int> { yield 5; yield 6; }
}

func report(string name, any result): void {
    io.println("${name} ${result} ${calls.join(",")}");
    calls.clear();
}

for (v in [Base(1), Child(2)]) {
    report("add", v + 1);
    report("ne", v != 1);
    report("lt", v < 1);
    report("neg", -v);
    report("bitnot", ~v);
    report("bitand", v & 1);
    report("get", v.missing);
    v.missing = 3;
    report("set", 0);
    report("rec", v.rec(1));
    list<int> seen = [];
    for (x in v.each(4)) { seen.push(x); }
    report("each", seen);
    report("later", await v.later(5));
}
report("static get", Child.missing);
Child.missing = 7;
report("static set", Base.stored);
report("static call", Child.absent());
report("static rec", Child.srec(1));
let sum = Lazy() + 1;
io.println("${typeof(sum)} ${await sum}");
for (x in -Lazy()) { io.println(x); }
func plain(int a, int b): int { return a + b; }
async func plainLater(int a, int b): int { return a + b; }
func plainSteps(int a, int b): generator<int> { yield a; yield b; }
let task = plainLater(...[1, 2]);
io.println("${plain(...[1, 2])} ${typeof(task)} ${await task}");
for (x in plainSteps(...[1, 2])) { io.println(x); }
`)
	want := `add 2 add
ne true eq
lt true lt
neg -1 neg
bitnot 2 bitnot
bitand 3 bitand
get missing get
set 0 set
rec 1 rec,rec
each [4] each
later 5 later
add 3 add
ne true eq
lt true lt
neg -2 neg
bitnot 2 bitnot
bitand 3 bitand
get missing get
set 0 set
rec 21 rec,rec
each [5] each
later 6 later
static get missing getStatic
static set 7 setStatic
static call absent callStatic
static rec 1 srec,srec
Task 3
5
6
3 Task 3
1
2
`
	if ev != want {
		t.Fatalf("evaluator got:\n%s", ev)
	}
	if vm != want {
		t.Fatalf("vm got:\n%s", vm)
	}
}

func TestDecoratedExportsRunTheirDecoratorOnEveryCall(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": `module lib;
export int wraps = 0;
export func counted(callable f): callable {
    return func(any ...args): any { wraps += 1; return f(...args); };
}
@counted export func rec(int d): int { return d <= 0 ? 0 : 1 + rec(d - 1); }
@counted export func spread(int d): int { return d <= 0 ? 0 : 1 + spread(...[d - 1]); }
@counted export async func later(int d): int { return d <= 0 ? 0 : 1 + await later(d - 1); }
@counted export func steps(int d): generator<int> { yield d; if (d > 0) { for (x in steps(d - 1)) { yield x; } } }
@counted export func through(int d, callable f): int { return d <= 0 ? 0 : 1 + (f(d - 1) as int); }
export func count(): int { int n = wraps; wraps = 0; return n; }
export class Base {
    @counted func __add(any o): any { return 1; }
    @counted func __get(string k): any { return k; }
    @counted func rec(int d): int { return d <= 0 ? 0 : 1 + this.rec(d - 1); }
}
`}, `import io;
import lib;
from lib import rec;
class Child extends lib.Base { func rec(int d): int { return parent.rec(d); } }
io.println("${lib.rec(3)} ${lib.count()}");
io.println("${rec(3)} ${lib.count()}");
io.println("${lib.spread(...[3])} ${lib.count()}");
io.println("${await lib.later(3)} ${lib.count()}");
list<int> seen = [];
for (x in lib.steps(3)) { seen.push(x); }
io.println("${seen} ${lib.count()}");
func again(int d): int { return lib.through(d, again); }
io.println("${again(3)} ${lib.count()}");
for (v in [lib.Base(), Child()]) {
    io.println("${v + 1} ${lib.count()}");
    io.println("${v.missing} ${lib.count()}");
    io.println("${v.rec(2)} ${lib.count()}");
}
`)
	want := "3 4\n3 4\n3 4\n3 4\n[3, 2, 1, 0] 4\n3 4\n1 1\nmissing 1\n2 3\n1 1\nmissing 1\n2 3\n"
	if ev != want {
		t.Fatalf("evaluator got:\n%s", ev)
	}
	if vm != want {
		t.Fatalf("vm got:\n%s", vm)
	}
}
