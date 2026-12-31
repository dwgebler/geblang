package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// lintTestCases warns about @cases decorators and test parameters with which a test always fails or never runs.
func lintTestCases(file string, program *ast.Program) []Diagnostic {
	classes := map[string]*ast.ClassStatement{}
	var ordered []*ast.ClassStatement
	for _, stmt := range program.Statements {
		if class := classStatement(stmt); class != nil && class.Name != nil {
			classes[class.Name.Value] = class
			ordered = append(ordered, class)
		}
	}
	var diagnostics []Diagnostic
	warn := func(at token.Token, format string, args ...any) {
		diagnostics = append(diagnostics, Diagnostic{File: file, Line: at.Line, Column: at.Column, Severity: SeverityWarning, Rule: "test-cases", Message: fmt.Sprintf(format, args...)})
	}
	for _, class := range ordered {
		if !testLikeClass(class, classes, map[string]bool{}) {
			continue
		}
		for _, member := range class.Members {
			fn, ok := member.(*ast.FunctionStatement)
			if !ok || fn.Name == nil {
				continue
			}
			tests, tables := decoratorsNamed(fn.Decorators, "test"), decoratorsNamed(fn.Decorators, "cases")
			if len(tables) == 0 {
				if len(tests) > 0 && requiredParameters(fn) > 0 && !wrapped(fn.Decorators) {
					warn(fn.Name.Token, "test %s takes parameters, so it needs rows from @cases", fn.Name.Value)
				}
				continue
			}
			at := tables[0].Name.Token
			if len(tests) == 0 {
				warn(at, "@cases does nothing without @test")
			}
			name, ok := tableName(tables)
			if !ok {
				warn(at, `@cases takes the name of one method, such as @cases("rows")`)
			} else if !localMethodNames(class, classes)[strings.ToLower(name)] && !inheritsFromElsewhere(class, classes) {
				warn(at, "class %s has no method %s", class.Name.Value, name)
			}
		}
	}
	return diagnostics
}

// wrapped is true for a decorator that may call the method with arguments of its own.
func wrapped(decorators []ast.Decorator) bool {
	return len(decorators) > len(decoratorsNamed(decorators, "test"))+len(decoratorsNamed(decorators, "tag"))+len(decoratorsNamed(decorators, "skip"))
}

func decoratorsNamed(decorators []ast.Decorator, name string) []ast.Decorator {
	var named []ast.Decorator
	for _, decorator := range decorators {
		if decorator.Name != nil && strings.EqualFold(decorator.Name.Value, name) {
			named = append(named, decorator)
		}
	}
	return named
}

func tableName(tables []ast.Decorator) (string, bool) {
	if len(tables) != 1 || len(tables[0].Arguments) != 1 {
		return "", false
	}
	literal, ok := tables[0].Arguments[0].Value.(*ast.StringLiteral)
	if !ok || strings.TrimSpace(literal.Value) == "" {
		return "", false
	}
	return strings.TrimSpace(literal.Value), true
}

func requiredParameters(fn *ast.FunctionStatement) int {
	required := 0
	for _, parameter := range fn.Parameters {
		if parameter.Default == nil && !parameter.Variadic {
			required++
		}
	}
	return required
}

// inheritsFromElsewhere is true when a parent class is declared in another module, whose methods cannot be seen here.
func inheritsFromElsewhere(class *ast.ClassStatement, classes map[string]*ast.ClassStatement) bool {
	for range len(classes) + 1 {
		if class.Extends == nil {
			return false
		}
		parent, ok := classes[class.Extends.Name]
		if !ok {
			return !strings.EqualFold(class.Extends.Name, "test.Test") && class.Extends.Name != "Test"
		}
		class = parent
	}
	return false
}
