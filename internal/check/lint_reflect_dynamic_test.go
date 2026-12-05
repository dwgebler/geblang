package check

import "testing"

func TestUnusedImportReflectionByName(t *testing.T) {
	cases := map[string]struct {
		source string
		unused bool
	}{
		"literal lookup": {"import reflect;\nimport shapes;\nlet f = reflect.function(\"shapes.area\");\n", false},
		"computed lookup of a spelled-out name": {"import reflect;\nimport shapes;\n" +
			"for (name in [\"shapes.area\", \"shapes.perimeter\"]) { reflect.function(name); }\n", false},
		"computed lookup without the name": {"import reflect;\nimport shapes;\n" +
			"func find(string name): any { return reflect.class(name); }\n", true},
		"spelled-out name without a reflect lookup": {"import io;\nimport shapes;\n" +
			"io.println(\"shapes.area\");\n", true},
		"computed lookup of a different import": {"import reflect;\nimport shapes;\nimport colors;\n" +
			"for (name in [\"colors.red\"]) { reflect.function(name); }\n", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := false
			for _, d := range lintDiagnostics(t, tc.source) {
				if d.Rule == "unused-import" && d.Message == "import shapes is not used" {
					got = true
				}
			}
			if got != tc.unused {
				t.Fatalf("shapes reported unused=%v, want %v\nsource:\n%s", got, tc.unused, tc.source)
			}
		})
	}
}
