package gocompile_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestGenerate_LongerFunction_GrowsInStep(t *testing.T) {
	source := func(steps int) string {
		var b strings.Builder
		b.WriteString("func work(list<any> values): int {\n    int total = 0;\n")
		for i := range steps {
			fmt.Fprintf(&b, "    any v%d = values[%d];\n    total = total + (v%d as int);\n", i, i, i)
		}
		b.WriteString("    return total;\n}\nwork([1]);\n")
		return b.String()
	}

	short, long := len(generated(t, source(20))), len(generated(t, source(160)))

	if long > 12*short {
		t.Fatalf("8 times the statements made %d times the code: %d and %d bytes", long/short, short, long)
	}
}
