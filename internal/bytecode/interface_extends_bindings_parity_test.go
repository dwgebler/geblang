package bytecode_test

import "testing"

const interfaceExtendsBindingsSource = `import io;
class P {}
interface Holder<T> {
    func take(T v): string { return "took"; }
    func hold(any v): any { return v as T; }
    func is(any v): bool { return v instanceof T; }
}
interface Named<N> {
    func named(N v): string { return "named"; }
}
interface Titled<A> extends Holder<A> {}
interface SubHolder<T> extends Holder<T> {}
interface Deep<D> extends Titled<D> {}
interface Both<X, Y> extends Holder<X>, Named<Y> {}
interface Swap<K, V> extends Both<V, K> {}
type HolderAlias = Holder;
type IntHolder = Holder<int>;
interface ViaAlias<A> extends HolderAlias<A> {}
interface Fixed extends IntHolder {}
class IntT implements Titled<int> {}
class DeepH implements SubHolder<int> {}
class Deeper implements Deep<int> {}
class B implements Both<int, string> {}
class S implements Swap<int, string> {}
class G<Q> implements Deep<Q> {}
class H extends G<int> {}
class VA implements ViaAlias<int> {}
class FX implements Fixed {}
class Raw implements Titled {}
func show(string label, func f): void {
    try { io.println(label + " " + "${f()}"); } catch (TypeError e) { io.println(label + " rejected: " + e.message); }
}
show("take ok", func(): any { return IntT().take(1); });
show("take", func(): any { return IntT().take(P()); });
show("hold", func(): any { return IntT().hold(P()); });
show("is", func(): any { return "${IntT().is(1)} ${IntT().is("x")}"; });
show("sub", func(): any { return DeepH().take("s"); });
show("deeper", func(): any { return Deeper().hold(P()); });
show("both take", func(): any { return B().take("s"); });
show("both named", func(): any { return B().named(1); });
show("swap take", func(): any { return S().take(1); });
show("swap named", func(): any { return S().named(1); });
show("generic", func(): any { return G<int>().take("s"); });
show("generic raw", func(): any { return G().take("s"); });
show("subclass", func(): any { return H().take("s"); });
show("alias", func(): any { return VA().take("s"); });
show("fixed", func(): any { return FX().take("s"); });
show("raw", func(): any { return Raw().take(P()); });
show("raw is", func(): any { return Raw().is("x"); });
`

func TestParityInterfaceExtendsBindsTypeArguments(t *testing.T) {
	ev, vm := parityOutputs(t, interfaceExtendsBindingsSource)
	want := "take ok took\n" +
		"take rejected: IntT.take expects int for parameter 'v', got P\n" +
		"hold rejected: cannot cast P to int\n" +
		"is true false\n" +
		"sub rejected: DeepH.take expects int for parameter 'v', got string\n" +
		"deeper rejected: cannot cast P to int\n" +
		"both take rejected: B.take expects int for parameter 'v', got string\n" +
		"both named rejected: B.named expects string for parameter 'v', got int\n" +
		"swap take rejected: S.take expects string for parameter 'v', got int\n" +
		"swap named named\n" +
		"generic rejected: G.take expects int for parameter 'v', got string\n" +
		"generic raw took\n" +
		"subclass rejected: G.take expects int for parameter 'v', got string\n" +
		"alias rejected: VA.take expects int for parameter 'v', got string\n" +
		"fixed rejected: FX.take expects int for parameter 'v', got string\n" +
		"raw took\n" +
		"raw is true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityCrossModuleInterfaceExtendsBindsTypeArguments(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"xbdonor.gb": `module xbdonor;
export interface Holder<T> {
    func take(T v): string { return "took"; }
    func hold(any v): any { return v as T; }
}
export interface Named<N> {
    func named(N v): string { return "named"; }
}
export interface Titled<A> extends Holder<A> {}
export interface Both<X, Y> extends Holder<X>, Named<Y> {}
export class DonorTitled implements Titled<int> {}
export type IntTitled = Titled<int>;
`})
	source := `import io;
import xbdonor as donor;
from xbdonor import Titled;
class P {}
interface Deep<D> extends donor.Titled<D> {}
interface Swap<K, V> extends donor.Both<V, K> {}
interface Fixed extends donor.IntTitled {}
class A implements donor.Titled<int> {}
class B implements Titled<int> {}
class C implements Deep<int> {}
class E implements Swap<int, string> {}
class F implements donor.IntTitled {}
class K implements Fixed {}
class Raw implements Deep {}
func show(string label, func f): void {
    try { io.println(label + " " + "${f()}"); } catch (TypeError e) { io.println(label + " rejected: " + e.message); }
}
show("a", func(): any { return A().take(P()); });
show("b", func(): any { return B().hold(P()); });
show("c", func(): any { return C().take("s"); });
show("e take", func(): any { return E().take(1); });
show("e named", func(): any { return E().named(1); });
show("f", func(): any { return F().take("s"); });
show("k", func(): any { return K().take("s"); });
show("k is", func(): any { return K() instanceof donor.Holder; });
show("raw", func(): any { return Raw().take(P()); });
show("donor", func(): any { return donor.DonorTitled().take("s"); });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "a rejected: A.take expects int for parameter 'v', got P\n" +
		"b rejected: cannot cast P to int\n" +
		"c rejected: C.take expects int for parameter 'v', got string\n" +
		"e take rejected: E.take expects string for parameter 'v', got int\n" +
		"e named named\n" +
		"f rejected: F.take expects int for parameter 'v', got string\n" +
		"k rejected: K.take expects int for parameter 'v', got string\n" +
		"k is true\n" +
		"raw took\n" +
		"donor rejected: DonorTitled.take expects int for parameter 'v', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
