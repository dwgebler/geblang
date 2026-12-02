package ast

import (
	"fmt"

	"geblang/internal/token"
)

// IncrementTemp is a hidden binding a lowered ++/-- defines, in order.
type IncrementTemp struct {
	Name  string
	Value Expression
}

// IncrementLowering evaluates Temps in order, then Assign (the new value); Old holds the prior value.
type IncrementLowering struct {
	Temps  []IncrementTemp
	Old    string
	Assign *AssignmentExpression
}

const (
	incrementReceiver = "$inc_receiver"
	incrementKey      = "$inc_key"
	incrementOld      = "$inc_old"
)

// IsIncrementOperator reports whether op is ++ or --.
func IsIncrementOperator(op string) bool {
	return op == "++" || op == "--"
}

// LowerIncrement rewrites ++/-- as `operand = old +/- 1` so receiver and index evaluate once.
func LowerIncrement(operand Expression, operator string, tok token.Token) (*IncrementLowering, error) {
	if !IsIncrementOperator(operator) {
		return nil, fmt.Errorf("unsupported increment operator %q", operator)
	}
	target, temps, ok := hoistTarget(operand, tok)
	if !ok {
		return nil, incrementTargetError(operator)
	}
	temps = append(temps, IncrementTemp{Name: incrementOld, Value: target})
	assign := IncrementAsCompound(target, operator, tok)
	assign.Value.(*InfixExpression).Left = &Identifier{Token: tok, Value: incrementOld}
	return &IncrementLowering{Temps: temps, Old: incrementOld, Assign: assign}, nil
}

// LowerCompound rewrites `target op= rhs` so the target's receiver and index evaluate once; ok is false when nothing needs hoisting.
func LowerCompound(expr *AssignmentExpression) (*IncrementLowering, bool) {
	infix, ok := expr.Value.(*InfixExpression)
	if !ok || infix.Left != expr.Left {
		return nil, false
	}
	target, temps, ok := hoistTarget(expr.Left, expr.Token)
	if !ok || len(temps) == 0 {
		return nil, false
	}
	value := &InfixExpression{Token: infix.Token, Left: target, Operator: infix.Operator, Right: infix.Right}
	return &IncrementLowering{Temps: temps, Assign: &AssignmentExpression{Token: expr.Token, Left: target, Value: value}}, true
}

// hoistTarget returns operand with a non-identifier receiver and an unstable index replaced by temps.
func hoistTarget(operand Expression, tok token.Token) (Expression, []IncrementTemp, bool) {
	var temps []IncrementTemp
	hoist := func(name string, value Expression) Expression {
		temps = append(temps, IncrementTemp{Name: name, Value: value})
		return &Identifier{Token: tok, Value: name}
	}
	switch op := operand.(type) {
	case *Identifier:
		return op, nil, true
	case *SelectorExpression:
		if op.Optional {
			return nil, nil, false
		}
		object := op.Object
		if _, ok := object.(*Identifier); !ok {
			object = hoist(incrementReceiver, object)
		}
		return &SelectorExpression{Token: op.Token, Object: object, Name: op.Name}, temps, true
	case *IndexExpression:
		left := op.Left
		if _, ok := left.(*Identifier); !ok {
			left = hoist(incrementReceiver, left)
		}
		index := op.Index
		if !isStableIndex(index) {
			index = hoist(incrementKey, index)
		}
		return &IndexExpression{Token: op.Token, Left: left, Index: index}, temps, true
	}
	return nil, nil, false
}

// IncrementAsCompound is the `operand += 1` (or -= 1) form of an increment, for static analysis.
func IncrementAsCompound(operand Expression, operator string, tok token.Token) *AssignmentExpression {
	opType, arith := token.Plus, "+"
	if operator == "--" {
		opType, arith = token.Minus, "-"
	}
	value := &InfixExpression{
		Token:    token.Token{Type: opType, Literal: arith, Line: tok.Line, Column: tok.Column},
		Left:     operand,
		Operator: arith,
		Right:    &IntegerLiteral{Token: token.Token{Type: token.Int, Literal: "1", Line: tok.Line, Column: tok.Column}, Value: "1"},
	}
	return &AssignmentExpression{Token: token.Token{Type: token.Assign, Literal: "=", Line: tok.Line, Column: tok.Column}, Left: operand, Value: value}
}

func incrementTargetError(operator string) error {
	return fmt.Errorf("%s needs a variable, field or index operand", operator)
}

func isStableIndex(expr Expression) bool {
	switch expr.(type) {
	case *Identifier, *IntegerLiteral, *Literal, *StringLiteral:
		return true
	}
	return false
}
