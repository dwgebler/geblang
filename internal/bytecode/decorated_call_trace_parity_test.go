package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const decoratedTraceLow = `module dtlow;
import io; import errors;
export func trail(Error e): string { string out = e.message; for (f in errors.frames(e)) { out += " ${f["function"]}:${f["line"]}"; } return out; }
export func seen(string at): string { try { throw ValueError(at); } catch (ValueError e) { io.println(trail(e)); } return at; }
export func wrap(func f): func { return func(any ...args): any { return f(...args); }; }
export func quiet(func f): func { return func(any ...args): any {
  return f(...args);
}; }
export func times(func f, int n): func { return func(any ...args): any { any r = null; for (int i = 0; i < n; i++) { r = f(...args); } return r; }; }
export func bare(func f): func { return f; }
export class Call { func f; func Call(func f) { this.f = f; } func __invoke(any ...args): any { return (this.f)(...args); } }
export func obj(func f): any { let c = Call(f); return func(any ...args): any { return c(...args); }; }
export class Open { func __enter(): Open { seen("enter"); return this; } func __exit(): void { seen("exit"); } func __contains(any k): bool { seen("in"); return true; } }
export class Kid extends Open { }
export class Wrapped { @wrap func m(int n): string { return seen("own m"); } @wrap static func s(): string { return seen("own s"); } }
export func local(any f): any { return f(); }
`

const decoratedTraceMid = `module dtmid;
import dtlow; from dtlow import wrap, quiet, times;
export class Mid extends dtlow.Wrapped { @wrap func k(): string { return this.m(1); } }
@wrap export func f(int n): string { return dtlow.seen("mid f"); }
@quiet @wrap export func g(): string { return f(2); }
`

const decoratedTraceProgram = `import io; import dtlow; import dtmid;
from dtlow import wrap, quiet, times, bare, obj;
@wrap func one(int a, int b = 2): string { return dtlow.seen("one"); }
@wrap @quiet func two(): string { return dtlow.seen("two"); }
@times(2) func rep(): string { return dtlow.seen("rep"); }
@bare func br(): string { return dtlow.seen("bare"); }
@obj func ob(): string { return dtlow.seen("obj"); }
@wrap func rec(int n): string { if (n == 0) { return dtlow.seen("rec"); } return rec(n - 1); }
@wrap func boom(): string { throw ValueError("boom"); }
@wrap func gen(): generator<int> { dtlow.seen("gen"); yield 1; }
@wrap async func task(): string { return dtlow.seen("task"); }
@wrap func gt<T>(T x): string { return dtlow.seen("generic"); }
class A {
  @wrap func m(int n): string { return dtlow.seen("m"); }
  @wrap @quiet func mm(): string { return this.m(1); }
  @wrap static func st(): string { return dtlow.seen("st"); }
  @wrap func __enter(): A { dtlow.seen("dec enter"); return this; }
  @wrap func __exit(): void { dtlow.seen("dec exit"); }
  @wrap func __add(any o): any { dtlow.seen("dec add"); return 1; }
}
class B extends A { }
class C { int x; @wrap func C() { this.x = 1; dtlow.seen("ctor"); } }
class D extends dtmid.Mid { @wrap func m(int n): string { return dtlow.seen("over"); } }
async func later(any f): any { return f(); }
func run(): void {
  one(1); one(b: 3, a: 1); two(); rep(); br(); ob(); rec(2);
  try { boom(); } catch (ValueError e) { io.println(dtlow.trail(e)); }
  for (x in gen()) { }
  await task();
  gt(1); gt<int>(1);
  A().m(1); A().mm(); A.st(); B().mm(); C();
  dtmid.f(1); dtmid.g(); dtmid.Mid().k(); dtmid.Mid().m(1); D().k(); dtlow.Wrapped.s();
  with (a = B()) {
    int q = 1;
  }
  A() + 1;
  with (o = dtlow.Kid()) {
    bool z = 1 in o;
  }
  [1].map(func(int i): string { return one(i); });
  [1].map(one);
  let h = A(); let hm = h.m; hm(1);
  dtlow.local(two); dtlow.local(func(): any { return two(); });
  await later(two); await later(func(): any { return rec(1); });
}
run();
two();
with (o = dtlow.Kid()) {
  two();
}
`

func TestParityTracesThroughImportedDecoratorsAndImplicitCalls(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	for name, source := range map[string]string{"dtlow.gb": decoratedTraceLow, "dtmid.gb": decoratedTraceMid} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, decoratedTraceProgram)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		"two seen:4 two:4 two:7 two:5 run:26 <top level>:46\n",
		"task seen:4 task:11 task:5 <top level>:0\n",
		"own m seen:4 m:15 Wrapped.m:5 k:3 Mid.k:5 run:32 <top level>:46\n",
		"dec add seen:4 __add:19 A.__add:5 run:36 <top level>:46\n",
		"in seen:4 Open.__contains:13 run:38 <top level>:46\n",
		"exit seen:4 Open.__exit:13 run:37 <top level>:46\n",
		"two seen:4 two:4 two:7 two:5 local:16 run:43 <top level>:46\n",
	} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

func TestParityUncaughtTraceOfImportedDecoratorAndExitHook(t *testing.T) {
	// Arrange
	modules := map[string]string{"dtlow": decoratedTraceLow}
	for name, program := range map[string]struct{ source, want string }{
		"decorated": {
			source: "import dtlow;\nfrom dtlow import wrap;\n@wrap func boom(): string { throw ValueError(\"b\"); }\nfunc go(): void { boom(); }\ngo();\n",
			want:   "  at go (line 4)\n  at <top level> (line 5)",
		},
		"exit hook": {
			source: "class Bad { func __exit(): void { throw ValueError(\"b\"); } }\nfunc go(): void {\n  with (b = Bad()) {\n    int n = 1;\n  }\n}\ngo();\n",
			want:   "  at Bad.__exit (line 1)\n  at go (line 3)\n  at <top level> (line 7)",
		},
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, program.source)

			// Assert
			if ev != vm {
				t.Fatalf("evaluator:\n%s\nvm:\n%s", ev, vm)
			}
			if !strings.Contains(vm, program.want) {
				t.Fatalf("missing %q in:\n%s", program.want, vm)
			}
		})
	}
}
