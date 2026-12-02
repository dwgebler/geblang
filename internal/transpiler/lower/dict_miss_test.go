package lower_test

import (
	"strings"
	"testing"
)

func TestDictMissUnrepresentableReadFailsLoudly(t *testing.T) {
	src := "dict<string, int> d = {\"a\": 1};\nlet fn = func(int a, int b): int { return a + b; };\nio.println(d[\"a\"] + fn(1, 2));\n"
	mod, l := runLowerer(t, "import io;\n"+src)
	if len(l.Errors()) != 0 {
		t.Fatalf("unexpected errors: %v", l.Errors())
	}
	all := mod.MainBody().String()
	if !strings.Contains(all, `d.GetPresent("a")`) {
		t.Fatalf("expected loud GetPresent reads for unrepresentable misses in:\n%s", all)
	}
	if strings.Contains(all, "__v, _ :=") {
		t.Fatalf("a miss-sensitive read still yields the Go zero value:\n%s", all)
	}
}

func TestDictMissNullCoalesceKeepsNull(t *testing.T) {
	src := "dict<string, int> d = {\"a\": 1};\n?int r = d[\"x\"] ?? null;\nany a = d[\"x\"] ?? null;\n"
	mod, l := runLowerer(t, src)
	if len(l.Errors()) != 0 {
		t.Fatalf("unexpected errors: %v", l.Errors())
	}
	body := mod.MainBody().String()
	for _, want := range []string{`d.GetPtr("x")`, `d.GetAny("x")`} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected %q in:\n%s", want, body)
		}
	}
}
