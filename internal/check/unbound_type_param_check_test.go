package check

import (
	"path/filepath"
	"testing"
)

func TestCheckAcceptsUnboundTypeParameterInstanceofAndCasts(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `class Item {}
class Box<T> {
    func pick(any v): ?T {
        if (v instanceof T) {
            T t = v;
            return t;
        }
        return null;
    }
}
interface Holder<T> {
    func hold(any v): any { return v as T; }
    func accepts(any v): bool { return v instanceof T; }
}
class Raw<T> implements Holder<T> {}
class IntHolder implements Holder<int> {}
let a = Box().pick(Item());
let b = Raw().hold(Item());
let c = Raw().accepts(Item());
let d = IntHolder().accepts(5);
`
	_, diags := Source(file, src, classCheckOpts(dir))
	for _, d := range diags {
		t.Fatalf("unexpected diagnostic: %v", d)
	}
}
