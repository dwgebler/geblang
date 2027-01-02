package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinCalledInsteadOfOwnFunction_IsReported(t *testing.T) {
	module := "module lib;\nexport func dump(string s): string { return s; }\nexport const zrange = [1, 2];\n"
	for name, c := range map[string]struct {
		source string
		want   int
	}{
		"function":          {"func range(int n): string { return \"mine\"; }\nlet r = range(3);\n", 1},
		"before it is made": {"let r = zrange(3);\nfunc zrange(int n): string { return \"mine\"; }\n", 1},
		"closure":           {"func f(): void {\n    let dir = (int n) => n;\n    dir(3);\n}\nf();\n", 1},
		"parameter":         {"func f(func(int): int typeof): void { typeof(3); }\nf((int n) => n);\n", 1},
		"import":            {"from lib import dump;\ndump(\"x\");\n", 1},
		"native import":     {"from collections import range;\nlet r = range(3);\n", 1},
		"import in a body":  {"func f(): void {\n    from collections import range;\n    range(3);\n}\nf();\n", 1},
		"imported list":     {"from lib import zrange;\nlet r = zrange(0, 3);\nlet n = zrange.length();\n", 0},
		"later closure":     {"func g(): void { range(3); }\nlet range = (int n) => n;\ng();\n", 1},
		"pipe":              {"func dump(string s): string { return s; }\nlet a = \"x\" |> dump;\nlet b = \"x\" |> dump();\n", 2},
		"partial call":      {"func range(int a, int b): int { return a; }\nlet r = range(_, 3);\n", 1},
		"parameter name":    {"func Range(int n): int { return n; }\nfunc size(list<int> range): int { return range.length(); }\nlet r = range(3);\nlet own = Range(size([1]));\n", 0},
		"renamed import":    {"from lib import dump as show;\nshow(\"x\");\ndump(\"x\");\n", 0},
		"module member":     {"import lib;\nlib.dump(\"x\");\n", 0},
		"method":            {"class A {\n    func range(int n): int { return n; }\n    func go(): int { return this.range(2); }\n}\nA().go();\n", 0},
		"list of that name": {"let range = [1, 2];\nlet r = range(0, 3);\nlet n = range.length();\n", 0},
		"other case":        {"func Range(int n): int { return n; }\nlet r = range(3);\nlet own = Range(3);\n", 0},
		"builtin":           {"let r = range(3);\nassert(true);\n", 0},
	} {
		t.Run(name, func(t *testing.T) {
			// Arrange
			dir := t.TempDir()
			writeCheckModules(t, dir, map[string]string{"lib.gb": module})

			// Act
			_, diags := Source(filepath.Join(dir, "main.gb"), c.source, classCheckOpts(dir))

			// Assert
			got := 0
			for _, d := range diags {
				if strings.Contains(d.Message, "calls the builtin") {
					got++
				}
			}
			if got != c.want {
				t.Fatalf("got %d warnings, want %d: %v", got, c.want, diags)
			}
		})
	}
}
