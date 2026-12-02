package parser_test

import (
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParseDecoratedDestructor(t *testing.T) {
	src := "class R {\n    int n = 0;\n    /** Cleanup. */\n    @trace(\"r\")\n    @Audit.log\n    func ~R() {}\n    @trace(\"m\")\n    func m(): void {}\n}\n"
	p := parser.New(lexer.New(src))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	class := program.Statements[0].(*ast.ClassStatement)
	dtor := class.Destructor
	if dtor == nil || len(dtor.Decorators) != 2 || dtor.Decorators[0].Name.Value != "trace" || dtor.Decorators[1].Name.Value != "Audit.log" {
		t.Fatalf("destructor decorators not attached: %+v", dtor)
	}
	if dtor.Doc != "Cleanup." {
		t.Fatalf("destructor doc %q", dtor.Doc)
	}
	if len(class.Members) != 2 {
		t.Fatalf("members %d, want 2", len(class.Members))
	}
	method := class.Members[1].(*ast.FunctionStatement)
	if len(method.Decorators) != 1 || method.Decorators[0].Name.Value != "trace" {
		t.Fatalf("method decorators lost: %+v", method.Decorators)
	}
	if class.DestructorNext() != class.Members[1] {
		t.Fatalf("destructor should precede m")
	}
}

func TestParseDecoratedDestructorStillRejectsDuplicates(t *testing.T) {
	p := parser.New(lexer.New("class R {\n    @a\n    func ~R() {}\n    @b\n    func ~R() {}\n}\n"))
	p.ParseProgram()
	if len(p.Errors()) == 0 {
		t.Fatalf("expected a duplicate destructor error")
	}
}
