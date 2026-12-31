package bytecode_test

import (
	"fmt"
	"strings"
	"testing"

	"geblang/internal/native"
)

func TestCastNeverFitsAgreesWithBothRuntimes(t *testing.T) {
	samples := map[string][]string{
		"int":     {"0", "5"},
		"decimal": {"1.0", "2.5"},
		"float":   {"1.0f"},
		"bool":    {"true"},
		"string":  {`"1"`, `"true"`},
		"bytes":   {`bytes.fromHex("31")`},
		"list":    {"[]", "[1]"},
		"set":     {"([1] as set<int>)"},
		"dict":    {`{}`, `{"a": 1}`},
	}
	types := []string{"int", "decimal", "float", "bool", "string", "bytes", "list", "set", "dict"}
	program, want := strings.Builder{}, strings.Builder{}
	program.WriteString("import io;\nimport bytes;\n")
	for _, from := range types {
		for _, to := range types {
			fmt.Fprintf(&program, "if (true) { bool fits = false; for (any v in [%s] as list<any>) { try { let r = v as %s; fits = true; } catch (Error e) {} } io.println(\"%s %s ${fits}\"); }\n", strings.Join(samples[from], ", "), to, from, to)
			fmt.Fprintf(&want, "%s %s %t\n", from, to, !native.CastNeverFits(from, to))
		}
	}

	evaluator, vm := parityOutputs(t, program.String())

	if evaluator != want.String() || vm != want.String() {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", evaluator, vm, want.String())
	}
}
