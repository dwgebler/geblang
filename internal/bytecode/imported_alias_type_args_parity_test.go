package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeArgs_ImportedAliasesAsExplicitTypeArguments_BindTheirTargetParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"aliaslib.gb": `module aliaslib;
export type Num = int;
export func id<T>(T x): T { return x; }
export class Holder<T> {
    T v;
    func Holder(T v) { this.v = v; }
    static func make<U>(U x): U { return x; }
}
`,
		"aliasdefs.gb": `module aliasdefs;
import aliaslib;
export type Num = int;
export class Pt {
    int x;
    func Pt(int x) { this.x = x; }
}
export type P = Pt;
export type IntHolder = aliaslib.Holder<int>;
export type Chain = aliaslib.Num;
export type Lst = list<Num>;
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := `import io;
import reflect;
import aliaslib as lib;
import aliasdefs as m;
from aliasdefs import Num, P, Pt, IntHolder, Chain, Lst;
class Local<T> {
    T v;
    func Local(T v) { this.v = v; }
}
func lid<T>(T x): T { return x; }
type LN = lib.Num;
type LH = lib.Holder<Num>;
io.println(lib.id<Num>(1));
io.println(lib.id<lib.Num>(2));
io.println(lib.Holder.make<Num>(3));
io.println(lib.Holder.make<lib.Num>(4));
io.println("${lib.Holder<Num>(5).v} ${reflect.typeBindings(lib.Holder<lib.Num>(5))}");
io.println(lib.id<P>(Pt(6)).x);
io.println(lib.id<m.P>(m.Pt(7)).x);
io.println(lib.id<IntHolder>(lib.Holder<int>(8)).v);
io.println(lib.id<Chain>(9) + lib.id<m.Chain>(10));
io.println(lib.id<LN>(11) + lid<Num>(12) + lid<lib.Num>(13));
io.println("${reflect.typeBindings(Local<m.Num>(14))} ${reflect.typeBindings(lib.Holder<Chain>(15))}");
io.println(lib.id<Lst>([16]));
io.println(lib.id<LH>(lib.Holder<int>(17)).v);
io.println("${reflect.typeBindings(lib.Holder<P>(Pt(1)))} ${reflect.typeBindings(lib.Holder<LH>(lib.Holder<int>(1)))}");
try { lib.id<Num>("x"); } catch (TypeError e) { io.println(e.message); }
try { lib.id<P>(1); } catch (TypeError e) { io.println(e.message); }
try { lib.id<Lst>(["a"]); } catch (TypeError e) { io.println(e.message); }
`
	want := "1\n2\n3\n4\n5 {\"T\": \"int\"}\n6\n7\n8\n19\n36\n{\"T\": \"int\"} {\"T\": \"int\"}\n[16]\n17\n" +
		"{\"T\": \"aliasdefs.Pt\"} {\"T\": \"aliaslib.Holder<int>\"}\n" +
		"id expects int for parameter 'x', got string\n" +
		"id expects aliasdefs.Pt for parameter 'x', got int\n" +
		"id expects list<int> for parameter 'x', got list (element at index 0 is string)\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
