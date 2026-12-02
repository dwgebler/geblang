package formatter_test

import "testing"

func TestFormatKeepsEnumMethodDecorators(t *testing.T) {
	src := "enum Size {\n    Small,\n    Large;\n\n    /** Adds one. */\n    @plus\n    @Meta(\"x\", n: 2)\n    func add(int x): int {\n        return x;\n    }\n\n    @plus\n    async func later(int x): int {\n        return x;\n    }\n}\n"
	got := roundtrip(t, src)
	parseOK(t, got)
	if got != src {
		t.Fatalf("got:\n%q\nwant:\n%q", got, src)
	}
	if again := roundtrip(t, got); again != got {
		t.Fatalf("not idempotent:\n%q", again)
	}
}

func TestFormatEnumWithDecoratedFirstMethodAfterVariants(t *testing.T) {
	src := "enum Size { Small, Large; @plus func add(int x): int { return x; } }"
	got := roundtrip(t, src)
	parseOK(t, got)
	want := "enum Size {\n    Small,\n    Large;\n    @plus\n    func add(int x): int {\n        return x;\n    }\n}\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
}
