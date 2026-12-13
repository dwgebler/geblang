package evaluator

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

func intWidensFor(typ *ast.TypeRef, value runtime.Value) bool {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
		return typ != nil && runtime.CanWidenInt(value, runtime.IntWidensTo(typ))
	}
	return false
}

// widenIntFor converts an int value bound for a slot of type typ when that slot widens ints.
func widenIntFor(typ *ast.TypeRef, value runtime.Value) runtime.Value {
	if !intWidensFor(typ, value) {
		return value
	}
	widened, _ := runtime.WidenInt(value, runtime.IntWidensTo(typ))
	return widened
}

func widenFieldValue(instance *runtime.Instance, name string, value runtime.Value) runtime.Value {
	if instance == nil || instance.Class == nil {
		return value
	}
	check := resolveFieldCheck(instance.Class, name)
	if intWidensFor(check.declared, value) || check.params == nil {
		return widenIntFor(check.declared, value)
	}
	widened, _ := widenBoundInt(check.declared, value, runtime.DeclaringClassBindings(instance, check.declaring), nil)
	return widened
}

func widenStaticValue(class *runtime.Class, name string, value runtime.Value) runtime.Value {
	return widenIntFor(class.StaticTypes[name], value)
}

// widenBoundInt converts an int in a slot whose type names a type parameter bound to decimal or float.
func widenBoundInt(typ *ast.TypeRef, value runtime.Value, bindings map[string]string, env *runtime.Environment) (runtime.Value, bool) {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
	default:
		return value, false
	}
	if typ == nil {
		return value, false
	}
	if bound, changed := runtime.SubstituteTypeBindings(typ, bindings, boundTypeRefOrNil); changed && bound != nil {
		if widened, ok := runtime.WidenInt(value, runtime.IntWidensTo(bound)); ok {
			return widened, true
		}
	}
	if env != nil {
		if bound := substituteEnvBindings(typ, env); bound != nil && bound != typ {
			return runtime.WidenInt(value, runtime.IntWidensTo(bound))
		}
	}
	return value, false
}

// mayNameTypeParameter rules out the builtin scalar types, which no binding can rename.
func mayNameTypeParameter(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator != "" || len(ref.Arguments) > 0 {
		return true
	}
	switch strings.ToLower(ref.Name) {
	case "int", "any", "decimal", "float", "string", "bool", "void", "number", "bytes":
		return false
	}
	return true
}

func (e *Evaluator) boundDeclaredScalar(expected *ast.TypeRef, env *runtime.Environment, typeParams map[string]bool) *ast.TypeRef {
	if env == nil || isCollectionTypeRef(expected) || !runtime.TypeRefUsesTypeParameter(expected, typeParams) {
		return nil
	}
	bound := e.resolveTypeRef(substituteEnvBindings(expected, env), env)
	if runtime.TypeRefUsesTypeParameter(bound, typeParams) {
		return nil
	}
	return bound
}

func (e *Evaluator) checkBoundScalarVariable(expected, bound *ast.TypeRef, value runtime.Value) (runtime.Value, error) {
	if widened, ok := runtime.WidenInt(value, runtime.IntWidensTo(bound)); ok {
		return widened, nil
	}
	if matchValueToTypeRef(nil, value, bound) {
		return value, nil
	}
	declared, got := qualifyMismatch(bound, runtime.BoundTypeDisplay(expected.String(), typealias.Qualified(bound).String()), value, descriptiveTypeName(value))
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("type error: cannot assign %s to %s", got[0], declared)}
}
