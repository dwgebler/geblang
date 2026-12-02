package bytecode_test

import (
	"strings"
	"testing"
)

const transitiveDefaultsSource = `import io;
interface Named {
    func name(): string { return "named"; }
    func hi(): string { return "hi " + this.name(); }
}
interface Titled extends Named {
    func title(): string { return "title"; }
    func name(): string { return "titled"; }
}
interface Ranked extends Titled {
    func rank(): string { return "rank " + this.title(); }
}
interface Left extends Named { func side(): string { return "left"; } }
interface Right extends Named { func side(): string { return "right"; } }
class Person implements Titled {}
class Officer implements Ranked {}
class Spec implements Named, Titled {}
class Rev implements Titled, Named {}
class Diamond implements Left, Right {
    func side(): string { return "own"; }
}
class Heir extends Officer {}
enum Color implements Named, Titled { Red }
io.println(Person().hi() + "|" + Person().title());
io.println(Officer().rank() + "|" + Officer().hi());
io.println(Spec().hi() + "|" + Rev().hi());
io.println(Diamond().side() + "|" + Diamond().hi());
io.println(Heir().hi());
io.println(Color.Red.hi());
`

func TestParityInterfaceDefaultsInheritTransitively(t *testing.T) {
	ev, vm := parityOutputs(t, transitiveDefaultsSource)
	want := "hi titled|title\nrank title|hi titled\nhi titled|hi titled\nown|hi named\nhi titled\nhi titled\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityInheritedDefaultDiamondNeedsOverride(t *testing.T) {
	source := `import io;
interface Named { func name(): string { return "named"; } }
interface Left extends Named { func side(): string { return "left"; } }
interface Right extends Named { func side(): string { return "right"; } }
class Bad implements Left, Right {}
io.println(Bad().side());
`
	want := "class Bad inherits multiple defaults for side from Left and Right; class must override"
	_, _, evErr, vmErr := arrowOutputs(t, source)
	if evErr == nil || !strings.Contains(evErr.Error(), want) {
		t.Fatalf("evaluator error %v, want %q", evErr, want)
	}
	if vmErr == nil || !strings.Contains(vmErr.Error(), want) {
		t.Fatalf("vm error %v, want %q", vmErr, want)
	}
}

const transitiveDefaultsDonor = `module tdefs;
export interface Named {
    func name(): string { return "named"; }
    func hi(): string { return "hi " + this.name(); }
}
export interface Titled extends Named {
    func title(): string { return "title"; }
    func name(): string { return "titled"; }
}
export interface Left extends Named { func side(): string { return "left"; } }
export interface Right extends Named { func side(): string { return "right"; } }
export class Person implements Titled {}
`

func TestParityInterfaceDefaultsInheritAcrossModules(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"tdefs.gb": transitiveDefaultsDonor})
	source := `import io;
import tdefs;
interface Local extends tdefs.Named {
    func extra(): string { return "extra " + this.hi(); }
}
interface LocalOver extends tdefs.Titled {
    func name(): string { return "local"; }
}
class A implements tdefs.Titled {}
class B implements Local {}
class C implements LocalOver {}
class D implements tdefs.Named, tdefs.Titled {}
class Sub extends A {}
class Imported extends tdefs.Person {}
io.println(tdefs.Person().hi() + "|" + tdefs.Person().title());
io.println(A().hi() + "|" + A().title());
io.println(B().extra() + "|" + C().hi() + "|" + C().title());
io.println(D().hi() + "|" + Sub().hi() + "|" + Imported().hi());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "hi titled|title\nhi titled|title\nextra hi named|hi local|title\nhi titled|hi titled|hi titled\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, "import io;\nimport tdefs;\nclass Bad implements tdefs.Left, tdefs.Right {}\nio.println(Bad().side());\n")
	for name, err := range map[string]error{"evaluator": evErr, "vm": vmErr} {
		if err == nil || !strings.Contains(err.Error(), "class Bad inherits multiple defaults for side from") || !strings.Contains(err.Error(), "class must override") {
			t.Fatalf("%s error %v, want a multiple-defaults error", name, err)
		}
	}
}
