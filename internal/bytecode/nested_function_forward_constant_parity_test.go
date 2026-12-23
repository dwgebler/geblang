package bytecode_test

import (
	"strings"
	"testing"
)

func TestNestedFunctionForwardDeclarationRejectsWrites(t *testing.T) {
	// Arrange
	cases := map[string]string{
		"assign":           "func outer(): int {\n    func first(): void { second = func(): int { return 3; }; }\n    func second(): int { return 2; }\n    first();\n    return second();\n}\n",
		"compound":         "func outer(): int {\n    func first(): void { second += 1; }\n    func second(): int { return 2; }\n    return second();\n}\n",
		"postfix":          "func outer(): int {\n    func first(): void { second++; }\n    func second(): int { return 2; }\n    return second();\n}\n",
		"closure":          "func outer(): int {\n    func first(): void { let f = func(): void { second = func(): int { return 3; }; }; f(); }\n    func second(): int { return 2; }\n    return second();\n}\n",
		"list_destructure": "func outer(): int {\n    func first(): void { let o = func(): int { return 3; }; [second, o] = [o, o]; }\n    func second(): int { return 2; }\n    return second();\n}\n",
		"dict_destructure": "func outer(): int {\n    func first(): void { {second} = {\"second\": func(): int { return 3; }}; }\n    func second(): int { return 2; }\n    return second();\n}\n",
		"method":           "class C {\n    func run(): int {\n        func first(): void { second = func(): int { return 3; }; }\n        func second(): int { return 2; }\n        return second();\n    }\n}\n",
		"constructor":      "class C {\n    func C() {\n        func first(): void { second = func(): int { return 3; }; }\n        func second(): int { return 2; }\n    }\n}\n",
		"nested_block":     "func outer(): int {\n    if (true) {\n        func first(): void { second = func(): int { return 3; }; }\n        func second(): int { return 2; }\n        return second();\n    }\n    return 0;\n}\n",
		"lambda_body":      "let g = func(): int {\n    func first(): void { second = func(): int { return 3; }; }\n    func second(): int { return 2; }\n    return second();\n};\n",
	}

	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			errs := constAnalyzerErrors(t, source)

			// Assert
			if len(errs) != 1 || errs[0] != `cannot assign to constant "second"` {
				t.Fatalf("want one const error, got %v", errs)
			}
		})
	}
}

func TestNestedFunctionForwardCallsAndShadowsMatchOnBothBackends(t *testing.T) {
	// Arrange
	source := `import io;
func outer(): string {
    func first(): int {
        let second = 10;
        second += 1;
        return second;
    }
    func viaSibling(): int { return second() + 1; }
    func second(): int { return 2; }
    return "${first()} ${viaSibling()} ${second()}";
}
io.println(outer());
`
	if errs := constAnalyzerErrors(t, source); len(errs) != 0 {
		t.Fatalf("analyzer errors: %v", errs)
	}

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	if ev != vm || strings.TrimSpace(ev) != "11 3 2" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
