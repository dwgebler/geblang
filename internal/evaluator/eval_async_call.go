package evaluator

import (
	"fmt"
	"strconv"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// asyncCall calls args[0] with the rest and gives its final value, running an async function's body in this evaluator.
func (e *Evaluator) asyncCall(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%s expects a function argument", call.Callee.String())
	}
	fn := args[0]
	if instance, ok := fn.(*runtime.Instance); ok {
		if method, found := e.instanceMethodValue(instance, "__invoke"); found {
			fn = method
		}
	}
	if _, ok := callbackFunction(fn); !ok {
		return nil, fmt.Errorf("%s expects a function, got %s", call.Callee.String(), fn.TypeName())
	}
	// The values are already evaluated, so the inner call reads them back by name.
	env := runtime.NewEnvironment()
	inner := &ast.CallExpression{Token: call.Token, Callee: call.Callee}
	for i, value := range args[1:] {
		slot := "arg" + strconv.Itoa(i)
		if err := env.Define(slot, value, false); err != nil {
			return nil, err
		}
		argument := ast.CallArgument{Value: &ast.Identifier{Token: call.Token, Value: slot}}
		if i+1 < len(call.Arguments) {
			argument.Name = call.Arguments[i+1].Name
		}
		inner.Arguments = append(inner.Arguments, argument)
	}
	return runtime.SettleCall(e.applyCallableValue(runsInline(fn), inner, env, nil))
}

// runsInline gives a function value whose async body runs in the call instead of starting a task.
func runsInline(value runtime.Value) runtime.Value {
	switch fn := value.(type) {
	case runtime.Function:
		return inlineForm(fn)
	case runtime.OverloadedFunction:
		fn.Overloads = inlineForms(fn.Overloads)
		return fn
	case runtime.DecoratorTarget:
		return runsInline(fn.Callable)
	}
	return value
}

func inlineForm(fn runtime.Function) runtime.Function {
	fn.AsyncInline = fn.AsyncInline || fn.Async
	fn.DecoratedAsync = false
	if fn.Bound != nil {
		bound := *fn.Bound
		bound.Overloads = inlineForms(bound.Overloads)
		fn.Bound = &bound
	}
	return fn
}

func inlineForms(forms []runtime.Function) []runtime.Function {
	out := make([]runtime.Function, len(forms))
	for i, form := range forms {
		out[i] = inlineForm(form)
	}
	return out
}
