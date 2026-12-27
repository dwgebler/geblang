package evaluator

import (
	"errors"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// freezeDeferredCall evaluates a deferred call's receiver and arguments and returns the same call over those values, so only the call itself waits for the frame to exit. It returns nil when a safe-navigation receiver is null.
func (e *Evaluator) freezeDeferredCall(stmt *ast.SimpleStatement, env *runtime.Environment) (ast.Expression, error) {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok {
		return stmt.Value, nil
	}
	frozen := *call
	// The call belongs to the defer statement's line, wherever its own tokens are.
	frozen.Token.Line, frozen.Token.Column = stmt.Token.Line, stmt.Token.Column
	callee, overloads, this, err := e.freezeDeferCallee(call.Callee, env)
	if err != nil || callee == nil {
		return nil, err
	}
	frozen.Callee = callee
	hints := e.overloadParamTypeHints(overloads, call.Arguments, nil, this)
	frozen.Arguments = make([]ast.CallArgument, len(call.Arguments))
	taken := make([]bool, len(call.Arguments))
	for i, arg := range call.Arguments {
		var hint *ast.TypeRef
		if hints != nil {
			hint = hints[i]
		}
		value, err := e.evalCallArg(call, i, env, hint, &taken)
		if err != nil {
			return nil, err
		}
		if arg.Spread {
			switch value.(type) {
			case *runtime.List, runtime.Dict:
			default:
				return nil, errors.New("spread argument must be a list or dict")
			}
		}
		arg.Value = &ast.PrecomputedValue{Token: call.Token, Value: value, Source: arg.Value.String(), IntegerLiteral: taken[i] || ast.IsIntegerLiteral(arg.Value)}
		frozen.Arguments[i] = arg
	}
	return &frozen, nil
}

// freezeDeferCallee evaluates what a call reads before its arguments: a method call's receiver, otherwise the callee's value. The callee is nil when a safe-navigation receiver is null; the overloads and receiver type the arguments.
func (e *Evaluator) freezeDeferCallee(callee ast.Expression, env *runtime.Environment) (ast.Expression, []runtime.Function, *runtime.Instance, error) {
	if ident, ok := callee.(*ast.Identifier); ok {
		if _, bound := env.Get(ident.Value); !bound {
			return callee, nil, nil, nil
		}
	}
	selector, ok := callee.(*ast.SelectorExpression)
	if !ok || selector.Parenthesized {
		value, err := e.evalExpression(callee, env)
		if err != nil {
			return nil, nil, nil, err
		}
		return &ast.PrecomputedValue{Value: value, Source: callee.String()}, callableOverloads(value), nil, nil
	}
	if ident, ok := selector.Object.(*ast.Identifier); ok {
		value, bound := env.Get(ident.Value)
		if module, isModule := value.(*runtime.Module); isModule {
			exported, _ := module.Export(selector.Name.Value)
			return callee, callableOverloads(exported), nil, nil
		}
		if !bound {
			// parent, a native module or a built-in type name: nothing to evaluate, and none can change.
			return callee, nil, nil, nil
		}
	}
	receiver, err := e.evalExpression(selector.Object, env)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, isNull := receiver.(runtime.Null); isNull && selector.Optional {
		return nil, nil, nil, nil
	}
	frozen := *selector
	frozen.Object = &ast.PrecomputedValue{Value: receiver, Source: selector.Object.String()}
	switch receiver := receiver.(type) {
	case *runtime.Instance:
		return &frozen, lookupMethodOverloads(receiver.Class, selector.Name.Value), receiver, nil
	case *runtime.Class:
		return &frozen, lookupStaticMethodOverloads(receiver, selector.Name.Value), nil, nil
	case *runtime.Module:
		exported, _ := receiver.Export(selector.Name.Value)
		return &frozen, callableOverloads(exported), nil, nil
	}
	return &frozen, nil, nil, nil
}

func callableOverloads(value runtime.Value) []runtime.Function {
	switch value := value.(type) {
	case runtime.Function:
		if value.Bound != nil {
			return value.Bound.Overloads
		}
		return []runtime.Function{value}
	case runtime.OverloadedFunction:
		return value.Overloads
	case *runtime.Class:
		return value.Constructors
	}
	return nil
}
