package check

import "testing"

func TestUnusedImportDecoratorNameMatchesExactCase(t *testing.T) {
	cases := map[string]struct {
		source string
		unused bool
	}{
		"exact name":         {"from shapes import Tag;\n@Tag\nfunc g(): void { }\n", false},
		"different case":     {"from shapes import Tag;\n@tag\nfunc g(): void { }\n", true},
		"alias exact":        {"from shapes import Tag as Mark;\nclass C {\n    @Mark\n    func m(): void { }\n}\n", false},
		"alias wrong case":   {"from shapes import Tag as Mark;\nclass C {\n    @mark\n    string s = \"\";\n}\n", true},
		"parameter mismatch": {"from shapes import Tag;\nfunc f(@TAG string s): void { }\n", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := false
			for _, d := range lintDiagnostics(t, tc.source) {
				if d.Rule == "unused-import" {
					got = true
				}
			}
			if got != tc.unused {
				t.Fatalf("unused-import reported=%v, want %v\nsource:\n%s", got, tc.unused, tc.source)
			}
		})
	}
}
