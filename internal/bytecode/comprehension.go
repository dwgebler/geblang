package bytecode

import (
	"geblang/internal/ast"
	"geblang/internal/token"
)

const comprehensionAccName = "__compAcc"

// inlineFrameName names compiler-generated functions; their frames never appear in stack traces.
const inlineFrameName = "<inline>"

// desugarListComprehension rewrites `[body for x in xs (if cond)*]` as an
// IIFE that accumulates results via in-place list.append. The evaluator
// handles ListComprehension directly; the bytecode compiler uses this
// lowering so parity falls out for free without adding new opcodes.
func desugarListComprehension(c *ast.ListComprehension) ast.Expression {
	tok := c.Token
	accIdent := &ast.Identifier{Token: tok, Value: comprehensionAccName}
	bodyStmt := wrapInExpressionStatement(tok, &ast.CallExpression{
		Token: tok,
		Callee: &ast.SelectorExpression{
			Token:  tok,
			Object: accIdent,
			Name:   &ast.Identifier{Token: tok, Value: "append"},
		},
		Arguments: []ast.CallArgument{{Value: c.Body}},
	})
	loopBody := ast.WrapComprehensionClauses(c.Clauses, bodyStmt)
	return buildComprehensionIIFE(tok, &ast.ListLiteral{Token: tok}, loopBody, accIdent)
}

// desugarSetComprehension rewrites `{body for x in xs (if cond)*}` as an
// IIFE that accumulates results via list.append, then casts to set at the
// end (relying on `list as set` dedup semantics).
func desugarSetComprehension(c *ast.SetComprehension) ast.Expression {
	tok := c.Token
	accIdent := &ast.Identifier{Token: tok, Value: comprehensionAccName}
	bodyStmt := wrapInExpressionStatement(tok, &ast.CallExpression{
		Token: tok,
		Callee: &ast.SelectorExpression{
			Token:  tok,
			Object: accIdent,
			Name:   &ast.Identifier{Token: tok, Value: "append"},
		},
		Arguments: []ast.CallArgument{{Value: c.Body}},
	})
	loopBody := ast.WrapComprehensionClauses(c.Clauses, bodyStmt)
	cast := &ast.CastExpression{
		Token: tok,
		Value: accIdent,
		Type:  &ast.TypeRef{Token: tok, Name: "set"},
	}
	return buildComprehensionIIFE(tok, &ast.ListLiteral{Token: tok}, loopBody, cast)
}

// desugarDictComprehension rewrites `{k: v for x in xs (if cond)*}` as an
// IIFE that accumulates via dict.set (in-place since 1.5.2).
func desugarDictComprehension(c *ast.DictComprehension) ast.Expression {
	tok := c.Token
	accIdent := &ast.Identifier{Token: tok, Value: comprehensionAccName}
	bodyStmt := wrapInExpressionStatement(tok, &ast.CallExpression{
		Token: tok,
		Callee: &ast.SelectorExpression{
			Token:  tok,
			Object: accIdent,
			Name:   &ast.Identifier{Token: tok, Value: "set"},
		},
		Arguments: []ast.CallArgument{{Value: c.KeyBody}, {Value: c.ValueBody}},
	})
	loopBody := ast.WrapComprehensionClauses(c.Clauses, bodyStmt)
	return buildComprehensionIIFE(tok, &ast.DictLiteral{Token: tok}, loopBody, accIdent)
}

func wrapInExpressionStatement(tok token.Token, expr ast.Expression) ast.Statement {
	return &ast.ExpressionStatement{Token: tok, Expression: expr}
}

func dictHasSpread(entries []ast.DictEntry) bool {
	for _, e := range entries {
		if e.Spread {
			return true
		}
	}
	return false
}

func setHasSpread(elements []ast.Expression) bool {
	for _, el := range elements {
		if _, ok := el.(*ast.SpreadExpression); ok {
			return true
		}
	}
	return false
}

func buildComprehensionIIFE(tok token.Token, accInit ast.Expression, loopBody ast.Statement, result ast.Expression) ast.Expression {
	accDecl := &ast.DeclarationStatement{
		Token: tok,
		Kind:  "let",
		Name:  &ast.Identifier{Token: tok, Value: comprehensionAccName},
		Value: accInit,
	}
	ret := &ast.ReturnStatement{Token: tok, Value: result}
	body := &ast.BlockStatement{
		Token:      tok,
		Statements: []ast.Statement{accDecl, loopBody, ret},
	}
	iife := &ast.FunctionLiteral{Token: tok, Body: body, Inline: true}
	return &ast.CallExpression{Token: tok, Callee: iife}
}
