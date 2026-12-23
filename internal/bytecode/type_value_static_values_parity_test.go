package bytecode_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
)

func TestTypeValue_TypeNamespaceStaticReadFromTypeValue_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	var src strings.Builder
	var want strings.Builder
	src.WriteString("import io;\n")
	samples := map[string]string{"string": `"x"`, "bytes": `bytes.fromString("x")`}
	symbols := evaluator.NativeModuleSymbols()
	var types []string
	for module := range symbols {
		if native.IsPrimitiveType(module) {
			types = append(types, module)
		}
	}
	slices.Sort(types)
	for _, typeName := range types {
		sample, ok := samples[typeName]
		if !ok {
			t.Fatalf("no sample value for type namespace %s", typeName)
		}
		fmt.Fprintf(&src, "any named_%s = %s;\nany of_%s = typeof(%s);\n", typeName, typeName, typeName, sample)
		var names []string
		for name := range symbols[typeName] {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			for _, receiver := range []string{"named_" + typeName, "of_" + typeName} {
				fmt.Fprintf(&src, "try { let h = %s.%s; io.println(\"read\"); } catch (Error e) { io.println(e.message); }\n", receiver, name)
				fmt.Fprintf(&want, "unknown method Type.%s\n", name)
			}
			fmt.Fprintf(&src, "try { let h = %s.%s; io.println(\"read\"); } catch (Error e) { io.println(e.message); }\n", typeName, name)
			want.WriteString("read\n")
		}
	}
	src.WriteString("let cmp = string.compare;\nio.println(cmp(\"a\", \"b\"));\nio.println([65].map(string.fromCodePoint));\n")
	want.WriteString("-1\n[\"A\"]\n")

	// Act
	ev, vm := parityOutputs(t, src.String())

	// Assert
	if ev != vm || ev != want.String() {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestTypeValue_StaticReadFromTypeValueAcrossModules_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module tvstatics;
export any held = string;
export func give(): any { return bytes; }
export func readIn(any t): string {
    try {
        let h = t.compare;
        return "read";
    } catch (Error e) {
        return e.message;
    }
}
export func bare(): int {
    let h = string.compare;
    return h("a", "b");
}
`
	if err := os.WriteFile(filepath.Join(dir, "tvstatics.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import tvstatics as tv;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (Error e) {
        io.println(e.message);
    }
}
class K {
    func held(any t): any { return t.compare; }
    func bare(): int {
        let h = string.compare;
        return h("b", "a");
    }
}
show(func(): any { return tv.held.compare; });
show(func(): any { return tv.give().fromHex; });
show(func(): any { return tv.readIn(string); });
show(func(): any { return tv.bare(); });
show(func(): any { return K().held(string); });
show(func(): any { return K().bare(); });
show(func(): any { any t = string; return t?.compare; });
`
	want := "unknown method Type.compare\nunknown method Type.fromHex\nunknown method Type.compare\n-1\n" +
		"unknown method Type.compare\n1\nunknown method Type.compare\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
