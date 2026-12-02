package ast

import (
	"reflect"

	"geblang/internal/token"
)

// DecoratorReferenceKind reports "type", "function" or "" for a non-literal decorator argument.
func DecoratorReferenceKind(expr Expression) string {
	switch e := expr.(type) {
	case *Identifier:
		return "type"
	case *SelectorExpression:
		if e.Optional || e.Name == nil {
			return ""
		}
		if DecoratorReferenceKind(e.Object) == "type" {
			return "type"
		}
	case *FunctionLiteral:
		return "function"
	}
	return ""
}

// DecoratorHasReference reports a type or function reference, including inside collection literals.
func DecoratorHasReference(expr Expression) bool {
	if DecoratorReferenceKind(expr) != "" {
		return true
	}
	switch e := expr.(type) {
	case *ListLiteral:
		for _, el := range e.Elements {
			if DecoratorHasReference(el) {
				return true
			}
		}
	case *SetLiteral:
		for _, el := range e.Elements {
			if DecoratorHasReference(el) {
				return true
			}
		}
	case *DictLiteral:
		for _, en := range e.Entries {
			if DecoratorHasReference(en.Key) || DecoratorHasReference(en.Value) {
				return true
			}
		}
	}
	return false
}

// InvalidDecoratorArgument returns the first part of a decorator argument that is not a literal, a literal collection, a type or a function, or nil.
func InvalidDecoratorArgument(expr Expression) Expression {
	switch e := expr.(type) {
	case *StringLiteral, *EmbeddedLiteral, *IntegerLiteral, *DecimalLiteral, *FloatLiteral:
		return nil
	case *Literal:
		switch e.Value.(type) {
		case bool, nil:
			return nil
		}
	case *PrefixExpression:
		if e.Operator == "-" {
			switch e.Right.(type) {
			case *IntegerLiteral, *DecimalLiteral, *FloatLiteral:
				return nil
			}
		}
	case *ListLiteral:
		for _, el := range e.Elements {
			if bad := InvalidDecoratorArgument(el); bad != nil {
				return bad
			}
		}
		return nil
	case *SetLiteral:
		for _, el := range e.Elements {
			if bad := InvalidDecoratorArgument(el); bad != nil {
				return bad
			}
		}
		return nil
	case *DictLiteral:
		for _, en := range e.Entries {
			if en.Spread {
				return e
			}
			if bad := InvalidDecoratorArgument(en.Key); bad != nil {
				return bad
			}
			if bad := InvalidDecoratorArgument(en.Value); bad != nil {
				return bad
			}
		}
		return nil
	default:
		if DecoratorReferenceKind(expr) != "" {
			return nil
		}
	}
	return expr
}

// LeadingToken returns the first source token of expr, or a zero token for an unrecognised node.
func LeadingToken(expr Expression) token.Token {
	if expr == nil {
		return token.Token{}
	}
	switch e := expr.(type) {
	case *CallExpression:
		return LeadingToken(e.Callee)
	case *SelectorExpression:
		return LeadingToken(e.Object)
	case *IndexExpression:
		return LeadingToken(e.Left)
	case *InfixExpression:
		return LeadingToken(e.Left)
	case *PostfixExpression:
		return LeadingToken(e.Left)
	}
	v := reflect.ValueOf(expr)
	if v.Kind() == reflect.Pointer && !v.IsNil() && v.Elem().Kind() == reflect.Struct {
		if tok, ok := v.Elem().FieldByName("Token").Interface().(token.Token); ok {
			return tok
		}
	}
	return token.Token{}
}
