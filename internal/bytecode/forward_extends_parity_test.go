package bytecode_test

import "testing"

const forwardExtendsSource = `import io;
import reflect;
class Late extends Base {
    func Late() { parent("late"); }
    func f(): string { return this.tag + " " + this.g(); }
}
try { io.println(Late().f()); } catch (Error e) { io.println(e.message); }
try { io.println(Base("x").g()); } catch (Error e) { io.println(e.message); }
interface Wide extends Narrow {
    func wide(): string { return "wide " + this.narrow(); }
}
class Impl implements Wide {}
class Base implements Wide {
    string tag;
    func Base(string tag) { this.tag = tag; }
    func g(): string { return "g"; }
}
interface Narrow {
    func narrow(): string { return "narrow"; }
}
let late = Late();
io.println(late.f() + "|" + late.wide());
io.println(Impl().wide());
io.println(late instanceof Base);
io.println(late instanceof Narrow);
io.println(reflect.className(reflect.parentClass(Late)));
`

func TestParityForwardExtendsWithinModule(t *testing.T) {
	ev, vm := parityOutputs(t, forwardExtendsSource)
	want := "late g\n\"Base\" is not declared\nlate g|wide narrow\nwide narrow\ntrue\ntrue\nBase\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityForwardExtendsInImportedModule(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"fwd_donor.gb": `module fwd_donor;
export class Late extends Base {
    func who(): string { return "late " + this.base(); }
}
export interface Wide extends Narrow {}
export class Base implements Wide {
    func base(): string { return "base"; }
}
export interface Narrow {
    func narrow(): string { return "narrow"; }
}
`})
	source := `import io;
import fwd_donor as fd;
class Local extends fd.Late {}
io.println(fd.Late().who() + "|" + Local().who() + "|" + Local().narrow());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "late base|late base|narrow\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
