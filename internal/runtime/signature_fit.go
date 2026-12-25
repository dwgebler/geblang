package runtime

import (
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

type SignatureParam struct {
	Type *ast.TypeRef
	// Shown keeps a type-parameter type the fit check erases, for messages.
	Shown    *ast.TypeRef
	Optional bool
	Variadic bool
}

// CallableShape is a callable value's declared signature; Known is false when it declares none.
type CallableShape struct {
	Known       bool
	Params      []SignatureParam
	Return      *ast.TypeRef
	ShownReturn *ast.TypeRef
}

// SignatureTypes resolves the nominal types a backend knows while checking signature types.
type SignatureTypes interface {
	// Nominal reports whether actual is assignable to target when either names a class, interface, enum or type parameter.
	Nominal(target, actual *ast.TypeRef) (assignable, known bool)
	// InvokeShape returns the __invoke signature of a class type; callable is false when the class has no __invoke.
	InvokeShape(class *ast.TypeRef) (shape CallableShape, callable bool)
}

func ShapeFromParameters(params []ast.Parameter, ret *ast.TypeRef) CallableShape {
	shape := CallableShape{Known: true, Return: ret, Params: make([]SignatureParam, len(params))}
	for i, p := range params {
		shape.Params[i] = SignatureParam{Type: p.Type, Optional: p.Default != nil, Variadic: p.Variadic}
	}
	return shape
}

func ShapeFromSignatureType(sig *ast.TypeRef) CallableShape {
	shape := CallableShape{Known: true, Return: sig.Return, Params: make([]SignatureParam, len(sig.Params))}
	for i, p := range sig.Params {
		shape.Params[i] = SignatureParam{Type: p}
	}
	return shape
}

// SignatureFits reports whether a callable with shape can stand where the signature type sig is expected.
func SignatureFits(sig *ast.TypeRef, shape CallableShape, types SignatureTypes) bool {
	if !shape.Known {
		return true
	}
	n := len(sig.Params)
	i := 0
	for _, p := range shape.Params {
		if p.Variadic {
			for ; i < n; i++ {
				if !scalarAssignable(p.Type, sig.Params[i], types) {
					return false
				}
			}
			break
		}
		if i < n {
			if !scalarAssignable(p.Type, sig.Params[i], types) {
				return false
			}
			i++
			continue
		}
		if !p.Optional {
			return false
		}
	}
	if i < n {
		return false
	}
	if sig.Return == nil || isVoidType(sig.Return) || shape.Return == nil {
		return true
	}
	return TypeAssignable(sig.Return, shape.Return, types)
}

// scalarAssignable is TypeAssignable plus the int-to-decimal/float widening a parameter applies on entry.
func scalarAssignable(target, actual *ast.TypeRef, types SignatureTypes) bool {
	if TypeAssignable(target, actual, types) {
		return true
	}
	if target == nil || actual == nil {
		return false
	}
	actual = ExpandListAliasRef(actual)
	if actual.Operator == "|" {
		actual = actual.NullableFormIf(actual.Nullable)
		return scalarAssignable(target, actual.Left, types) && scalarAssignable(target, actual.Right, types)
	}
	if actual.Operator != "" || !strings.EqualFold(actual.Name, "int") || (actual.Nullable && !acceptsNull(target)) {
		return false
	}
	return IntWidensTo(ExpandListAliasRef(target)) != ""
}

func isVoidType(t *ast.TypeRef) bool {
	return t.Operator == "" && !t.Signature && !t.Nullable && strings.EqualFold(t.Name, "void")
}

// TypeAssignable reports whether a value of declared type actual always fits declared type target; an absent or any type fits either way.
func TypeAssignable(target, actual *ast.TypeRef, types SignatureTypes) bool {
	if target == nil || actual == nil || target.Inferred || actual.Inferred {
		return true
	}
	target, actual = ExpandListAliasRef(target), ExpandListAliasRef(actual)
	if actual.Operator == "|" {
		actual = actual.NullableFormIf(actual.Nullable)
		return TypeAssignable(target, actual.Left, types) && TypeAssignable(target, actual.Right, types)
	}
	if actual.Operator == "&" {
		return TypeAssignable(target, actual.Left, types) || TypeAssignable(target, actual.Right, types)
	}
	if isAnyType(target) || isAnyType(actual) {
		return true
	}
	if actual.Nullable || strings.EqualFold(actual.Name, "null") {
		if !acceptsNull(target) {
			return false
		}
		if strings.EqualFold(actual.Name, "null") {
			return true
		}
		nonNull := *actual
		nonNull.Nullable = false
		actual = &nonNull
	}
	if target.Operator == "|" {
		target = target.NullableFormIf(target.Nullable)
		return TypeAssignable(target.Left, actual, types) || TypeAssignable(target.Right, actual, types)
	}
	if target.Operator == "&" {
		return TypeAssignable(target.Left, actual, types) && TypeAssignable(target.Right, actual, types)
	}
	if ast.IsCallableTypeName(target.Name) {
		return callableAssignable(target, actual, types)
	}
	tn, an := strings.ToLower(target.Name), strings.ToLower(actual.Name)
	if types != nil {
		if assignable, known := types.Nominal(target, actual); known {
			return assignable
		}
	}
	if tn == an {
		return argumentsAssignable(target, actual, types)
	}
	if tn == "iterable" {
		switch an {
		case "list", "set", "dict", "generator", "range", "string", "bytes":
			return true
		}
	}
	return false
}

func callableAssignable(target, actual *ast.TypeRef, types SignatureTypes) bool {
	if ast.IsCallableTypeName(actual.Name) {
		if !target.Signature || !actual.Signature {
			return true
		}
		return SignatureFits(target, ShapeFromSignatureType(actual), types)
	}
	if types == nil {
		return false
	}
	shape, callable := types.InvokeShape(actual)
	if !callable {
		return false
	}
	return !target.Signature || SignatureFits(target, shape, types)
}

func argumentsAssignable(target, actual *ast.TypeRef, types SignatureTypes) bool {
	if len(target.Arguments) == 0 || len(actual.Arguments) == 0 {
		return true
	}
	if len(target.Arguments) != len(actual.Arguments) {
		return false
	}
	for i := range target.Arguments {
		if !TypeAssignable(target.Arguments[i], actual.Arguments[i], types) {
			return false
		}
	}
	return true
}

func isAnyType(t *ast.TypeRef) bool {
	return t.Operator == "" && !t.Signature && strings.EqualFold(t.Name, "any")
}

func acceptsNull(t *ast.TypeRef) bool {
	if t == nil || t.Nullable {
		return true
	}
	if t.Operator == "|" {
		return acceptsNull(t.Left) || acceptsNull(t.Right)
	}
	return t.Operator == "" && (strings.EqualFold(t.Name, "any") || strings.EqualFold(t.Name, "null"))
}

// ValueFitsSignature reports whether a callable value can stand where sig is expected; an overloaded value fits when any overload does.
func ValueFitsSignature(value Value, sig *ast.TypeRef, types SignatureTypes, backend func(Value) ([]CallableShape, bool)) bool {
	var shapes []CallableShape
	ok := false
	if backend != nil {
		shapes, ok = backend(value)
	}
	if !ok {
		shapes, ok = CallableShapes(value)
	}
	if !ok {
		return IsCallableValue(value)
	}
	for _, shape := range shapes {
		if SignatureFits(sig, shape, types) {
			return true
		}
	}
	return false
}

// CallableShapes returns the declared shapes of a callable value; ok is false for values it cannot describe.
func CallableShapes(value Value) ([]CallableShape, bool) {
	switch v := value.(type) {
	case Function:
		if v.Bound != nil && len(v.Bound.Overloads) > 0 {
			return functionShapes(v.Bound.Overloads), true
		}
		return []CallableShape{functionShape(v)}, true
	case OverloadedFunction:
		if len(v.Overloads) == 0 {
			return nil, false
		}
		return functionShapes(v.Overloads), true
	case DecoratorTarget:
		if v.Callable == nil {
			return nil, false
		}
		return CallableShapes(v.Callable)
	case *Instance:
		if v == nil || v.Class == nil {
			return nil, false
		}
		for class := v.Class; class != nil; class = class.Parent {
			if methods := class.Methods["__invoke"]; len(methods) > 0 {
				return functionShapes(methods), true
			}
		}
		return nil, true
	}
	return nil, false
}

func functionShapes(fns []Function) []CallableShape {
	shapes := make([]CallableShape, len(fns))
	for i, fn := range fns {
		shapes[i] = functionShape(fn)
	}
	return shapes
}

func functionShape(fn Function) CallableShape {
	params, ret := fn.Parameters, fn.ReturnType
	if fn.OriginalParameters != nil {
		params, ret = fn.OriginalParameters, fn.OriginalReturnType
	}
	if fn.Native != nil && params == nil {
		return CallableShape{}
	}
	shape := ShapeFromParameters(params, ret)
	if len(fn.TypeParameters) > 0 {
		shape = shape.WithoutTypeParameters(fn.TypeParameters)
	}
	if fn.ReceiverFirst {
		shape.Params = append([]SignatureParam{{}}, shape.Params...)
	}
	return shape
}

// TypeString renders the shape canonically, as func(int, string): bool; an untyped parameter shows as any.
func (shape CallableShape) TypeString() string {
	parts := make([]string, len(shape.Params))
	for i, p := range shape.Params {
		parts[i] = "any"
		if shown := firstType(p.Type, p.Shown); shown != nil {
			parts[i] = shown.String()
		}
		if p.Variadic {
			parts[i] += "..."
		}
	}
	out := "func(" + strings.Join(parts, ", ") + ")"
	if ret := firstType(shape.Return, shape.ShownReturn); ret != nil {
		out += ": " + ret.String()
	}
	return out
}

func firstType(first, second *ast.TypeRef) *ast.TypeRef {
	if first != nil {
		return first
	}
	return second
}

// CallableTypeName names a function value by its declared signature when it has exactly one; other values keep their type name.
func CallableTypeName(value Value, backend func(Value) ([]CallableShape, bool)) string {
	if _, isInstance := value.(*Instance); isInstance || !IsCallableValue(value) {
		return value.TypeName()
	}
	var shapes []CallableShape
	ok := false
	if backend != nil {
		shapes, ok = backend(value)
	}
	if !ok {
		shapes, ok = CallableShapes(value)
	}
	if !ok || len(shapes) != 1 || !shapes[0].Known {
		return value.TypeName()
	}
	return shapes[0].TypeString()
}

// ScopedSignatureTypes judges nominal types by resolving each name in the callable's defining scope.
type ScopedSignatureTypes struct {
	TypeParams map[string]bool
	Scope      *Environment
}

func (s ScopedSignatureTypes) Nominal(target, actual *ast.TypeRef) (bool, bool) {
	if s.TypeParams[strings.ToLower(target.Name)] || s.TypeParams[strings.ToLower(actual.Name)] {
		return true, true
	}
	targetBuiltin, actualBuiltin := IsBuiltinTypeName(target.Name), IsBuiltinTypeName(actual.Name)
	if targetBuiltin && actualBuiltin {
		return false, false
	}
	if targetBuiltin || actualBuiltin {
		return false, true
	}
	want, _, wantOK := s.identity(target)
	have, supertypes, haveOK := s.identity(actual)
	// An unresolvable name, such as another scope's type parameter, is left to the static checker.
	if !wantOK || !haveOK {
		return true, true
	}
	if strings.EqualFold(want, have) {
		return true, true
	}
	for _, super := range supertypes {
		if strings.EqualFold(want, resolvedTypeName(super)) {
			return true, true
		}
	}
	return false, true
}

func (s ScopedSignatureTypes) identity(ref *ast.TypeRef) (string, []*ast.TypeRef, bool) {
	name, supertypes := "", []*ast.TypeRef(nil)
	switch nominal := scopedNominal(s.Scope, ref.Name).(type) {
	case *Class:
		name, supertypes = QualifiedTypeName(nominal.IdentityModule(), nominal.Name), NominalSupertypes(nominal, ref.Arguments)
	case *Interface:
		name, supertypes = QualifiedTypeName(nominal.Module, nominal.Name), NominalSupertypes(nominal, ref.Arguments)
	case *EnumDef:
		name = QualifiedTypeName(nominal.Module, nominal.Name)
	}
	// A type resolved where it was declared keeps that identity; this scope may use its name for another type.
	if ref.CanonicalName != "" && !strings.EqualFold(name, ref.CanonicalName) {
		return ref.CanonicalName, ref.Supertypes, true
	}
	return name, supertypes, name != ""
}

// NominalSatisfies reports whether a class or enum is, inherits or implements the type name declared in module.
func NominalSatisfies(value Value, module, name string) bool {
	switch nominal := value.(type) {
	case *Class:
		return InstanceClassMatchesExact(nominal, module, name)
	case *EnumDef:
		return EnumMatchesExact(nominal, module, name)
	}
	return false
}

// IsNominal reports whether value is itself the class or enum that module declares as name.
func IsNominal(value Value, module, name string) bool {
	switch nominal := value.(type) {
	case *Class:
		return strings.EqualFold(nominal.Name, name) && moduleIdentityEqual(nominal.IdentityModule(), module)
	case *EnumDef:
		return strings.EqualFold(nominal.Name, name) && moduleIdentityEqual(nominal.Module, module)
	}
	return false
}

func scopedNominal(scope *Environment, name string) Value {
	if scope == nil {
		return nil
	}
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		value, _ := scope.Get(name)
		return value
	}
	prefix, member := name[:dot], name[dot+1:]
	if value, ok := scope.Get(prefix); ok {
		if module, ok := value.(*Module); ok {
			value, _ := module.ExportedValue(member)
			return value
		}
	}
	return nil
}

