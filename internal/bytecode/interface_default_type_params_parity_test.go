package bytecode_test

import "testing"

const interfaceDefaultTypeParamsSource = `import io;
class P {}
interface Holder<T> {
    func hold(any v): any { return v as T; }
    func is(any v): bool { return v instanceof T; }
    func typed(T v): any { return v; }
    func own<U>(any v): any { return v as U; }
    func viaClosure(any v): any { let f = func(any x): any { return x as T; }; return f(v); }
}
class Raw<T> implements Holder<T> {}
class IntH implements Holder<int> {}
class Ren<Z> implements Holder<Z> {}
class Two<A, B> implements Holder<B> {}
class Clash<T> implements Holder<int> {}
class SubRaw<Q> extends Raw<Q> {}
type IntHolder = Holder<int>;
class ViaAlias implements IntHolder {}
func show(string label, func f): void {
    try { io.println(label + " " + "${f()}"); } catch (TypeError e) { io.println(label + " rejected: " + e.message); }
}
show("raw", func(): any { return typeof(Raw().hold(P())); });
show("raw bound", func(): any { return typeof(Raw<int>().hold(P())); });
show("intH", func(): any { return typeof(IntH().hold(P())); });
show("intH ok", func(): any { return IntH().hold(5); });
show("ren", func(): any { return typeof(Ren().hold(P())); });
show("ren bound", func(): any { return typeof(Ren<int>().hold(P())); });
show("two", func(): any { return typeof(Two<P, int>().hold(P())); });
show("two ok", func(): any { return typeof(Two<int, P>().hold(P())); });
show("clash", func(): any { return typeof(Clash<P>().hold(P())); });
show("subraw", func(): any { return typeof(SubRaw().hold(P())); });
show("subraw bound", func(): any { return typeof(SubRaw<int>().hold(P())); });
show("alias", func(): any { return typeof(ViaAlias().hold(P())); });
show("closure", func(): any { return typeof(Raw().viaClosure(P())); });
show("closure bound", func(): any { return typeof(IntH().viaClosure(P())); });
show("own", func(): any { return typeof(Raw().own(P())); });
show("is raw", func(): any { return Raw().is(P()); });
show("is raw null", func(): any { return Raw().is(null); });
show("is intH", func(): any { return IntH().is(P()); });
show("is intH 5", func(): any { return IntH().is(5); });
show("typed intH", func(): any { return IntH().typed(P()); });
show("typed raw", func(): any { return typeof(Raw().typed(P())); });
`

func TestParityInterfaceDefaultResolvesTypeParametersThroughImplementer(t *testing.T) {
	ev, vm := parityOutputs(t, interfaceDefaultTypeParamsSource)
	want := "raw P\nraw bound rejected: cannot cast P to int\nintH rejected: cannot cast P to int\nintH ok 5\n" +
		"ren P\nren bound rejected: cannot cast P to int\ntwo rejected: cannot cast P to int\ntwo ok P\n" +
		"clash rejected: cannot cast P to int\nsubraw P\nsubraw bound rejected: cannot cast P to int\n" +
		"alias rejected: cannot cast P to int\nclosure P\nclosure bound rejected: cannot cast P to int\n" +
		"own rejected: cannot cast P to U\nis raw true\nis raw null false\nis intH false\nis intH 5 true\n" +
		"typed intH rejected: IntH.typed expects int for parameter 'v', got P\ntyped raw P\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityCrossModuleInterfaceDefaultTypeParameters(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"hdonor.gb": `module hdonor;
export interface Holder<T> {
    func hold(any v): any { return v as T; }
    func is(any v): bool { return v instanceof T; }
}
export class DRaw<T> implements Holder<T> {}
export class DInt implements Holder<int> {}
export type IntHolder = Holder<int>;
`})
	source := `import io;
import hdonor as hd;
from hdonor import Holder;
class P {}
class Raw<T> implements hd.Holder<T> {}
class IntH implements hd.Holder<int> {}
class Ren<Z> implements Holder<Z> {}
class ViaAlias implements hd.IntHolder {}
class SubD<Q> extends hd.DRaw<Q> {}
func show(string label, func f): void {
    try { io.println(label + " " + "${f()}"); } catch (TypeError e) { io.println(label + " rejected: " + e.message); }
}
show("raw", func(): any { return typeof(Raw().hold(P())); });
show("raw bound", func(): any { return typeof(Raw<int>().hold(P())); });
show("intH", func(): any { return typeof(IntH().hold(P())); });
show("ren", func(): any { return typeof(Ren().hold(P())); });
show("ren bound", func(): any { return typeof(Ren<int>().hold(P())); });
show("alias", func(): any { return typeof(ViaAlias().hold(P())); });
show("draw", func(): any { return typeof(hd.DRaw().hold(P())); });
show("dint", func(): any { return typeof(hd.DInt().hold(P())); });
show("subd", func(): any { return typeof(SubD().hold(P())); });
show("subd bound", func(): any { return typeof(SubD<int>().hold(P())); });
show("is raw", func(): any { return Raw().is(P()); });
show("is intH", func(): any { return IntH().is(P()); });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "raw P\nraw bound rejected: cannot cast P to int\nintH rejected: cannot cast P to int\n" +
		"ren P\nren bound rejected: cannot cast P to int\nalias rejected: cannot cast P to int\n" +
		"draw P\ndint rejected: cannot cast P to int\nsubd P\nsubd bound rejected: cannot cast P to int\n" +
		"is raw true\nis intH false\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
