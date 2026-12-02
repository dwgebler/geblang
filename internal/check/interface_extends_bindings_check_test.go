package check

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckAcceptsTypeArgumentsThroughInterfaceExtends(t *testing.T) {
	dir := t.TempDir()
	donor := "module xbdonor;\nexport interface Holder<T> {\n    func take(T v): string { return \"took\"; }\n}\nexport interface Titled<A> extends Holder<A> {}\nexport type IntTitled = Titled<int>;\n"
	if err := os.WriteFile(filepath.Join(dir, "xbdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import xbdonor;
interface Holder<T> {
    func take(T v): string { return "took"; }
}
interface Named<N> {
    func named(N v): string { return "named"; }
}
interface Titled<A> extends Holder<A> {}
interface Both<X, Y> extends Titled<X>, Named<Y> {}
type IntHolder = Holder<int>;
interface Fixed extends IntHolder {}
interface Deep<D> extends xbdonor.Titled<D> {}
interface Aliased extends xbdonor.IntTitled {}
class IntT implements Titled<int> {}
class B implements Both<int, string> {}
class F implements Fixed {}
class D implements Deep<int> {}
class A implements Aliased {}
class Raw implements Titled {}
string a = IntT().take(1);
string b = B().named("x");
string c = F().take(2);
string d = D().take(3);
string e = A().take(4);
string f = Raw().take("anything");
`
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	if hasError(diags) {
		t.Fatalf("type arguments through interface extends must not be rejected: %v", diags)
	}
}
