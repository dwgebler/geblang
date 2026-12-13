package desugar

import "testing"

func TestArrowsTypeElementsWithNestedAnyOrUnions(t *testing.T) {
	cases := []struct {
		name   string
		source string
		want   string
	}{
		{"dict with any values", "list<dict<string, any>> xs = [];\nxs.map((x) => x.length());\n", "dict<string, any>"},
		{"list of any lists", "list<list<any>> xs = [];\nxs.map((x) => x.length());\n", "list<any>"},
		{"union element", "list<int | string> xs = [];\nxs.map((x) => \"${x}\");\n", "int | string"},
		{"nullable union element", "list<?int | string> xs = [];\nxs.map((x) => x ?? 0);\n", "?int | string"},
		{"union inside a dict", "list<dict<string, int | bool>> xs = [];\nxs.map((x) => x.length());\n", "dict<string, int | bool>"},
		{"method result of a local class", "class Box {\n    func items(): list<dict<string, any>> { return []; }\n}\nBox().items().filter((x) => x.length() > 0);\n", "dict<string, any>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			program := parseProgram(t, tc.source)

			// Act
			err := Arrows(program)

			// Assert
			if err != nil {
				t.Fatal(err)
			}
			if got := firstArrowParamType(t, program).String(); got != tc.want {
				t.Fatalf("arrow parameter type = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestArrowsLeaveTopLevelAnyElementsUntyped(t *testing.T) {
	// Arrange
	program := parseProgram(t, "list<any> xs = [];\nxs.map((x) => x);\n")

	// Act
	err := Arrows(program)

	// Assert
	if err == nil {
		t.Fatal("want an error for an arrow parameter over list<any>")
	}
}

func TestInferredDeclTypesKeepNestedAny(t *testing.T) {
	// Arrange
	program := parseProgram(t, "dict<string, any> d = {};\nlet e = d;\n")

	// Act
	types := InferredDeclTypes(program, nil)

	// Assert
	if got := types["e"]; got == nil || got.String() != "dict<string, any>" {
		t.Fatalf("e typed as %v, want dict<string, any>", got)
	}
}