// InvokeShape is unknown for a declared class type, so any class is accepted where a callable is expected.
func (ScopedSignatureTypes) InvokeShape(*ast.TypeRef) (CallableShape, bool) {
	return CallableShape{}, true
}

// CallableScope is the scope a callable value's declared types were written in.
func CallableScope(value Value) *Environment {
	switch v := value.(type) {
	case Function:
		if v.Bound != nil && len(v.Bound.Overloads) > 0 {
			return functionScope(v.Bound.Overloads[0])
		}
		return functionScope(v)
	case OverloadedFunction:
		if len(v.Overloads) > 0 {
			return functionScope(v.Overloads[0])
		}
	case DecoratorTarget:
		if v.Callable != nil {
			return CallableScope(v.Callable)
		}
	case *Instance:
		if v != nil {
			for class := v.Class; class != nil; class = class.Parent {
				if methods := class.Methods["__invoke"]; len(methods) > 0 {
					return functionScope(methods[0])
				}
			}
		}
	}
	return nil
}

func functionScope(fn Function) *Environment {
	if fn.OriginalParameters != nil && fn.OriginalEnv != nil {
		return fn.OriginalEnv
	}
	return fn.Env
}

func resolvedTypeName(ref *ast.TypeRef) string {
	if ref.CanonicalName != "" {
		return ref.CanonicalName
	}
	return ref.Name
}

