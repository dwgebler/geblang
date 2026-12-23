package check

import (
	"path/filepath"
	"testing"
)

func TestCheck_ClassValueHeldInVariable_ReachesStaticMembers(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	source := `class Base {
    static int count = 3;
    static func make(): string { return "made"; }
    func inst(): string { return "i"; }
}
class Kid extends Base {}
func run(): string {
    let x = Base;
    let k = Kid;
    x.count = 5;
    return x.make() + k.make() + "${x.count}";
}
func viaInstance(Base b): string {
    return b.make();
}
`

	// Act
	_, diags := Source(filepath.Join(dir, "main.gb"), source, classCheckOpts(dir))

	// Assert
	if len(diags) != 1 || diags[0].Line != 14 || diags[0].Message != "Base.make is a static method; call it as Base.make" {
		t.Fatalf("diagnostics: %v", diags)
	}
}
