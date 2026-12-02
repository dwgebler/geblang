package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func constAnalyzerErrors(t *testing.T, source string) []string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var errs []string
	for _, d := range semantic.New().Analyze(program) {
		if d.Severity == semantic.SeverityError {
			errs = append(errs, d.Message)
		}
	}
	return errs
}

func TestConstReassignmentRejectedBeforeEitherBackend(t *testing.T) {
	cases := map[string]string{
		"top_assign":       "const k = 1;\nk = 5;\n",
		"top_compound":     "const k = 1;\nk += 1;\n",
		"postfix":          "const k = 1;\nk++;\n",
		"prefix":           "const k = 1;\n--k;\n",
		"function_local":   "func f(): void { const k = 1; k = 2; }\n",
		"function_global":  "const k = 1;\nfunc f(): void { k *= 3; }\n",
		"hoisted_global":   "func f(): void { k = 3; }\nconst k = 1;\n",
		"closure":          "const k = 1;\nlet g = func(): void { k ??= 2; };\n",
		"method":           "const k = 1;\nclass C { func m(): void { k -= 1; } }\n",
		"nested_block":     "func f(): void { const k = 1; while (true) { if (true) { k = 2; } } }\n",
		"multi_assign":     "const k = 1;\nfunc f(): void { let a = 0; a, k = 1, 2; }\n",
		"dict_destructure": "const k = 1;\nfunc f(): void { {k} = {\"k\": 2}; }\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			errs := constAnalyzerErrors(t, source)
			if len(errs) != 1 || errs[0] != `cannot assign to constant "k"` {
				t.Fatalf("want one const error, got %v", errs)
			}
		})
	}
}

func TestConstShadowsStayAssignableOnBothBackends(t *testing.T) {
	source := `import io;
const k = 1;
func fnLocal(): int { int k = 2; k += 3; return k; }
func blockLocal(): int { if (true) { let k = 10; k++; return k; } return 0; }
func param(int k): int { k = k * 2; return k; }
let closure = func(): int { let k = 7; k -= 1; return k; };
io.println("${fnLocal()} ${blockLocal()} ${param(4)} ${closure()} ${k}");
`
	if errs := constAnalyzerErrors(t, source); len(errs) != 0 {
		t.Fatalf("shadowing flagged: %v", errs)
	}
	ev, vm := parityOutputs(t, source)
	if ev != vm || strings.TrimSpace(ev) != "5 11 8 6 1" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
