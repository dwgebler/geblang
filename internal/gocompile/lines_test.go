package gocompile_test

import (
	"strings"
	"testing"
)

const callsInSeveralForms = `
func down(int n): int { if (n == 0) { return 1; } return down(n - 1); }
func twice(any f): int { return f(1) + down(3); }
twice(down);
`

func TestGenerate_Calls_LeaveTheirLinesInATable(t *testing.T) {
	text := generated(t, callsInSeveralForms)

	if strings.ContainsAny(text, "\x01\x02") {
		t.Fatalf("a line mark is left in the source:\n%q", text)
	}
	_, table, found := strings.Cut(text, `bytecode.RegisterCompiledLines("geblang/internal/compiled/p0", "`)
	if !found || strings.HasPrefix(table, `")`) {
		t.Fatalf("no line table:\n%s", text)
	}
}

func TestGenerate_SameProgram_GivesTheSameSource(t *testing.T) {
	first := generated(t, callsInSeveralForms)

	second := generated(t, callsInSeveralForms)

	if first != second {
		t.Fatalf("first:\n%s\nsecond:\n%s", first, second)
	}
}
