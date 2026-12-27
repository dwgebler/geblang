package bytecode

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
)

// opcodeNames lists the Op constants in declaration order, which is their value.
func opcodeNames(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "bytecode.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range file.Decls {
		block, ok := decl.(*ast.GenDecl)
		if !ok || block.Tok != token.CONST {
			continue
		}
		var names []string
		for _, spec := range block.Specs {
			for _, name := range spec.(*ast.ValueSpec).Names {
				names = append(names, name.Name)
			}
		}
		if names[0] == "OpNoop" {
			return names
		}
	}
	t.Fatal("the opcode constants were not found")
	return nil
}

// A new opcode that assigns a global must be known as one, or the variable gets no shared cell and tasks work on copies.
func TestGlobalUse_EveryOpcodeOnGlobals_IsKnownToAssignOrNot(t *testing.T) {
	notAssigning := []string{"OpDefineGlobal", "OpGetGlobal", "OpAppendGlobalList", "OpAddLocalIntGlobal", "OpSubLocalIntGlobal", "OpPrimMethodGlobal", "OpJumpIfLocalCmpIntGlobal"}

	for value, name := range opcodeNames(t) {
		if !strings.Contains(name, "Global") {
			continue
		}
		assigns := assignsGlobal(&Instruction{Op: Op(value), Operands: []int64{0, 0, 0, 0}})
		if assigns == slices.Contains(notAssigning, name) {
			t.Errorf("%s: assigns a global = %v; if that is right, correct the list in this test", name, assigns)
		}
	}
}
