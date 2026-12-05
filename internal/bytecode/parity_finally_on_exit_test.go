package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const finallyExitDonor = `module finally_exit_donor;
import io;
import sys;

export func bail(int n): void { sys.exit(n); }

export func guarded(int n): void {
    try { sys.exit(n); } finally { io.println("donor finally"); }
}

export class Res {
    func __exit(): void { io.println("donor exit hook"); }
}
`

func TestParityFinallyRunsOnSysExit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "finally_exit_donor.gb"), []byte(finallyExitDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, source, want string
		code               int
	}{
		{"direct", `import sys; import io;
try { io.println("body"); sys.exit(3); } finally { io.println("finally"); }
io.println("after");`, "body\nfinally\n", 3},
		{"called function", `import sys; import io;
func quit(): void { sys.exit(4); }
func f(): void { try { quit(); } finally { io.println("f finally"); } }
try { f(); } finally { io.println("top finally"); }`, "f finally\ntop finally\n", 4},
		{"nested", `import sys; import io;
try { try { sys.exit(5); } finally { io.println("inner"); } } finally { io.println("outer"); }`, "inner\nouter\n", 5},
		{"method", `import sys; import io;
class C { func run(): void { try { sys.exit(6); } finally { io.println("method finally"); } } }
C().run();`, "method finally\n", 6},
		{"constructor", `import sys; import io;
class C { func C() { try { sys.exit(26); } finally { io.println("ctor finally"); } } }
try { C(); } finally { io.println("outer finally"); }`, "ctor finally\nouter finally\n", 26},
		{"generator", `import sys; import io;
func gen(): generator<int> { try { yield 1; sys.exit(7); } finally { io.println("gen finally"); } }
for (x in gen()) { }`, "gen finally\n", 7},
		{"async", `import sys; import io;
async func work(): int { try { sys.exit(8); } finally { io.println("async finally"); } return 1; }
try { await work(); } catch (RuntimeError e) { io.println(e.message); }
io.println("after");`, "async finally\nasync function attempted to exit with code 8\nafter\n", 0},
		{"finally exits again", `import sys; import io;
try { sys.exit(9); } finally { io.println("finally"); sys.exit(10); }`, "finally\n", 10},
		{"finally throws", `import sys; import io;
try { try { sys.exit(14); } finally { throw ValueError("x"); } } catch (ValueError e) { io.println("caught ${e.message}"); }
io.println("after");`, "caught x\nafter\n", 0},
		{"finally before defers", `import sys; import io;
defer io.println("top defer");
func f(): void { defer io.println("f defer"); try { defer io.println("defer in try"); sys.exit(11); } finally { io.println("finally"); } }
f();`, "finally\ndefer in try\nf defer\ntop defer\n", 11},
		{"catch does not catch", `import sys; import io;
func f(): void { try { sys.exit(12); } catch (Error e) { io.println("caught Error"); } catch (any e) { io.println("caught any"); } finally { io.println("finally"); } }
f(); io.println("after");`, "finally\n", 12},
		{"exit in catch", `import sys; import io;
try { throw ValueError("v"); } catch (ValueError e) { io.println("catch"); sys.exit(24); } finally { io.println("finally"); }`, "catch\nfinally\n", 24},
		{"native callback", `import sys; import io;
try { [1, 2].map(func(int x): int { sys.exit(25); return x; }); } finally { io.println("finally"); }`, "finally\n", 25},
		{"deferred exit", `import sys; import io;
func f(): void { defer (func(): void { sys.exit(31); })(); }
try { f(); } finally { io.println("finally"); }`, "finally\n", 31},
		{"try inside finally", `import sys; import io;
try { sys.exit(32); } finally { try { throw ValueError("inner"); } catch (ValueError e) { io.println("inner caught"); } io.println("finally done"); }`, "inner caught\nfinally done\n", 32},
		{"loop", `import sys; import io;
for (i in [1, 2, 3]) { try { if (i == 2) { sys.exit(28); } } finally { io.println("finally ${i}"); } }`, "finally 1\nfinally 2\n", 28},
		{"with exit hook", `import sys; import io;
class R { func __exit(): void { io.println("exit hook"); } }
func f(): void { with (r = R()) { sys.exit(17); } }
f();`, "exit hook\n", 17},
		{"with exit hook throws", `import sys; import io;
class R { func __exit(): void { throw ValueError("cleanup"); } }
try { with (r = R()) { sys.exit(27); } } catch (ValueError e) { io.println("caught ${e.message}"); }
io.println("after");`, "caught cleanup\nafter\n", 0},
		{"cross-module exit", `import io; import finally_exit_donor as donor;
try { donor.bail(20); } finally { io.println("main finally"); }`, "main finally\n", 20},
		{"cross-module finally", `import io; import finally_exit_donor as donor;
try { donor.guarded(21); } finally { io.println("main finally"); }`, "donor finally\nmain finally\n", 21},
		{"cross-module with", `import sys; import finally_exit_donor as donor;
with (r = donor.Res()) { sys.exit(22); }`, "donor exit hook\n", 22},
	}
	for _, c := range cases {
		evOut, evCode, vmOut, vmCode := exitParityOutputs(t, dir, c.source)
		if evOut != c.want || evCode != c.code {
			t.Fatalf("%s evaluator: exit %d output %q, want exit %d output %q", c.name, evCode, evOut, c.code, c.want)
		}
		if vmOut != c.want || vmCode != c.code {
			t.Fatalf("%s vm: exit %d output %q, want exit %d output %q", c.name, vmCode, vmOut, c.code, c.want)
		}
	}
}