// WithoutTypeParameters leaves unchecked every declared type naming one of the callable's own type parameters.
func (shape CallableShape) WithoutTypeParameters(names []string) CallableShape {
	own := make(map[string]bool, len(names))
	for _, name := range names {
		own[strings.ToLower(name)] = true
	}
	params := make([]SignatureParam, len(shape.Params))
	for i, p := range shape.Params {
		if TypeRefUsesTypeParameter(p.Type, own) {
			p.Shown, p.Type = p.Type, nil
		}
		params[i] = p
	}
	shape.Params = params
	if TypeRefUsesTypeParameter(shape.Return, own) {
		shape.ShownReturn, shape.Return = shape.Return, nil
	}
	return shape
}

// ShapeFromMetadata builds a shape from reflected parameter metadata, whose declared types are type strings.
func ShapeFromMetadata(params []ParameterMetadata, ret string, typeParams []string) CallableShape {
	shape := CallableShape{Known: true, Return: parseDeclaredType(ret), Params: make([]SignatureParam, len(params))}
	for i, p := range params {
		shape.Params[i] = SignatureParam{Type: parseDeclaredType(p.Type), Optional: p.HasDefault, Variadic: p.Variadic}
	}
	if len(typeParams) > 0 {
		shape = shape.WithoutTypeParameters(typeParams)
	}
	return shape
}

