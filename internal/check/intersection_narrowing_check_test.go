package check

import (
	"path/filepath"
	"testing"
)

func TestCheckInstanceofIntersectionNarrowingIsNotAnAliasName(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.gb")
	src := `interface A { func a(): int; }
interface B { func b(): int; }
class C implements A, B { func a(): int { return 1; } func b(): int { return 2; } }
type AB = A & B;
func viaAlias(?A v): A {
    if (v instanceof AB) {
        return v;
    }
    return C();
}
func viaNullableAlias(?A v): int {
    if (v instanceof ?AB) {
        return 1;
    }
    return 0;
}
func inline(?A v): A {
    if (v instanceof A & B) {
        A kept = v;
        return kept;
    }
    return C();
}
let r = [viaAlias(C()), inline(C())];
let n = viaNullableAlias(null);
`
	_, diags := Source(file, src, classCheckOpts(dir))
	for _, d := range diags {
		t.Fatalf("unexpected diagnostic: %v", d)
	}
}
