package bytecode

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// emitCalleeCheck rejects a non-callable value callee before its arguments run, as the evaluator does.
func (c *Compiler) emitCalleeCheck(expr *ast.CallExpression) {
	if c.deferredCall == expr || !argumentsMayHaveEffects(c, expr.Arguments) || c.knownCallableCallee(expr.Callee) {
		return
	}
	c.recordCallee(expr.Token.Line, expr.Token.Column, expr.Callee)
	c.emitAt(OpCheckInvokable, expr.Token.Line, expr.Token.Column)
}

// emitImportedMemberCheck is emitCalleeCheck for `alias.member(args)` on a source-module import alias.
func (c *Compiler) emitImportedMemberCheck(expr *ast.CallExpression, member string) {
	if c.deferredCall == expr || !argumentsMayHaveEffects(c, expr.Arguments) {
		return
	}
	c.emitAt(OpCheckInvokable, expr.Token.Line, expr.Token.Column, c.addConstant(runtime.String{Value: member}))
}

func (c *Compiler) knownCallableCallee(callee ast.Expression) bool {
	switch callee := callee.(type) {
	case *ast.FunctionLiteral:
		return true
	case *ast.Identifier:
		resolved, ok := c.resolveName(callee.Value)
		if !ok || resolved.declared == nil || resolved.declared.Nullable {
			return false
		}
		name := c.bytecodeTypeName(resolved.declared)
		return normalizeCallableTypeName(name) == "func" || strings.HasPrefix(name, "func(")
	}
	return false
}

// argumentsMayHaveEffects reports whether evaluating any argument could print, mutate or raise.
func argumentsMayHaveEffects(c *Compiler, args []ast.CallArgument) bool {
	for _, arg := range args {
		if arg.Hole {
			continue
		}
		if arg.Spread || !effectFreeArgument(c, arg.Value) {
			return true
		}
	}
	return false
}

func effectFreeArgument(c *Compiler, expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.IntegerLiteral, *ast.DecimalLiteral, *ast.FloatLiteral, *ast.StringLiteral, *ast.Literal, *ast.FunctionLiteral:
		return true
	case *ast.Identifier:
		resolved, ok := c.resolveName(expr.Value)
		if !ok {
			return false
		}
		if resolved.kind == "global" {
			return c.initCode && c.inFunc == 0 && c.initializedGlobals[expr.Value]
		}
		return resolved.kind == "local"
	}
	return false
}

func (c *Compiler) markGlobalInitialized(name string) {
	if !c.initCode || c.inFunc > 0 {
		return
	}
	if c.initializedGlobals == nil {
		c.initializedGlobals = map[string]bool{}
	}
	c.initializedGlobals[name] = true
}
