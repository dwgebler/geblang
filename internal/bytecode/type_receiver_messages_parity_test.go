package bytecode_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"geblang/internal/native"
)

func typeReceiverMethodNames() []string {
	set := map[string]bool{}
	for _, methods := range native.PrimitiveMethods {
		for _, m := range methods {
			set[m] = true
		}
	}
	for _, m := range native.PrimitiveConversionMethods {
		set[m] = true
	}
	names := make([]string, 0, len(set))
	for m := range set {
		names = append(names, m)
	}
	slices.Sort(names)
	return names
}

func TestTypeReceiver_EveryPrimitiveMethodNameAtEveryArity_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	var src strings.Builder
	var want strings.Builder
	src.WriteString("import io;\nany t = typeof(1);\n")
	for _, name := range typeReceiverMethodNames() {
		for arity := 0; arity <= 3; arity++ {
			args := strings.TrimSuffix(strings.Repeat("1, ", arity), ", ")
			fmt.Fprintf(&src, "try { t.%s(%s); io.println(\"ran\"); } catch (Error e) { io.println(e.message); }\n", name, args)
			fmt.Fprintf(&want, "unknown method Type.%s\n", name)
		}
	}

	// Act
	ev, vm := parityOutputs(t, src.String())

	// Assert
	if ev != vm || ev != want.String() {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestTypeValueTypeSelector_IsTypeOfTheValueParity(t *testing.T) {
	// Arrange
	source := `import io;
class Foo {}
any t = typeof(1);
any s = string;
func viaParam(any x): string { return "${x.type}"; }
io.println("${t.type} ${typeof(1).type} ${s.type} ${t.type.type} ${viaParam(int)} ${viaParam(typeof("x"))}");
io.println("${int.type} ${string.type} ${Foo.type} ${viaParam(Foo)} ${typeof(t)}");
`

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	if ev != vm || ev != "Type Type Type Type Type Type\nint string Foo Foo Type\n" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}

func TestStringAndBytesNamespaces_UnknownFunctionWithoutImportParity(t *testing.T) {
	// Arrange
	source := `import io;
func side(): int { io.println("evaluated"); return 1; }
try { string.nosuch(side()); } catch (Error e) { io.println(e.message); }
try { string.length(); } catch (Error e) { io.println(e.message); }
try { bytes.nosuch(side()); } catch (Error e) { io.println(e.message); }
try { int.nosuch(side()); } catch (Error e) { io.println(e.message); }
io.println(string.compare("a", "b"));
`

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	want := "unknown function string.nosuch\nunknown function string.length\nunknown function bytes.nosuch\nevaluated\nunknown method Type.nosuch\n-1\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
