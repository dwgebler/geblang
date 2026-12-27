package evaluator

import (
	"cmp"
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

// typeParamValue evaluates an in-scope type parameter used as a value; handled is false when name is not a type parameter here.
func (e *Evaluator) typeParamValue(name string, env *runtime.Environment) (value runtime.Value, handled bool, err error) {
	owner, ok := e.typeParamOwner(name)
	if !ok {
		return nil, false, nil
	}
	bound, has := env.GetTypeBinding(name)
	if !has || bound == "" {
		return nil, true, runtime.TypeParamUnboundError(name, owner)
	}
	ref, _ := parsedBoundTypeRef(bound)
	kind, className, args := runtime.ClassifyTypeParamBinding(ref)
	switch kind {
	case runtime.TypeParamBindingBuiltin:
		return runtime.Type{Name: className}, true, nil
	case runtime.TypeParamBindingClass:
		class, found := e.classByBoundName(className, env)
		if !found {
			if nominal, ok := e.nominalByBoundName(className, env); ok {
				return nominal, true, nil
			}
			return nil, true, runtime.TypeNotDeclaredError{Name: className[strings.LastIndexByte(className, '.')+1:]}
		}
		if len(args) == 0 {
			return class, true, nil
		}
		return runtime.BoundClass{Class: class, TypeArgs: args}, true, nil
	}
	return nil, true, runtime.TypeParamNotClassError(name, bound)
}

func (e *Evaluator) nominalTypeParamName(object ast.Expression, env *runtime.Environment) (string, bool) {
	ident, ok := object.(*ast.Identifier)
	if !ok {
		return "", false
	}
	if _, bound := env.Get(ident.Value); bound {
		return "", false
	}
	if _, isParam := e.typeParamOwner(ident.ParamName()); !isParam {
		return "", false
	}
	bound, has := env.GetTypeBinding(ident.ParamName())
	if !has || bound == "" {
		return "", false
	}
	ref, _ := parsedBoundTypeRef(bound)
	return runtime.NominalTypeBindingName(ref)
}

func (e *Evaluator) lexicalClassTypeParams() []string {
	if fn := e.currentFunction(); fn != nil {
		return fn.ClassTypeParameters
	}
	return nil
}

// lexicalClass is the class the running function was written in.
func (e *Evaluator) lexicalClass() *runtime.Class {
	if fn := e.currentFunction(); fn != nil {
		return cmp.Or(fn.OwnerClass, fn.LexicalClass)
	}
	return nil
}

// bindCastTarget substitutes type arguments into a resolved cast target; their names belong to the caller's file, so they are pinned rather than read in env.
func (e *Evaluator) bindCastTarget(target *ast.TypeRef, env *runtime.Environment) *ast.TypeRef {
	lookup, pin := e.castTypeParamLookup(env), false
	target = typealias.ExpandOnce(target, func(name string) (string, bool) {
		bound, ok := lookup(name)
		pin = pin || ok && !runtime.IsBuiltinTypeName(bound)
		return bound, ok
	})
	if pin {
		return runtime.CanonicalBindingRef(target)
	}
	return target
}

// castTypeParamLookup substitutes bindings into a cast target; an unbound class type parameter (a raw instance) casts as any.
func (e *Evaluator) castTypeParamLookup(env *runtime.Environment) typealias.Lookup {
	return func(name string) (string, bool) {
		if bound, ok := env.GetTypeBinding(name); ok && bound != "" && bound != name {
			return bound, true
		}
		classParams := e.lexicalClassTypeParams()
		if !slices.Contains(classParams, name) {
			return "", false
		}
		own := e.currentFunction().TypeParameters
		if n := len(own) - len(classParams); n >= 0 && slices.Equal(own[n:], classParams) {
			own = own[:n]
		}
		if slices.Contains(own, name) {
			return "", false
		}
		return "any", true
	}
}

func (e *Evaluator) unboundClassTypeParamTarget(typeName string, env *runtime.Environment) (string, bool) {
	if len(e.lexicalClassTypeParams()) == 0 {
		return "", false
	}
	ref, err := parser.ParseTypeRef(typeName)
	if err != nil {
		return "", false
	}
	lookup := e.castTypeParamLookup(env)
	found := false
	expanded := typealias.Expand(ref, func(name string) (string, bool) {
		if _, bound := env.GetTypeBinding(name); bound {
			return "", false
		}
		if _, ok := lookup(name); ok {
			found = true
			return "any", true
		}
		return "", false
	}).String()
	return expanded, found
}

func (e *Evaluator) typeParamOwner(name string) (string, bool) {
	if fn := e.currentFunction(); fn != nil {
		for _, param := range fn.TypeParameters {
			if param == name {
				return functionDisplayName(*fn), true
			}
		}
		for _, param := range fn.OuterTypeParameters {
			if param == name {
				return "", true
			}
		}
	}
	if n := len(e.classStack); n > 0 && e.classStack[n-1] != nil {
		for _, param := range e.classStack[n-1].TypeParameters {
			if param == name {
				return e.classStack[n-1].Name, true
			}
		}
	}
	return "", false
}

// classByBoundName resolves a binding's class name, which is spelled as at the binding call site and may belong to another module.
func (e *Evaluator) classByBoundName(name string, env *runtime.Environment) (*runtime.Class, bool) {
	if prefix, member, qualified := cutLastDot(name); qualified {
		if class, ok := e.typeInModule(e.typeModule(prefix, env), member).(*runtime.Class); ok {
			return class, true
		}
		return e.bareClass(member)
	}
	if value, ok := env.Get(name); ok {
		if class, ok := value.(*runtime.Class); ok && class.Name == name {
			return class, true
		}
	}
	return e.bareClass(strings.TrimSpace(name))
}

// nominalByBoundName resolves a binding naming an interface or enum, spelled as classByBoundName expects.
func (e *Evaluator) nominalByBoundName(name string, env *runtime.Environment) (runtime.Value, bool) {
	if prefix, member, qualified := cutLastDot(name); qualified {
		value := e.typeInModule(e.typeModule(prefix, env), member)
		return value, runtime.IsNominalTypeValue(value)
	}
	if value, ok := env.Get(name); ok && runtime.IsNominalTypeValue(value) {
		return value, true
	}
	if iface, ok := e.bareInterface(name); ok {
		return iface, true
	}
	if enum, ok := e.bareEnum(name); ok {
		return enum, true
	}
	return nil, false
}

func boundTypeBindings(class *runtime.Class, typeArgs []string) map[string]string {
	bindings := make(map[string]string, len(typeArgs))
	for i, param := range class.TypeParameters {
		if i < len(typeArgs) {
			bindings[param] = typeArgs[i]
		}
	}
	return bindings
}

func parseBoundTypeRefOrNil(bound string) *ast.TypeRef {
	return boundTypeRefOrNil(bound)
}

// callWithTypeArgs gives a call on a bound class value the class's type arguments, as if written Box<int>(...).
func callWithTypeArgs(call *ast.CallExpression, typeArgs []string) *ast.CallExpression {
	out := *call
	out.TypeArguments = make([]*ast.TypeRef, len(typeArgs))
	for i, arg := range typeArgs {
		if ref := parseBoundTypeRefOrNil(arg); ref != nil {
			out.TypeArguments[i] = cloneTypeRef(ref)
		}
	}
	return &out
}

func mergeStringMaps(base, overlay map[string]string) map[string]string {
	if len(overlay) == 0 {
		return base
	}
	out := make(map[string]string, len(base)+len(overlay))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range overlay {
		out[k] = v
	}
	return out
}

func unwrapClassArgsAll(fns map[string]builtinFunc) map[string]builtinFunc {
	for name, fn := range fns {
		inner := fn
		fns[name] = func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
			return inner(call, runtime.UnwrapClassArgs(args))
		}
	}
	return fns
}
