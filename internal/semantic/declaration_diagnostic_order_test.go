package semantic_test

import (
	"fmt"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

const declarationErrorsSource = `interface N { func n(): string; }
interface Y { func y(): int; }
interface T { func t(): int; func u(): int; }
class C2 implements N { func n(): int { return 1; } }
class C4 implements Y { }
class C5 implements T { }
func dup(int a): int { return a; }
func dup(int b): int { return b; }
class D { func m(int a): int { return a; } func m(int b): int { return b; } }
`

func TestDeclarationDiagnostics_AreReportedInSourceOrder(t *testing.T) {
	// Arrange
	render := func() string {
		program := parser.New(lexer.New(declarationErrorsSource)).ParseProgram()
		out := ""
		for _, d := range semantic.New().Analyze(program) {
			out += fmt.Sprintf("%d:%d %s\n", d.Line, d.Column, d.Message)
		}
		return out
	}

	// Act
	first := render()
	runs := []string{}
	for i := 0; i < 30; i++ {
		runs = append(runs, render())
	}

	// Assert
	want := "4:7 class C2 implements N but is missing compatible method n():string\n" +
		"5:7 class C4 implements Y but is missing compatible method y():int\n" +
		"6:7 class C5 implements T but is missing compatible method t():int\n" +
		"6:7 class C5 implements T but is missing compatible method u():int\n"
	if len(first) < len(want) || first[:len(want)] != want {
		t.Fatalf("declaration diagnostics out of order:\n%s", first)
	}
	for _, run := range runs {
		if run != first {
			t.Fatalf("diagnostic order changed between runs:\n%s\nvs\n%s", first, run)
		}
	}
}
