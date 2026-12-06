package semantic_test

import (
	"strings"
	"testing"
)

func TestEnumAndInterfaceCastDunderReturnsAreChecked(t *testing.T) {
	for _, src := range []string{
		"enum Mode {\n    On;\n    func __string(): int { return 1; }\n}\n",
		"export enum Mode {\n    On;\n    func __bool(): string { return \"x\"; }\n}\n",
		"interface Named {\n    func __string(): int { return 1; }\n}\n",
		"export interface Named {\n    func __int(): string;\n}\n",
		"interface Named {\n    func __decimal();\n}\n",
	} {
		found := false
		for _, d := range analyzeInput(t, src) {
			found = found || strings.Contains(d.Message, "must declare return type")
		}
		if !found {
			t.Fatalf("expected a cast-dunder return diagnostic for:\n%s", src)
		}
	}
	valid := "enum Mode {\n    On;\n    func __string(): string { return \"m\"; }\n}\ninterface Named {\n    func __string(): string { return \"n\"; }\n    func __int(): int;\n}\n"
	for _, d := range analyzeInput(t, valid) {
		if strings.Contains(d.Message, "must declare return type") {
			t.Fatalf("well-typed cast dunder rejected: %s", d.Message)
		}
	}
}
