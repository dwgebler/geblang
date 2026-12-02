package evaluator

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func callHasNamedArgument(call *ast.CallExpression) bool {
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			return true
		}
	}
	return false
}

// evalMagicCallArguments evaluates the arguments a __call/__callStatic hook receives, rejecting named ones (explicit or dict-spread).
func (e *Evaluator) evalMagicCallArguments(call *ast.CallExpression, env *runtime.Environment, className, name, hook string) ([]runtime.Value, error) {
	mayName := false
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			mayName = true
			break
		}
	}
	if !mayName {
		return e.evalCallArguments(call, env)
	}
	detailed, err := e.evalDetailedCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	args := make([]runtime.Value, 0, len(detailed))
	for _, arg := range detailed {
		if arg.name != "" {
			return nil, native.MagicCallNamedArgsError(className, name, hook)
		}
		args = append(args, arg.value)
	}
	return args, nil
}

// evalEnumNamedMethodCall binds named arguments against the enum method's declared parameters.
func (e *Evaluator) evalEnumNamedMethodCall(variant runtime.EnumVariant, name string, call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	methods := variant.Enum.Methods[strings.ToLower(name)]
	if len(methods) == 0 {
		return nil, native.UnknownMethodError(variant.Enum.Name, name)
	}
	provided, err := e.evalDetailedCallArgumentsWithHints(call, env, nil)
	if err != nil {
		return nil, err
	}
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	var firstErr error
	for _, method := range methods {
		args, _, err := bindEvaluatedFunctionCallArgumentsErr(method, provided)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		return e.applyEnumMethod(method, args, variant)
	}
	return nil, firstErr
}

// enumMethodValue is the value of variant.name; an overloaded name dispatches each call like a direct call.
func enumMethodValue(method runtime.Function, variant runtime.EnumVariant, name string) runtime.Function {
	bound := boundEnumMethod(method, variant)
	if len(variant.Enum.Methods[strings.ToLower(name)]) > 1 {
		bound = withoutDefinitionPosition(bound)
		bound.PrimitiveReceiver, bound.PrimitiveMethod = variant, name
		bound.Async, bound.IsGenerator = false, false
	}
	return bound
}

// boundEnumMethod is an enum method value with this bound to the variant.
func boundEnumMethod(method runtime.Function, variant runtime.EnumVariant) runtime.Function {
	bound := withEnumDefaultBindings(method, variant)
	env := runtime.NewEnclosedEnvironment(method.Env)
	_ = env.Define("this", variant, false)
	bound.Env = env
	bound.ForwardThis = false
	bound.Identity = runtime.NewFunctionIdentity()
	return bound
}

// withEnumDefaultBindings binds an interface default's type parameters to the arguments the variant's enum gives that interface.
func withEnumDefaultBindings(fn runtime.Function, variant runtime.EnumVariant) runtime.Function {
	if fn.DefaultOwnerName == "" {
		return fn
	}
	bindings := withoutShadowedTypeParams(runtime.InterfaceBindings(variant, fn.DefaultOwnerModule, fn.DefaultOwnerName, fn.ClassTypeParameters), fn.TypeParameters)
	if len(bindings) == 0 {
		return fn
	}
	merged := make(map[string]string, len(bindings)+len(fn.TypeBindings))
	for k, v := range bindings {
		merged[k] = v
	}
	for k, v := range fn.TypeBindings {
		merged[k] = v
	}
	fn.TypeBindings = merged
	return fn
}

// childEnumThis is the enum receiver a deferred generator or async body starts with, including an async wrapper's own pending receiver.
func (e *Evaluator) childEnumThis() runtime.Value {
	if e.enumThisForChild != nil {
		return e.enumThisForChild
	}
	pending := e.pendingEnumThis
	e.pendingEnumThis = nil
	return pending
}
