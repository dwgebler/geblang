package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func TestImportedParentAssignment_LocalAncestryAndUnrelatedTypes(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		valid       bool
	}{
		{"direct", "Middle()", true},
		{"inherited", "Leaf()", true},
		{"conditional", "true ? Middle() : Leaf()", true},
		{"unrelated", "Other()", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(lexer.New(`import parentmod; import othermod;
class Middle extends parentmod.Base {}
class Leaf extends Middle {}
class Other extends othermod.Base {}
func verify(): void { parentmod.Base value = ` + tc.value + `; }`))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}

			diagnostics := semantic.New().Analyze(program)

			if tc.valid && len(diagnostics) != 0 {
				t.Fatalf("valid imported-parent assignment: %v", diagnostics)
			}
			if !tc.valid {
				rejected := false
				for _, diagnostic := range diagnostics {
					rejected = rejected || strings.Contains(diagnostic.Message, "cannot assign Other to parentmod.Base")
				}
				if !rejected {
					t.Fatalf("unrelated parent accepted: %v", diagnostics)
				}
			}
		})
	}
}
