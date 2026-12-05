package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const nativeParentCtorLib = `module nplib;
import test;
export class LibCtor extends test.Test {
    int a;
    func LibCtor() { this.a = 10; }
}
export class LibNoCtor extends test.Test {
    int z = 9;
}
`

const nativeParentCtorMain = `import io;
import test;
import nplib;
class Own extends test.Test {
    int n;
    func Own() { this.n = 1; }
    @test
    func works(): void { this.assertEqual(1, this.n); }
}
class Explicit extends test.Test {
    int n;
    func Explicit() { parent(); this.n = 2; }
}
class Mid extends test.Test { int n = 3; }
class SubImplicit extends Mid { int m; func SubImplicit() { this.m = 4; } }
class SubExplicit extends Mid { int m; func SubExplicit() { parent(); this.m = 5; } }
class CrossCtor extends nplib.LibCtor { int m; func CrossCtor() { this.m = 6; } }
class CrossNoCtor extends nplib.LibNoCtor { int m; func CrossNoCtor() { this.m = 7; } }
class CrossExplicit extends nplib.LibNoCtor { int m; func CrossExplicit() { parent(); this.m = 8; } }
class CrossBare extends nplib.LibNoCtor { }
class WithArgs extends test.Test { func WithArgs() { parent(1); } }
io.println(Own().n);
io.println(Explicit().n);
SubImplicit si = SubImplicit();
io.println("${si.n} ${si.m}");
SubExplicit se = SubExplicit();
io.println("${se.n} ${se.m}");
CrossCtor cc = CrossCtor();
io.println("${cc.a} ${cc.m}");
CrossNoCtor cn = CrossNoCtor();
io.println("${cn.z} ${cn.m}");
CrossExplicit ce = CrossExplicit();
io.println("${ce.z} ${ce.m}");
io.println(CrossBare().z);
try { WithArgs(); } catch (Error e) { io.println(e.message); }
let r = test.run(Own);
io.println("${r["passed"]} ${r["failed"]}");
`

func TestParityConstructorUnderNativeParentClass(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nplib.gb"), []byte(nativeParentCtorLib), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, nativeParentCtorMain)
	want := "1\n2\n3 4\n3 5\n10 6\n9 7\n9 8\n9\nTest constructor expects no arguments\n1 0\n"
	if ev != want || vm != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
