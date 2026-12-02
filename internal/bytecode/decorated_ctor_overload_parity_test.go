package bytecode_test

import "testing"

const decoratedCtorOverloadSource = `import io;
import json;
func tag(any f): any { return func(any ...a): any { return f(...a); }; }
class Base {
    @tag func Base() { io.println("Base()"); }
    @tag func Base(int b) { io.println("Base(int)"); }
}
class Child extends Base { func Child() { io.println("Child"); } }
class Inherits extends Base {}
Child();
Inherits();
any baseCls = Base;
baseCls();
baseCls(4);
any inheritsCls = Inherits;
inheritsCls();
class Explicit { @tag func Explicit(int v) { io.println("Explicit"); } }
class Implicit extends Explicit {}
Implicit();
any implicitCls = Implicit;
implicitCls();
io.println("skipped");
class Pt {
    int x;
    @tag func Pt(int x) { this.x = x; }
}
Pt p = json.parseAs("{\"x\": 5}", Pt);
io.println(p.x);
`

func TestParityDecoratedConstructorOverloadsUseDeclaredSignature(t *testing.T) {
	ev, vm := parityOutputs(t, decoratedCtorOverloadSource)
	want := "Base()\nChild\nBase()\nBase()\nBase(int)\nBase()\nskipped\n5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityDecoratedConstructorOverloadsUseDeclaredSignatureCrossModule(t *testing.T) {
	donor := `module decorated_ctor_donor;
import io;
export func tag(any f): any { return func(any ...a): any { return f(...a); }; }
export class Base {
    @tag func Base() { io.println("Base()"); }
    @tag func Base(int b) { io.println("Base(int)"); }
}
export class Explicit { @tag func Explicit(int v) { io.println("Explicit"); } }
`
	main := `import io;
import decorated_ctor_donor;
class Child extends decorated_ctor_donor.Base { func Child() { io.println("Child"); } }
class Inherits extends decorated_ctor_donor.Base {}
class Implicit extends decorated_ctor_donor.Explicit {}
Child();
Inherits();
any cls = Inherits;
cls();
Implicit();
io.println("done");
`
	ev, vm := parityModuleOutputs(t, map[string]string{"decorated_ctor_donor.gb": donor}, main)
	want := "Base()\nChild\nBase()\nBase()\ndone\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
