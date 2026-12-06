package semantic_test

import (
	"strings"
	"testing"
)

func TestExportedClassCastDunderReturnsAreChecked(t *testing.T) {
	for _, src := range []string{
		"class Money {\n    func __string(): int { return 1; }\n}\n",
		"export class Money {\n    func __string(): int { return 1; }\n}\n",
		"module money;\nexport class Money {\n    func __int(): string { return \"1\"; }\n}\n",
	} {
		found := false
		for _, d := range analyzeInput(t, src) {
			found = found || strings.Contains(d.Message, "must declare return type")
		}
		if !found {
			t.Fatalf("expected a cast-dunder return diagnostic for:\n%s", src)
		}
	}
	for _, d := range analyzeInput(t, "export class Money {\n    func __string(): string { return \"m\"; }\n}\n") {
		if strings.Contains(d.Message, "must declare return type") {
			t.Fatalf("well-typed exported cast dunder rejected: %s", d.Message)
		}
	}
}
