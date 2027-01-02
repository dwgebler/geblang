package gocompile_test

import (
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/gocompile"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func generated(t *testing.T, source string) string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatal(p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "test")
	if err != nil {
		t.Fatal(err)
	}
	made := gocompile.Generate("compiled", "geblang/internal/compiled", []bytecode.Chunk{chunk})
	if len(made.Skipped) > 0 {
		t.Fatal(made.Skipped)
	}
	var text strings.Builder
	for _, file := range made.Files {
		text.Write(file.Source)
	}
	return text.String()
}

func TestGenerate_NumericFunction_CallsItselfAsGo(t *testing.T) {
	text := generated(t, `func fib(int n): int { if (n < 2) { return n; } return fib(n - 1) + fib(n - 2); }`)

	if !strings.Contains(text, "l0i int64) (int64, bool)") || strings.Count(text, "= D0_0(vm, d-1") < 2 {
		t.Fatal(text)
	}
}

func TestGenerate_LoopVariables_StayInGoVariables(t *testing.T) {
	text := generated(t, `func f(int n): float { float total = 0.0f; for (int i = 0; i < n; i++) { total = total + 1.5f; } return total; }`)

	if !strings.Contains(text, "l1f = s0f") || strings.Contains(text, "CompiledPlain") {
		t.Fatal(text)
	}
}

func TestGenerate_NothingWorthCompiling_LeavesOnlyThePackage(t *testing.T) {
	text := generated(t, `func greet(string name): string { return name; } greet("x");`)

	if strings.Contains(text, "RegisterCompiled") {
		t.Fatal(text)
	}
}

func TestGenerate_AsyncFunction_IsNotCalledDirectly(t *testing.T) {
	text := generated(t, `async func work(int n): int { return n + 1; } func g(int n): int { let t = work(n); return n; }`)

	if strings.Contains(text, "(vm, d-1") {
		t.Fatal(text)
	}
}
