package bytecode_test

import "testing"

const enumUnknownMethodArgsPrelude = `func side(string tag): int {
    io.println("eval ${tag}");
    return 1;
}
func run(string label, func(): void body): void {
    try {
        body();
        io.println("${label}: no error");
    } catch (Error e) {
        io.println("${label}: ${e.message}");
    }
}
`

const enumUnknownMethodArgsCalls = `any unit = Color.Red;
any payload = Shape.Circle(1);
any backed = Code.A;
any colorType = Color;
run("unit positional", func(): void { unit.nosuch(side("a")); });
run("unit named", func(): void { unit.nosuch(a: side("b")); });
run("unit mixed", func(): void { unit.nosuch(side("c"), b: side("d")); });
run("payload named", func(): void { payload.nosuch(a: side("e")); });
run("backed named", func(): void { backed.nosuch(a: side("f")); });
run("enum type named", func(): void { colorType.nosuch(a: side("g")); });
run("enum type values named", func(): void { colorType.values(a: side("h")); });
`

const enumUnknownMethodArgsWant = `eval a
unit positional: unknown method Color.nosuch
eval b
unit named: unknown method Color.nosuch
eval c
eval d
unit mixed: unknown method Color.nosuch
eval e
payload named: unknown method Shape.nosuch
eval f
backed named: unknown method Code.nosuch
eval g
enum type named: named arguments are only supported for Geblang functions and methods
eval h
enum type values named: named arguments are only supported for Geblang functions and methods
`

const enumUnknownMethodArgsEnums = `enum Color { Red, Green }
enum Shape { Circle(int), Square(int) }
enum Code: int { A = 1, B = 2 }
`

func TestEnumUnknownMethod_EvaluatesArgumentsInOrderParity(t *testing.T) {
	// Arrange
	source := "import io;\n" + enumUnknownMethodArgsEnums + enumUnknownMethodArgsPrelude + enumUnknownMethodArgsCalls

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	if ev != vm || ev != enumUnknownMethodArgsWant {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestEnumUnknownMethod_ImportedEnumEvaluatesArgumentsInOrderParity(t *testing.T) {
	// Arrange
	donor := "module enumdonor;\nexport enum Color { Red, Green }\nexport enum Shape { Circle(int), Square(int) }\nexport enum Code: int { A = 1, B = 2 }\n"
	source := "import io;\nfrom enumdonor import Color, Shape, Code;\n" + enumUnknownMethodArgsPrelude + enumUnknownMethodArgsCalls

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"enumdonor.gb": donor}, source)

	// Assert
	if ev != vm || ev != enumUnknownMethodArgsWant {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
