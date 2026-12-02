package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// lintSwallowedAssertions warns when a test-base assertion runs inside a try whose catch would also catch its AssertionError.
func lintSwallowedAssertions(file string, program *ast.Program) []Diagnostic {
	classes := map[string]*ast.ClassStatement{}
	var ordered []*ast.ClassStatement
	for _, stmt := range program.Statements {
		if class := classStatement(stmt); class != nil && class.Name != nil {
			classes[class.Name.Value] = class
			ordered = append(ordered, class)
		}
	}
	var diagnostics []Diagnostic
	reported := map[*ast.CallExpression]bool{}
	for _, class := range ordered {
		if !testLikeClass(class, classes, map[string]bool{}) {
			continue
		}
		own := localMethodNames(class, classes)
		for _, member := range class.Members {
			fn, ok := member.(*ast.FunctionStatement)
			if !ok || fn.Body == nil {
				continue
			}
			walker := &astVisitor{}
			var tries []*ast.TryStatement
			walker.block = func(block *ast.BlockStatement) {
				for _, stmt := range block.Statements {
					if try, ok := stmt.(*ast.TryStatement); ok && catchesAssertionError(try) {
						tries = append(tries, try)
					}
				}
			}
			walker.body(fn.Body)
			for _, try := range tries {
				for _, call := range assertionCallsIn(try.Body, own) {
					if reported[call] {
						continue
					}
					reported[call] = true
					selector := call.Callee.(*ast.SelectorExpression)
					at := selector.Object.(*ast.Identifier).Token
					diagnostics = append(diagnostics, Diagnostic{
						File:     file,
						Line:     at.Line,
						Column:   at.Column,
						Severity: SeverityWarning,
						Rule:     "swallowed-assertion",
						Message:  fmt.Sprintf("this.%s(...) inside try is caught by a catch clause that also catches AssertionError, so a failure is swallowed; assert after the try instead", selector.Name.Value),
					})
				}
			}
		}
	}
	return diagnostics
}

func classStatement(stmt ast.Statement) *ast.ClassStatement {
	if export, ok := stmt.(*ast.ExportStatement); ok {
		stmt = export.Statement
	}
	class, _ := stmt.(*ast.ClassStatement)
	return class
}

// testLikeClass treats a parent defined in another module as a possible test base, since its chain cannot be seen here.
func testLikeClass(class *ast.ClassStatement, classes map[string]*ast.ClassStatement, seen map[string]bool) bool {
	if class.Extends == nil || seen[class.Name.Value] {
		return false
	}
	seen[class.Name.Value] = true
	parent := class.Extends.Name
	if strings.EqualFold(parent, "test.Test") || parent == "Test" {
		return true
	}
	if local, ok := classes[parent]; ok {
		return testLikeClass(local, classes, seen)
	}
	return strings.Contains(parent, ".")
}

func localMethodNames(class *ast.ClassStatement, classes map[string]*ast.ClassStatement) map[string]bool {
	names := map[string]bool{}
	seen := map[string]bool{}
	for current := class; current != nil && !seen[current.Name.Value]; {
		seen[current.Name.Value] = true
		for _, member := range current.Members {
			if fn, ok := member.(*ast.FunctionStatement); ok && fn.Name != nil {
				names[strings.ToLower(fn.Name.Value)] = true
			}
		}
		if current.Extends == nil {
			break
		}
		current = classes[current.Extends.Name]
	}
	return names
}

func catchesAssertionError(try *ast.TryStatement) bool {
	for _, clause := range try.Catches {
		if clause.Type == nil || typeRefNamesAssertionCatch(clause.Type) {
			return true
		}
	}
	return false
}

func typeRefNamesAssertionCatch(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Left != nil || ref.Right != nil {
		return typeRefNamesAssertionCatch(ref.Left) || typeRefNamesAssertionCatch(ref.Right)
	}
	return ref.Name == "Error" || ref.Name == "AssertionError" || ref.Name == "any"
}

// assertionCallsIn skips function literals: their bodies run only when something calls them, often outside the try.
func assertionCallsIn(body *ast.BlockStatement, overridden map[string]bool) []*ast.CallExpression {
	excluded := map[*ast.CallExpression]bool{}
	var calls []*ast.CallExpression
	collect := func(into func(*ast.CallExpression)) *astVisitor {
		return &astVisitor{expr: func(expr ast.Expression) {
			if call, ok := expr.(*ast.CallExpression); ok && isTestBaseAssertion(call, overridden) {
				into(call)
			}
		}}
	}
	inner := collect(func(call *ast.CallExpression) { excluded[call] = true })
	outer := collect(func(call *ast.CallExpression) { calls = append(calls, call) })
	outerExpr := outer.expr
	outer.expr = func(expr ast.Expression) {
		if lit, ok := expr.(*ast.FunctionLiteral); ok {
			inner.body(lit.Body)
		}
		outerExpr(expr)
	}
	outer.body(body)
	kept := calls[:0]
	for _, call := range calls {
		if !excluded[call] {
			kept = append(kept, call)
		}
	}
	return kept
}

func isTestBaseAssertion(call *ast.CallExpression, overridden map[string]bool) bool {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional {
		return false
	}
	if this, ok := selector.Object.(*ast.Identifier); !ok || this.Value != "this" {
		return false
	}
	name := selector.Name.Value
	if strings.EqualFold(name, "skip") || overridden[strings.ToLower(name)] {
		return false
	}
	_, ok = native.TestBaseMethods[name]
	return ok
}
