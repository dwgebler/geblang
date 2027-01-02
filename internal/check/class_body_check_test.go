package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestStatementInClassBody_IsAnError(t *testing.T) {
	for name, c := range map[string]struct {
		source string
		want   int
	}{
		"call":        {"class A {\n    int x = 1;\n    print(\"hi\");\n}\nlet a = A();\n", 3},
		"loop":        {"class A {\n    for (i in [1]) {}\n}\nlet a = A();\n", 2},
		"inner class": {"class A {\n    class B {}\n}\nlet a = A();\n", 2},
		"allowed members": {"class A {\n    int x = 1;\n    static const int MAX = 2;\n    static int made = 0;\n" +
			"    func A() { this.x = 2; }\n    async func go(): int { return 1; }\n    func ~A() {}\n}\nlet a = A();\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()

			// Act
			_, diags := Source(filepath.Join(dir, "main.gb"), c.source, classCheckOpts(dir))

			// Assert
			line := 0
			for _, d := range diags {
				if d.Severity == SeverityError && strings.Contains(d.Message, "class A may contain only fields and methods") {
					line = d.Line
				}
				if d.Rule == "vm-unsupported" {
					t.Fatalf("reported as unsupported too: %v", diags)
				}
			}
			if line != c.want {
				t.Fatalf("want line %d, got %v", c.want, diags)
			}
		})
	}
}
