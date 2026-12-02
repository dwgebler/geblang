package parser_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParseEnumMethodDecorators(t *testing.T) {
	stmt := parseEnumOnly(t, `enum Size { Small, Large;
		/** Adds. */
		@plus @Route("/s", n: 1)
		func add(int x): int { return x; }
		@plus
		async func later(): int { return 1; }
		func plain(): int { return 0; }
	}`)
	if len(stmt.Variants) != 2 || len(stmt.Methods) != 3 {
		t.Fatalf("variants=%d methods=%d", len(stmt.Variants), len(stmt.Methods))
	}
	add := stmt.Methods[0]
	if len(add.Decorators) != 2 || add.Decorators[0].Name.Value != "plus" || add.Decorators[1].Name.Value != "Route" || len(add.Decorators[1].Arguments) != 2 {
		t.Fatalf("add decorators: %+v", add.Decorators)
	}
	if !strings.Contains(add.Doc, "Adds.") {
		t.Fatalf("add doc: %q", add.Doc)
	}
	if later := stmt.Methods[1]; len(later.Decorators) != 1 || !later.Async {
		t.Fatalf("later: async=%v decorators=%+v", later.Async, later.Decorators)
	}
	if len(stmt.Methods[2].Decorators) != 0 {
		t.Fatalf("plain should be undecorated")
	}
}

func TestParseEnumDecoratorRequiresMethod(t *testing.T) {
	for _, src := range []string{
		"enum Size { Small; @plus static func make(): int { return 1; } }",
		"enum Size { Small; @plus int n = 1; }",
	} {
		p := parser.New(lexer.New(src))
		p.ParseProgram()
		if len(p.Errors()) == 0 || !strings.Contains(strings.Join(p.Errors(), "\n"), "expected enum method declaration") {
			t.Fatalf("%q: errors %v", src, p.Errors())
		}
	}
}
