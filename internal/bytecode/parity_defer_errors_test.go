package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const deferErrorsDonor = `module deferrdonor;
import io;
func boom(string m): void { throw ValueError(m); }
export func cleanup(): void {
    defer io.println("donor last");
    defer boom("donor second");
    defer boom("donor first");
}
export func failing(): void {
    defer io.println("donor other");
    defer boom("donor defer");
    throw TypeError("donor original");
}
`

func TestParityAllDefersRunAfterOneThrows(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deferrdonor.gb"), []byte(deferErrorsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import deferrdonor;
func boom(string m): void { throw ValueError(m); }
func report(callable f): void {
    try { f(); } catch (Error e) { io.println("caught ${typeof(e)}: ${e.message}"); }
}
func two(): void {
    defer io.println("two last");
    defer boom("two second");
    defer boom("two first");
    io.println("two body");
}
func inflight(): void {
    defer io.println("inflight other");
    defer boom("inflight defer");
    throw TypeError("inflight original");
}
func fault(): void {
    defer io.println("fault other");
    defer boom("fault defer");
    let z = 0;
    io.println(1 / z);
}
func inner(): void {
    defer boom("inner defer");
    throw TypeError("inner original");
}
func outer(): void {
    defer io.println("outer other");
    defer boom("outer defer");
    inner();
}
func returning(): int {
    defer boom("returning defer");
    return 7;
}
func caller(): void {
    defer io.println("caller defer runs last");
    try { returning(); } catch (ValueError e) { io.println("caller caught ${e.message}"); }
    io.println("caller after");
}
func gen(): generator<int> {
    defer io.println("gen other");
    defer boom("gen defer");
    yield 1;
    yield 2;
}
class Res {
    func Res() {
        defer io.println("ctor other");
        defer boom("ctor defer");
    }
}
class Base {
    func use(): int {
        defer io.println("method other");
        defer boom("method defer");
        return 1;
    }
}
class Sub extends Base {
}
async func task(): int {
    defer io.println("async other");
    defer boom("async defer");
    return 1;
}
func cb(int x): int {
    defer io.println("cb other ${x}");
    defer boom("cb defer ${x}");
    return x;
}
report(two);
report(inflight);
report(fault);
report(outer);
caller();
report(func(): void { for (v in gen()) { io.println(v); } });
report(func(): void { for (v in gen()) { break; } });
report(func(): void { Res(); });
report(func(): void { Sub().use(); });
report(func(): void { await task(); });
report(func(): void { [1, 2].map(cb); });
report(deferrdonor.cleanup);
report(deferrdonor.failing);
`)
	want := "two body\ntwo last\ncaught ValueError: two first\n" +
		"inflight other\ncaught TypeError: inflight original\n" +
		"fault other\ncaught RuntimeError: decimal division by zero\n" +
		"outer other\ncaught TypeError: inner original\n" +
		"caller caught returning defer\ncaller after\ncaller defer runs last\n" +
		"1\n2\ngen other\ncaught ValueError: gen defer\n" +
		"gen other\ncaught ValueError: gen defer\n" +
		"ctor other\ncaught ValueError: ctor defer\n" +
		"method other\ncaught ValueError: method defer\n" +
		"async other\ncaught ValueError: async defer\n" +
		"cb other 1\ncaught ValueError: cb defer 1\n" +
		"donor last\ncaught ValueError: donor first\n" +
		"donor other\ncaught TypeError: donor original\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
