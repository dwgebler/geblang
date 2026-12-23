package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityLocalInterfaceCall_ReportsNotCallable(t *testing.T) {
	cases := map[string]string{
		"top level":  "interface Local { func f(): int; }\nLocal();\n",
		"in func":    "interface Local { func f(): int; }\nfunc g(): void { Local(); }\n",
		"in method":  "interface Local { func f(): int; }\nclass C { func g(): void { Local(); } }\n",
		"assigned":   "interface Local { func f(): int; }\nlet r = Local();\n",
		"named args": "interface Local { func f(): int; }\nLocal(a: 1);\n",
		"spread":     "interface Local { func f(): int; }\nlist<int> xs = [1];\nLocal(...xs);\n",
		"deferred":   "interface Local { func f(): int; }\nfunc g(): void { defer Local(); }\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			want := "Local is not callable"

			// Act
			eval, vm := parityModuleErrors(t, map[string]string{}, source)

			// Assert
			if !strings.Contains(eval, want) || !strings.Contains(vm, want) || strings.Contains(vm, "unknown bytecode function") {
				t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
			}
		})
	}
}

func TestParityImportedInterfaceCall_ReportsNotCallable(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"shapes.gb": "module shapes;\nexport interface Shape { func area(): int; }\n",
	}
	main := `import io;
import shapes;
import shapes as sh;
from shapes import Shape;
from shapes import Shape as S;
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
io.println(attempt(func(): any { return shapes.Shape(); }));
io.println(attempt(func(): any { return sh.Shape(); }));
io.println(attempt(func(): any { return Shape(); }));
io.println(attempt(func(): any { return S(); }));
`
	want := "RuntimeError: shapes.Shape is not callable\n" +
		"RuntimeError: sh.Shape is not callable\n" +
		"RuntimeError: Shape is not callable\n" +
		"RuntimeError: S is not callable\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
