package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

func declaredShape(params []ast.Parameter, ret *ast.TypeRef, generics []*ast.TypeParam) runtime.CallableShape {
	shape := runtime.ShapeFromParameters(params, ret)
	if len(generics) == 0 {
		return shape
	}
	names := make([]string, 0, len(generics))
	for _, g := range generics {
		if g.Name != nil {
			names = append(names, g.Name.Value)
		}
	}
	return shape.WithoutTypeParameters(names)
}

// expandSignatureAliases resolves aliases inside a signature so nominal checks see the aliased types.
func (a *Analyzer) expandSignatureAliases(ref *ast.TypeRef) *ast.TypeRef {
	expanded := ref.WithSignatureMapped(a.expandAliasRef)
	if expanded == ref {
		copied := *ref
		expanded = &copied
	}
	expanded.Nullable = false
	return expanded
}

func (a *Analyzer) expandAliasRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	if a.typeAliasLookup != nil {
		if expanded := typealias.Expand(ref, a.typeAliasLookup); expanded != ref {
			return expanded
		}
	}
	if ref.Signature {
		return ref.WithSignatureMapped(a.expandAliasRef)
	}
	return ref
}

func (a *Analyzer) signatureAccepts(sig *ast.TypeRef, actual typeInfo) bool {
	if !actual.known || actual.name == "any" {
		return true
	}
	types := analyzerSignatureTypes{a: a}
	if actual.signature != nil {
		return runtime.TypeAssignable(sig, actual.signature, types)
	}
	shapes, known := a.valueShapes(actual)
	if !known {
		return a.typeHasInvoke(actual.name)
	}
	for _, shape := range shapes {
		if runtime.SignatureFits(sig, shape, types) {
			return true
		}
	}
	return false
}

// valueShapes returns the declared shapes of a statically known callable; known is false when the type gives none.
func (a *Analyzer) valueShapes(t typeInfo) ([]runtime.CallableShape, bool) {
	switch {
	case t.functionLiteral != nil:
		return []runtime.CallableShape{runtime.ShapeFromParameters(t.functionLiteral.Parameters, t.functionLiteral.ReturnType)}, true
	case t.functionDeclaration != nil:
		decl := t.functionDeclaration
		if overloads := a.typeParamValues.topLevel[strings.ToLower(decl.Name.Value)]; len(overloads) > 1 && slices.Contains(overloads, decl) {
			shapes := make([]runtime.CallableShape, len(overloads))
			for i, overload := range overloads {
				shapes[i] = declaredShape(overload.Parameters, overload.ReturnType, overload.Generics)
			}
			return shapes, true
		}
		return []runtime.CallableShape{declaredShape(decl.Parameters, decl.ReturnType, decl.Generics)}, true
	case isCallableTypeName(t.name):
		return []runtime.CallableShape{{}}, true
	}
	if _, ok := a.classes[t.name]; ok {
		return a.invokeShapes(t.name)
	}
	if _, ok := a.interfaces[t.name]; ok {
		return a.interfaceInvokeShapes(t.name)
	}
	return nil, false
}

func (a *Analyzer) invokeShapes(className string) ([]runtime.CallableShape, bool) {
	seen := map[string]bool{}
	for current := className; current != "" && !seen[current]; {
		seen[current] = true
		class, ok := a.classes[current]
		if !ok {
			return nil, false
		}
		if overloads := class.methods["__invoke"]; len(overloads) > 0 {
			return methodShapes(overloads), true
		}
		current = class.parent
	}
	return nil, true
}

func (a *Analyzer) interfaceInvokeShapes(name string) ([]runtime.CallableShape, bool) {
	iface, ok := a.interfaces[name]
	if !ok {
		return nil, false
	}
	if overloads := iface.methods["__invoke"]; len(overloads) > 0 {
		return methodShapes(overloads), true
	}
	if iface.defaults["__invoke"] {
		return nil, false
	}
	var shapes []runtime.CallableShape
	for _, parent := range iface.parents {
		more, known := a.interfaceInvokeShapes(parent)
		if !known {
			return nil, false
		}
		shapes = append(shapes, more...)
	}
	return shapes, true
}

