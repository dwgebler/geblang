package check_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

func TestCheckAcceptsForwardReferenceToDestructuredGlobals(t *testing.T) {
	source := `import io;
func f(): int { return a + b + x + p; }
class K { func m(): int { return q; } }
let g = func(): int { return y; };
let [a, b] = [1, 2];
const {x, y} = {"x": 3, "y": 4};
let p, q = [5, 6];
io.println(f() + K().m() + g());
`
	file := filepath.Join(t.TempDir(), "fwd.gb")
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	for _, d := range diags {
		if d.Severity == check.SeverityError {
			t.Errorf("unexpected error %d:%d %s", d.Line, d.Column, d.Message)
		}
	}
}

func TestCheckForwardConstDestructuringWriteReportsOnlyConstError(t *testing.T) {
	source := "func f(): void { a = 5; }\nconst [a, b] = [1, 2];\nf();\n"
	file := filepath.Join(t.TempDir(), "fwdconst.gb")
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	var errs []string
	for _, d := range diags {
		if d.Severity == check.SeverityError {
			errs = append(errs, d.Message)
		}
	}
	if len(errs) != 1 || !strings.Contains(errs[0], `cannot assign to constant "a"`) {
		t.Fatalf("want only the const error, got %v", errs)
	}
}

func TestCheckRejectsDestructuredGlobalRedeclaration(t *testing.T) {
	cases := map[string]string{
		"after_plain":  "let a = 1;\nlet [a, b] = [1, 2];\n",
		"after_list":   "let [a, b] = [1, 2];\nlet {a} = {\"a\": 3};\n",
		"before_plain": "const a, b = [1, 2];\nlet a = 3;\n",
		"function":     "func a(): void {}\nlet [a, b] = [1, 2];\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "redecl.gb")
			_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
			found := false
			for _, d := range diags {
				if d.Severity == check.SeverityError && strings.Contains(d.Message, `"a" is already declared in this scope`) {
					found = true
				}
			}
			if !found {
				t.Fatalf("want a redeclaration error, got %v", diags)
			}
		})
	}
}