var declaredTypeStrings sync.Map

func parseDeclaredType(typ string) *ast.TypeRef {
	if typ == "" {
		return nil
	}
	if ref, ok := declaredTypeStrings.Load(typ); ok {
		return ref.(*ast.TypeRef)
	}
	ref, err := parser.ParseTypeRef(typ)
	if err != nil {
		return nil
	}
	declaredTypeStrings.Store(typ, ref)
	return ref
}

// CompleteSignatureNominals fills the ancestry of class names inside signatures that were resolved before their class existed.
func CompleteSignatureNominals(ref *ast.TypeRef, scope *Environment) *ast.TypeRef {
	if scope == nil || !signatureNeedsAncestry(ref, false) {
		return ref
	}
	return completeNominals(ref, scope, false)
}

func signatureNeedsAncestry(ref *ast.TypeRef, inSignature bool) bool {
	if ref == nil {
		return false
	}
	if inSignature && ref.Operator == "" && !ref.Signature && len(ref.Supertypes) == 0 && !IsBuiltinTypeName(ref.Name) {
		return true
	}
	inSignature = inSignature || ref.Signature
	for _, part := range append(append([]*ast.TypeRef{ref.Left, ref.Right, ref.Return}, ref.Params...), ref.Arguments...) {
		if signatureNeedsAncestry(part, inSignature) {
			return true
		}
	}
	return false
}

func completeNominals(ref *ast.TypeRef, scope *Environment, inSignature bool) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if inSignature && out.Operator == "" && !out.Signature && len(out.Supertypes) == 0 && !IsBuiltinTypeName(out.Name) {
		switch nominal := scopedNominal(scope, out.Name).(type) {
		case *Class, *Interface, *EnumDef:
			out.Supertypes = NominalSupertypes(nominal, out.Arguments)
		}
	}
	inSignature = inSignature || ref.Signature
	out.Left, out.Right, out.Return = completeNominals(ref.Left, scope, inSignature), completeNominals(ref.Right, scope, inSignature), completeNominals(ref.Return, scope, inSignature)
	out.Params = completeAll(ref.Params, scope, inSignature)
	out.Arguments = completeAll(ref.Arguments, scope, inSignature)
	return &out
}

func completeAll(refs []*ast.TypeRef, scope *Environment, inSignature bool) []*ast.TypeRef {
	if refs == nil {
		return nil
	}
	out := make([]*ast.TypeRef, len(refs))
	for i, ref := range refs {
		out[i] = completeNominals(ref, scope, inSignature)
	}
	return out
}
