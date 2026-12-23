package bytecode_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
)

func TestTypeValue_TypeNamespaceStaticCalledOnTypeValue_IsUnknownMethodParity(t *testing.T) {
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
				fmt.Fprintf(&src, "try { %s.%s(\"a\", \"b\"); io.println(\"ran\"); } catch (Error e) { io.println(e.message); }\n", receiver, name)
				fmt.Fprintf(&want, "unknown method Type.%s\n", name)
			}
		}
	}
	src.WriteString("io.println(string.compare(\"a\", \"b\"));\nio.println(bytes.fromHex(\"00\").toHex());\n")
	want.WriteString("-1\n00\n")

	// Act
	ev, vm := parityOutputs(t, src.String())

	// Assert
	if ev != vm || ev != want.String() {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
