package bytecode_test

import "testing"

const defaultLabelDonor = `module label_donor;
export interface Holder<T> {
    func typed(T x): T { return x; }
    func back(any x): T { return x; }
    func cast(any x): int { return x as int; }
}
export interface Doer {
    func typed(int x): int { return x * 2; }
    func outer(any x): int { return this.inner(x); }
    func inner(any x): int { return x as int; }
    func thrower(): int { throw Error("thrown"); }
    func viaHelper(): int { return this.thrower(); }
    func needs(int a, int b): int { return a + b; }
}
export interface SubDoer extends Doer {}
export class DonorDoer implements SubDoer {}
`

const defaultLabelProgram = `import io;
import label_donor as ld;
class IntH implements ld.Holder<int> {}
class Here implements ld.Doer {}
class Deep implements ld.SubDoer {}
class Below extends Here {}
interface LocalDoer extends ld.Doer {}
class ViaLocal implements LocalDoer {}
func show(callable f) {
    try { f(); } catch (Error e) {
        list<string> names = [];
        for (frame in e.stackTrace().toList()) {
            names.push(frame["function"]);
        }
        io.println(e.message + " @ " + names.join(","));
    }
}
any s = "s";
show(func() { IntH().typed(s); });
show(func() { IntH().back(s); });
show(func() { IntH().cast("abc"); });
show(func() { Here().typed(s); });
show(func() { Here().outer("abc"); });
show(func() { Here().viaHelper(); });
show(func() { Deep().typed(s); });
show(func() { Deep().viaHelper(); });
show(func() { Below().typed(s); });
show(func() { Below().viaHelper(); });
show(func() { ViaLocal().viaHelper(); });
show(func() { ld.DonorDoer().viaHelper(); });
`

func TestParityCrossModuleInterfaceDefaultNamesImplementer(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"label_donor.gb": defaultLabelDonor})
	ev, vm := parityOutputsModulesDir(t, dir, defaultLabelProgram)
	want := "IntH.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n" +
		"IntH.back expects int return, got string @ IntH.back,<closure>,show,<top level>\n" +
		"invalid integer literal \"abc\" @ IntH.cast,<closure>,show,<top level>\n" +
		"Here.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n" +
		"invalid integer literal \"abc\" @ Here.inner,Here.outer,<closure>,show,<top level>\n" +
		"thrown @ Here.thrower,Here.viaHelper,<closure>,show,<top level>\n" +
		"Deep.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n" +
		"thrown @ Deep.thrower,Deep.viaHelper,<closure>,show,<top level>\n" +
		"Here.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n" +
		"thrown @ Here.thrower,Here.viaHelper,<closure>,show,<top level>\n" +
		"thrown @ ViaLocal.thrower,ViaLocal.viaHelper,<closure>,show,<top level>\n" +
		"thrown @ DonorDoer.thrower,DonorDoer.viaHelper,<closure>,show,<top level>\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParitySameModuleInterfaceDefaultNamesImplementer(t *testing.T) {
	source := `import io;
interface Doer {
    func typed(int x): int { return x * 2; }
    func thrower(): int { throw Error("thrown"); }
    func viaHelper(): int { return this.thrower(); }
}
interface SubDoer extends Doer {}
class Here implements Doer {}
class Deep implements SubDoer {}
class Below extends Deep {}
func show(callable f) {
    try { f(); } catch (Error e) {
        list<string> names = [];
        for (frame in e.stackTrace().toList()) {
            names.push(frame["function"]);
        }
        io.println(e.message + " @ " + names.join(","));
    }
}
any s = "s";
show(func() { Here().typed(s); });
show(func() { Deep().viaHelper(); });
show(func() { Below().typed(s); });
`
	ev, vm := parityOutputs(t, source)
	want := "Here.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n" +
		"thrown @ Deep.thrower,Deep.viaHelper,<closure>,show,<top level>\n" +
		"Deep.typed expects int for parameter 'x', got string @ <closure>,show,<top level>\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
