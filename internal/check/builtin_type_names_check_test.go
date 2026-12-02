package check_test

import (
	"path/filepath"
	"testing"

	"geblang/internal/check"
)

func TestCheckRejectsBuiltinTypeNamesInDeclarations(t *testing.T) {
	for _, tc := range []struct {
		source       string
		line, column int
		message      string
	}{
		{"type string = decimal;\nfunc f(int x): string { return \"x\"; }\n", 1, 6, `cannot use built-in type name "string" as a type alias name`},
		{"type any = float;\n", 1, 6, `cannot use built-in type name "any" as a type alias name`},
		{"class list {}\n", 1, 7, `cannot use built-in type name "list" as a class name`},
		{"interface dict {}\n", 1, 11, `cannot use built-in type name "dict" as an interface name`},
		{"enum int { One }\n", 1, 6, `cannot use built-in type name "int" as an enum name`},
		{"class Box<string> {}\n", 1, 11, `cannot use built-in type name "string" as a type parameter name`},
		{"class C {\n    func m<bytes>(any v): any { return v; }\n}\n", 2, 12, `cannot use built-in type name "bytes" as a type parameter name`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "decl.gb")
			_, diags := check.Source(file, tc.source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
			for _, d := range diags {
				if d.Message == tc.message && d.Line == tc.line && d.Column == tc.column {
					return
				}
			}
			t.Fatalf("missing %d:%d %q in %+v", tc.line, tc.column, tc.message, diags)
		})
	}
}

func TestCheckAcceptsCapitalisedClassNamesResemblingBuiltins(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ok.gb")
	source := "class Range {}\nclass String {}\nenum Bool { Yes, No }\nfunc f(string s): string { return s; }\nf(\"a\");\n"
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
}
