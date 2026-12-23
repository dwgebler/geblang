package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityConversionMethods_RejectNonPrimitiveReceivers(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor := `module convdonor;
export func mf(): int { return 1; }
export class Base { func m(): int { return 1; } }
`
	if err := os.WriteFile(filepath.Join(dir, "convdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import convdonor;
func f(): int { return 1; }
class C { func m(): int { return 1; } static func s(): int { return 1; } }
class Sub extends convdonor.Base {}
list<any> values = [f, C().m, C.s, (int x) => x, convdonor.mf, Sub().m, io.println, [1].push, int];
for (v in values) {
    for (call in [
        func(): any { return v.toInt(); },
        func(): any { return v.toBool(); },
        func(): any { return v.toDecimal(); },
        func(): any { return v.toFloat(); },
        func(): any { return v.toString(); },
        func(): any { return v.toDecimal(2); },
        func(): any { return v.toInt(16); }
    ]) {
        try {
            io.println(call());
        } catch (RuntimeError e) {
            io.println(e.message);
        }
    }
}
any n = [1];
try { n.toInt(); } catch (TypeError e) { io.println(e.message); }
io.println(n.toString());
`
	var want string
	for _, typeName := range []string{"func", "func", "func", "func", "func", "func", "func", "func", "Type"} {
		for _, method := range []string{"toInt", "toBool", "toDecimal", "toFloat", "toString", "toDecimal", "toInt"} {
			want += "unknown method " + typeName + "." + method + "\n"
		}
	}
	want += "cannot cast list to int\n[1]\n"

	// Act
	eval, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
