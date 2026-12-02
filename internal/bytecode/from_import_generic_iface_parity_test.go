package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const fromImportGenericIfaceDonor = `module ghd;
export interface Holder<T> { func get(): T; }
export interface SubHolder<T> extends Holder<T> { func more(): T; }
export class Impl implements Holder<string> { func get(): string { return "impl"; } }
export class IntImpl implements Holder<int> { func get(): int { return 7; } }
`

const fromImportGenericIfaceSource = `import io;
import ghd as G;
from ghd import Holder, Impl, IntImpl, SubHolder;
from ghd import Holder as H2;
class Local implements Holder<string> { func get(): string { return "hi"; } }
class Local2 implements H2<string> { func get(): string { return "h2"; } }
class Sub implements SubHolder<string> { func get(): string { return "sub"; } func more(): string { return "m"; } }
class Kid extends Local {}
class Box { Holder<string> h; func Box(Holder<string> h) { this.h = h; } }
func takes(Holder<string> h): string { return h.get(); }
func takes2(H2<string> h): string { return h.get(); }
func takes3(G.Holder<string> h): string { return h.get(); }
func ret(): Holder<string> { return Kid(); }
io.println(takes(Local()));
io.println(takes2(Local()));
io.println(takes3(Local2()));
io.println(takes(Impl()));
io.println(takes(Sub()));
io.println(ret().get());
Holder<string> d = Local2();
io.println(d.get());
Box b = Box(Sub());
b.h = Impl();
io.println(b.h.get());
try { any bad = IntImpl(); takes(bad); io.println("accepted"); } catch (TypeError e) { io.println(e.message); }
`

func TestParityFromImportedGenericInterfaceAtCompileTimeChecks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ghd.gb"), []byte(fromImportGenericIfaceDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, fromImportGenericIfaceSource)
	want := "hi\nhi\nh2\nimpl\nsub\nhi\nh2\nimpl\n" +
		"takes expects Holder<string> for parameter 'h', got IntImpl\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