func methodShapes(overloads []methodInfo) []runtime.CallableShape {
	shapes := make([]runtime.CallableShape, len(overloads))
	for i, overload := range overloads {
		shapes[i] = overload.shape
	}
	return shapes
}

// analyzerSignatureTypes judges nominal types inside signatures with the analyzer's own assignability.
type analyzerSignatureTypes struct {
	a *Analyzer
}

func (t analyzerSignatureTypes) Nominal(target, actual *ast.TypeRef) (bool, bool) {
	if t.a.undeclaredTypeName(target.Name) || t.a.undeclaredTypeName(actual.Name) {
		return true, true
	}
	strict := t.a.strictNumerics
	t.a.strictNumerics = true
	defer func() { t.a.strictNumerics = strict }()
	return t.a.isAssignable(t.a.typeInfoFromRef(target), t.a.typeInfoFromRef(actual)), true
}

func (t analyzerSignatureTypes) InvokeShape(class *ast.TypeRef) (runtime.CallableShape, bool) {
	shapes, known := t.a.valueShapes(typeInfo{name: class.Name, known: true})
	if !known {
		return runtime.CallableShape{}, t.a.typeHasInvoke(class.Name)
	}
	if len(shapes) != 1 {
		return runtime.CallableShape{}, len(shapes) > 0
	}
	return shapes[0], true
}

// undeclaredTypeName reports a bare name this module does not declare, such as another signature's type parameter.
func (a *Analyzer) undeclaredTypeName(name string) bool {
	return !strings.Contains(name, ".") && !a.declaresTypeHere(name)
}

// substituteSignature replaces type parameters bound by other arguments; unbound ones stay unchecked.
func (a *Analyzer) substituteSignature(ref *ast.TypeRef, bindings map[string]typeInfo, paramSet map[string]bool) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	if ref.Signature {
		return ref.WithSignatureMapped(func(part *ast.TypeRef) *ast.TypeRef {
			return a.substituteSignature(part, bindings, paramSet)
		})
	}
	if paramSet[strings.ToLower(ref.Name)] {
		if bound, ok := bindings[strings.ToLower(ref.Name)]; ok {
			if r := a.methodTypeRef(bound); r != nil {
				return r.NullableFormIf(ref.Nullable)
			}
		}
		return ref
	}
	changed := false
	args := make([]*ast.TypeRef, len(ref.Arguments))
	for i, arg := range ref.Arguments {
		args[i] = a.substituteSignature(arg, bindings, paramSet)
		changed = changed || args[i] != arg
	}
	if !changed {
		return ref
	}
	out := *ref
	out.Arguments = args
	return &out
}

// collectSignatureBindings binds type parameters from a passed function's declared parameter and return types.
func (a *Analyzer) collectSignatureBindings(sig *ast.TypeRef, actual typeInfo, paramSet map[string]bool, bindings map[string]typeInfo) {
	var shape runtime.CallableShape
	if actual.signature != nil {
		shape = runtime.ShapeFromSignatureType(actual.signature)
	} else if shapes, known := a.valueShapes(actual); known && len(shapes) == 1 {
		shape = shapes[0]
	}
	if !shape.Known {
		return
	}
	for i, param := range sig.Params {
		if i < len(shape.Params) && !shape.Params[i].Variadic && shape.Params[i].Type != nil && !shape.Params[i].Type.Inferred {
			a.collectTypeBindings(a.typeInfoFromRef(param), a.typeInfoFromRef(shape.Params[i].Type), paramSet, bindings, nil)
		}
	}
	if sig.Return != nil && shape.Return != nil {
		a.collectTypeBindings(a.typeInfoFromRef(sig.Return), a.typeInfoFromRef(shape.Return), paramSet, bindings, nil)
	}
}
