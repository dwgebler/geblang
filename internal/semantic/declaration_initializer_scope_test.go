package semantic_test

import (
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func analyzeWithMethodChecks(t *testing.T, source string) []semantic.Diagnostic {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	analyzer := semantic.New()
	analyzer.EnableMethodChecks()
	return analyzer.Analyze(program)
}

func TestAnalyzer_InitializerNamingTheDeclaredLocal_SeesOuterBinding(t *testing.T) {
	cases := map[string]string{
		"typed local over parameter": `func f(string s): int {
    if (true) {
        int s = s.length();
        return s;
    }
    return 0;
}`,
		"let over outer local": `func f(): string {
    list<string> items = ["a"];
    if (true) {
        let items = items.join(",");
        return items.upper();
    }
    return "";
}`,
		"const in method": `class C {
    func m(string label): int {
        if (true) {
            const label = label.length();
            return label + 1;
        }
        return 0;
    }
}`,
		"inside closure body": `let f = func(string s): int {
    if (true) {
        int s = s.length();
        return s;
    }
    return 0;
};`,
	}
	for name, source := range cases {
		diags := analyzeWithMethodChecks(t, source+"\n")

		if len(diags) != 0 {
			t.Errorf("%s: got %v, want no diagnostics", name, diags)
		}
	}
}

func TestAnalyzer_LocalAfterItsInitializer_HasDeclaredType(t *testing.T) {
	diags := analyzeWithMethodChecks(t, `func f(string s): void {
    if (true) {
        int s = s.length();
        s.upper();
    }
}
`)

	if len(diags) != 1 || diags[0].Message != "int has no method upper" {
		t.Fatalf("got %v, want the inner int binding to be used after the declaration", diags)
	}
}

func TestAnalyzer_ClosureInInitializer_SeesDeclaredName(t *testing.T) {
	cases := map[string]string{
		"recursive local": `func f(): int {
    let fact = func(int n): int { return n <= 1 ? 1 : n * fact(n - 1); };
    return fact(5);
}`,
		"inside closure": `let outer = func(): int {
    let down = func(int n): int { return n == 0 ? 0 : down(n - 1); };
    return down(3);
};`,
		"rebound after del": `func f(): int {
    let fact = 1;
    del fact;
    let fact = func(int n): int { return n <= 1 ? 1 : n * fact(n - 1); };
    return fact(4);
}`,
	}
	for name, source := range cases {
		diags := analyzeWithMethodChecks(t, source+"\n")

		if len(diags) != 0 {
			t.Errorf("%s: got %v, want no diagnostics", name, diags)
		}
	}
}

func TestAnalyzer_DirectReadOfDeletedNameInInitializer_IsError(t *testing.T) {
	diags := analyzeWithMethodChecks(t, `func f(): void {
    let fact = 1;
    del fact;
    let fact = [fact, func(): int { return 1; }];
}
`)

	if len(diags) != 1 || diags[0].Message != `use of destroyed binding "fact"` {
		t.Fatalf("got %v, want one destroyed-binding error", diags)
	}
}

func TestAnalyzer_ClosureParameterNamedLikeDeclaration_ShadowsIt(t *testing.T) {
	diags := analyzeWithMethodChecks(t, `func f(): void {
    list<int> items = [1];
    let items = func(string items): int { return items.length(); };
}
`)

	if len(diags) != 0 {
		t.Fatalf("got %v, want the parameter to win inside the closure", diags)
	}
}
