package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const decoratedLocationDonor = `module locdonor;
import reflect;
export func wrap(any fn): any {
    return (int x) => fn(x) * 10;
}
@wrap
export func w(int x): int { return x; }
export class K {
    @wrap
    func m(int x): int { return x; }
    @wrap
    static func sm(int x): int { return x; }
}
export func whereW(): any { return reflect.location(w); }
export func whereK(): any { return reflect.location(K); }
`

const decoratedLocationSource = `import io;
import reflect;
import locdonor as D;
from locdonor import w, K;
func wrap(any fn): any {
    return (int x) => fn(x) * 10;
}
func wrapD(any fn): any {
    return () => { fn(); };
}
func keep(any fn): any { return fn; }
@wrap
func dw(int x): int { return x; }
@keep
func kept(int x): int { return x; }
class C {
    @wrap
    func m(int x): int { return x; }
    @wrap
    static func sm(int x): int { return x; }
    @wrapD
    func ~C() {}
}
func show(any loc): void { io.println("${loc["line"]}:${loc["column"]}"); }
any v = dw;
show(reflect.location(dw));
show(reflect.location(v));
show(reflect.location(kept));
show(reflect.location(C().m));
show(reflect.location(C.sm));
show(reflect.location(reflect.method(C, "m")));
show(reflect.location(reflect.method(C(), "m")));
show(reflect.location(reflect.staticMethod(C, "sm")));
show(reflect.location(reflect.method(C, "~C")));
show(reflect.location(reflect.function("dw")));
let lam = (int a) => a;
show(reflect.location(lam));
show(reflect.location(w));
show(reflect.location(D.w));
show(reflect.location(K().m));
show(reflect.location(K.sm));
show(reflect.location(reflect.method(K, "m")));
show(D.whereW());
show(D.whereK());
`

func TestParityReflectLocationOfDecoratedValues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "locdonor.gb"), []byte(decoratedLocationDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, decoratedLocationSource)
	want := "6:12\n6:12\n15:1\n6:12\n6:12\n6:12\n6:12\n6:12\n9:12\n6:12\n36:11\n" +
		"4:12\n4:12\n4:12\n4:12\n4:12\n4:12\n8:8\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
