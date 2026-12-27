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

func callHasSpreadArgument(call *ast.CallExpression) bool {
	for _, arg := range call.Arguments {
		if arg.Spread {
			return true
		}
	}
	return false
}

// evalMagicCallArguments evaluates a call bound for a __call/__callStatic hook into the argument shape its declared overloads accept.
func (e *Evaluator) evalMagicCallArguments(call *ast.CallExpression, env *runtime.Environment, className, name, hook string, hooks []runtime.Function) ([]runtime.Value, error) {
	detailed, err := e.evalDetailedCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	args := make([]runtime.Value, len(detailed))
	names := make([]string, len(detailed))
	for i, arg := range detailed {
		args[i], names[i] = arg.value, arg.name
	}
	return magicHookArgs(className, name, hook, hooks, args, names)
}

func magicHookArgs(className, name, hook string, hooks []runtime.Function, args []runtime.Value, names []string) ([]runtime.Value, error) {
	overloads := make([][]string, len(hooks))
	for i, fn := range hooks {
		types := make([]string, len(fn.Parameters))
		for j, param := range fn.Parameters {
			if param.Type != nil && param.Type.Operator == "" {
				types[j] = param.Type.Name
			}
		}
		overloads[i] = types
	}
	return native.MagicCallHookArgs(className, name, hook, overloads, args, names)
}

// selectHook picks the overload of a hook that accepts args; with no match it returns the first declaration so the call reports the usual argument error.
func (e *Evaluator) selectHook(label string, hooks []runtime.Function, args []runtime.Value, expected *ast.TypeRef) (runtime.Function, error) {
	if len(hooks) == 1 {
		return hooks[0], nil
	}
	selected, err := selectOverloadBy(label, hooks, args, func(tied []runtime.Function) int { return e.preferredOverload(tied, expected) })
	if err != nil && strings.HasPrefix(err.Error(), "no matching overload") {
		return hooks[0], nil
	}
	return selected, err
}

// evalEnumNamedMethodCall binds named arguments against the enum method's declared parameters.
func (e *Evaluator) evalEnumNamedMethodCall(variant runtime.EnumVariant, name string, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	methods := variant.Enum.Methods[strings.ToLower(name)]
	if len(methods) > 1 {
		// Written type arguments have no effect on an enum method, however it is called.
		if len(call.TypeArguments) > 0 {
			untyped := *call
			untyped.TypeArguments = nil
			call = &untyped
		}
		overloads := make([]runtime.Function, len(methods))
		for i, method := range methods {
			overloads[i] = withEnumDefaultBindings(method, variant)
		}
		chosen, args, err := e.selectOverloadCall(variant.Enum.Name+"."+name, overloads, nil, call, env, nil, expected, true)
		if err != nil {
			return nil, err
		}
		return e.applyEnumMethod(chosen, args, variant)
	}
	provided, err := e.evalDetailedCallArgumentsWithHints(call, env, nil)
	if err != nil {
		return nil, err
	}
	if len(methods) == 0 {
		return nil, native.UnknownMethodError(variant.Enum.Name, name)
	}
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	args, _, err := bindEvaluatedFunctionCallArgumentsErr(methods[0], provided)
	if err != nil {
		return nil, err
	}
	return e.applyEnumMethod(methods[0], args, variant)
}

func (e *Evaluator) applyOverloadedEnumMethod(variant runtime.EnumVariant, name string, methods []runtime.Function, args []runtime.Value, expected *ast.TypeRef) (runtime.Value, error) {
	method, err := selectOverloadBy(variant.Enum.Name+"."+name, methods, args, func(tied []runtime.Function) int { return e.preferredOverload(tied, expected) })
	if err != nil {
		return nil, err
	}
	return e.applyEnumMethod(method, args, variant)
}

// enumDunder calls the enum's own or inherited method name on variant with no arguments; handled is false when the enum has none.
func (e *Evaluator) enumDunder(variant runtime.EnumVariant, name string) (runtime.Value, bool, error) {
	method, ok := e.lookupEnumMethod(variant.Enum, name)
	if !ok {
		return nil, false, nil
	}
	result, err := e.applyEnumMethod(method, nil, variant)
	return result, true, err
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
