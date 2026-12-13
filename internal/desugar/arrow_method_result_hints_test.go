package desugar

import "testing"

const stackSource = "class Stack<T> {\n    list<T> items = [];\n    func push(T item): Stack<T> { this.items.push(item); return this; }\n    func all(): list<T> { return this.items; }\n}\n"

func TestArrowsTypeFromLocalMethodResult(t *testing.T) {
	// Arrange
	program := parseProgram(t, stackSource+"let s = Stack<string>();\ns.push(\"a\").all().map((x) => x.upper());\n")

	// Act
	err := Arrows(program)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := firstArrowParamType(t, program).String(); got != "string" {
		t.Fatalf("arrow parameter type = %q, want string", got)
	}
}

func TestArrowsBindGenericFieldType(t *testing.T) {
	// Arrange
	program := parseProgram(t, stackSource+"Stack<int> s = Stack<int>();\ns.items.map((x) => x + 1);\n")

	// Act
	err := Arrows(program)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got := firstArrowParamType(t, program).String(); got != "int" {
		t.Fatalf("arrow parameter type = %q, want int", got)
	}
}

func TestInferredDeclTypesLeaveMethodCallResultsDynamic(t *testing.T) {
	// Arrange
	program := parseProgram(t, stackSource+"let s = Stack<string>();\nlet u = s.push(\"a\");\n")

	// Act
	types := InferredDeclTypes(program, nil)

	// Assert
	if _, typed := types["u"]; typed {
		t.Fatalf("u typed as %s, want dynamic", types["u"])
	}
	if got := types["s"]; got == nil || got.String() != "Stack<string>" {
		t.Fatalf("s typed as %v, want Stack<string>", got)
	}
}
