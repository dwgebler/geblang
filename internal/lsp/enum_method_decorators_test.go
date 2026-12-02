package lsp

import "testing"

func TestDecoratedEnumMethodHasNoDiagnostics(t *testing.T) {
	s, _ := newTestServer()
	source := "import io;\nfunc plus(any next): any { return func(int x): int { return next(x) + 1; }; }\n" +
		"enum Size {\n    Small, Large;\n\n    /** Adds. */\n    @plus\n    @Meta(\"m\")\n    func add(int x): int { return x; }\n}\nio.println(Size.Small.add(1));\n"
	if diags := s.analyze("file:///enum.gb", source); len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
}
