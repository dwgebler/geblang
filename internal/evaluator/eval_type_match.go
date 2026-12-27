package evaluator

import (
	"cmp"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// enumVariantTest treats `[module.]Enum.Variant` as a variant test of the enum env resolves it to; a `module.Interface` or `module.Enum` name is not one.
func (e *Evaluator) enumVariantTest(ev runtime.EnumVariant, typeName string, env *runtime.Environment) (matches bool, isVariantTest bool) {
	prefix, variant, qualified := cutLastDot(typeName)
	if !qualified {
		return false, false
	}
	module, name, ok := e.typeIdentity(prefix, env)
	if !ok {
		return false, false
	}
	return runtime.IsNominal(ev.Enum, module, name) && strings.EqualFold(ev.Variant, variant), true
}

// valueMatchesType (method form) also decides an error by the class identity canonicalName spells.
func (e *Evaluator) valueMatchesType(value runtime.Value, canonicalName string) bool {
	if errValue, ok := value.(runtime.Error); ok && !strings.ContainsAny(canonicalName, "<|&") {
		if module, name := runtime.SplitCanonicalTypeName(canonicalName); module != "" {
			return e.errorHasIdentity(errValue, module, name)
		}
	}
	return valueMatchesType(value, canonicalName)
}

// instanceofExact does module-exact matching for the instanceof operator when the RHS resolves to a user class or interface; handled=false falls back to name-based matching.
func (e *Evaluator) instanceofExact(value runtime.Value, typeName string, env *runtime.Environment) (bool, bool) {
	instance, isInstance := value.(*runtime.Instance)
	variant, isEnum := value.(runtime.EnumVariant)
	errValue, isError := value.(runtime.Error)
	if runtime.IsBuiltinTypeName(typeName) || strings.ContainsAny(typeName, "<|&") {
		return false, false
	}
	if isEnum {
		if matched, isVariantTest := e.enumVariantTest(variant, typeName, env); isVariantTest {
			return matched, true
		}
	}
	var resolved runtime.Value
	var module, name string
	if prefix, member, qualified := cutLastDot(typeName); qualified {
		if module = e.typeModule(prefix, env); native.IsNativeModule(module) || e.loadedModule(module) != nil {
			name = member
		}
		resolved = e.typeInModule(module, member)
	} else if value, ok, err := e.reflectLookupValue(typeName, env); err != nil {
		return false, false
	} else if ok {
		resolved = value
	} else if ambient := e.ambientTypes[e.currentModule]; ambient != nil {
		if target, found := ambient(typeName); found {
			module, name, _ = cutLastDot(target)
		}
	}
	switch decl := resolved.(type) {
	case *runtime.Class:
		module, name = decl.IdentityModule(), decl.Name
	case *runtime.Interface:
		module, name = decl.Module, decl.Name
	case *runtime.EnumDef:
		module, name = decl.Module, decl.Name
	default:
		if name == "" {
			return false, false
		}
	}
	if !isInstance && !isEnum && !isError {
		return false, !native.IsNativeModule(module)
	}
	if isEnum {
		return runtime.EnumMatchesExact(variant.Enum, module, name), true
	}
	if isError {
		return e.errorHasIdentity(errValue, module, name), true
	}
	matched := runtime.InstanceClassMatchesExact(instance.Class, module, name)
	for _, extra := range instance.ExtraTypeNames {
		if matched {
			break
		}
		matched = strings.EqualFold(simpleTypeName(extra), name)
	}
	return matched, true
}

// instanceofDecided returns the result of an any or null-nullable target, else strips the target's leading `?`.
func instanceofDecided(value runtime.Value, typeName *string) (runtime.Value, bool) {
	rest, result, decided := runtime.InstanceofNullable(value, *typeName)
	*typeName = rest
	return runtime.Bool{Value: result}, decided
}

// valueMatchesTarget is valueMatchesType with instanceof's any and nullable rules applied to typeName.
func valueMatchesTarget(value runtime.Value, typeName string) bool {
	rest, result, decided := runtime.InstanceofNullable(value, typeName)
	if decided {
		return result
	}
	return valueMatchesType(value, rest)
}

func valueMatchesType(value runtime.Value, typeName string) bool {
	if typeName == "any" || typeName == "?any" {
		return true
	}
	if sig := runtime.ParseSignatureTypeString(typeName); sig != nil {
		if _, isNull := value.(runtime.Null); isNull {
			return sig.Nullable
		}
		return runtime.ValueFitsSignature(value, sig, runtime.ScopedSignatureTypes{Scope: runtime.CallableScope(value)}, nil)
	}
	if arms, ok := splitTopLevelUnion(typeName); ok {
		for _, arm := range arms {
			if valueMatchesTarget(value, arm) {
				return true
			}
		}
		return false
	}
	if members, ok := runtime.SplitTopLevelIntersection(typeName); ok {
		for _, member := range members {
			if !valueMatchesTarget(value, member) {
				return false
			}
		}
		return true
	}
	if typeName == "iterable" {
		return forInAccepts(value)
	}
	if baseName, args, ok := splitGenericTypeName(typeName); ok {
		if baseName == "iterable" && len(args) == 1 {
			if !forInAccepts(value) {
				return false
			}
			for _, element := range runtime.IterableElementsToCheck(value) {
				if !elementValueMatches(element, args[0]) {
					return false
				}
			}
			return true
		}
		if matched, handled := matchesParameterized(value, runtime.AnyModule, simpleTypeName(baseName), args); handled {
			return matched
		}
		return collectionMatchesGenericType(value, baseName, args)
	}
	written := typeName
	typeName = simpleTypeName(typeName)
	if ev, ok := value.(runtime.EnumVariant); ok {
		if strings.EqualFold(ev.Enum.Name, typeName) {
			return true
		}
		for _, iface := range ev.Enum.Implements {
			if strings.EqualFold(iface, typeName) {
				return true
			}
		}
		return runtime.EnumImplements(ev.Enum, typeName)
	}
	if errValue, ok := value.(runtime.Error); ok {
		return runtime.ValueSatisfiesHierarchyLeaf(errValue, written)
	}
	if instance, ok := value.(*runtime.Instance); ok {
		for class := instance.Class; class != nil; class = class.Parent {
			if typeNamesEqual(class.Name, typeName) {
				return true
			}
			if classImplementsInterface(class, typeName) {
				return true
			}
		}
		for _, extra := range instance.ExtraTypeNames {
			if typeNamesEqual(simpleTypeName(extra), typeName) {
				return true
			}
		}
		// Fall through: an instance with an `__invoke` method matches
		// the `callable` family even when its class isn't named callable.
		if isCallableTypeName(typeName) && runtime.IsCallableValue(value) {
			return true
		}
		return false
	}
	// `func` / `callable` / `function` all match any callable runtime value
	// (Function, OverloadedFunction, BytecodeFunction, decorated targets).
	// This keeps `as callable` symmetrical with parameter-type matching
	// and with the VM's cast path, both of which already accept funcs.
	if isCallableTypeName(typeName) && runtime.IsCallableValue(value) {
		return true
	}
	return typeNamesEqual(value.TypeName(), typeName)
}

// matchesParameterized decides `x instanceof Base<args>` for an instance or enum variant; handled is false for any other value.
func matchesParameterized(value runtime.Value, module, name string, args []string) (matched, handled bool) {
	switch v := value.(type) {
	case *runtime.Instance:
		return runtime.InstanceMatchesParameterizedClass(v, module, name, args, nil), true
	case runtime.EnumVariant:
		return runtime.InstanceMatchesParameterizedInterface(v, module, name, args, nil), true
	}
	return false, false
}

// splitGenericTypeName splits "list<int>" / "dict<string,int>" / "?list<int>"
// into ("list", ["int"], true) / ("dict", ["string","int"], true) /
// ("list", ["int"], true). Returns (_, _, false) when the input has no
// generic-arg clause.
func splitGenericTypeName(typeName string) (string, []string, bool) {
	if strings.HasPrefix(typeName, "?") {
		typeName = typeName[1:]
	}
	lt := strings.IndexByte(typeName, '<')
	if lt < 0 || !strings.HasSuffix(typeName, ">") || runtime.IsSignatureTypeString(typeName) {
		return "", nil, false
	}
	return typeName[:lt], runtime.SplitTypeString(typeName[lt+1:len(typeName)-1], ','), true
}

func collectionMatchesGenericType(value runtime.Value, base string, args []string) bool {
	switch v := value.(type) {
	case *runtime.List:
		if base != "list" || len(args) != 1 {
			return false
		}
		if len(runtime.CollectionElementTypes(v)) >= 1 {
			return elementTagSatisfies(runtime.CollectionElementTypes(v)[0], args[0])
		}
		for _, el := range v.Items() {
			if !elementValueMatches(el, args[0]) {
				return false
			}
		}
		return true
	case runtime.Set:
		if base != "set" || len(args) != 1 {
			return false
		}
		if len(runtime.CollectionElementTypes(v)) >= 1 {
			return elementTagSatisfies(runtime.CollectionElementTypes(v)[0], args[0])
		}
		for _, e := range v.All() {
			if !elementValueMatches(e.Value, args[0]) {
				return false
			}
		}
		return true
	case runtime.Dict:
		if base != "dict" || len(args) != 2 {
			return false
		}
		if len(runtime.CollectionElementTypes(v)) >= 2 {
			return elementTagSatisfies(runtime.CollectionElementTypes(v)[0], args[0]) && elementTagSatisfies(runtime.CollectionElementTypes(v)[1], args[1])
		}
		matches := true
		v.ForEachEntry(func(_ string, e runtime.DictEntry) bool {
			if !elementValueMatches(e.Key, args[0]) || !elementValueMatches(e.Value, args[1]) {
				matches = false
				return false
			}
			return true
		})
		return matches
	}
	return false
}

// splitTopLevelUnion splits a union on depth-0 `|`, preserving `|`
// inside nested generic angle brackets.
func splitTopLevelUnion(typeName string) ([]string, bool) {
	arms := runtime.SplitTypeString(typeName, '|')
	if len(arms) < 2 {
		return nil, false
	}
	return arms, true
}

// typeNameSatisfies handles `any` and union arms over the existing
// invariance-by-name rule for tagged collections.
// checkDictWriteTags enforces a tagged dict's key and value types on
// any write path.
func checkDictWriteTags(dict runtime.Dict, key, value runtime.Value) error {
	if len(runtime.CollectionElementTypes(dict)) < 2 {
		return nil
	}
	if runtime.HasCollectionType(dict) {
		if matched, index := runtime.CollectionDictWriteMatches(dict, key, value, evalSignatureCheck); !matched {
			if index == 0 {
				return thrownError{value: runtime.Error{Class: "TypeError", Message: fmt.Sprintf("cannot use %s key in dict<%s, %s>", runtime.ElementValueName(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[1]))}}
			}
			return thrownError{value: runtime.Error{Class: "TypeError", Message: fmt.Sprintf("cannot assign %s to dict<%s, %s>", runtime.ElementValueName(value, runtime.CollectionElementTypes(dict)[1]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(value, runtime.CollectionElementTypes(dict)[1]))}}
		}
		return nil
	}
	if !collectionWriteMatches(dict, 0, key) {
		return thrownError{value: runtime.Error{Class: "TypeError", Message: fmt.Sprintf("cannot use %s key in dict<%s, %s>", runtime.ElementValueName(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[1]))}}
	}
	if !collectionWriteMatches(dict, 1, value) {
		return thrownError{value: runtime.Error{Class: "TypeError", Message: fmt.Sprintf("cannot assign %s to dict<%s, %s>", runtime.ElementValueName(value, runtime.CollectionElementTypes(dict)[1]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(value, runtime.CollectionElementTypes(dict)[1]))}}
	}
	return nil
}

// elementTagSatisfies reports whether a stored element tag meets an instanceof argument; a nullable tag needs a nullable argument.
func elementTagSatisfies(tag, want string) bool {
	if want == "any" || want == "?any" {
		return true
	}
	if strings.HasPrefix(tag, "?") && !elementArgAllowsNull(want) {
		return false
	}
	return typeNameSatisfies(runtime.ElementTagDisplay(strings.TrimPrefix(tag, "?")), strings.TrimPrefix(want, "?"))
}

// elementValueMatches checks one element of an untagged collection; null meets a nullable argument.
func elementValueMatches(value runtime.Value, want string) bool {
	if _, isNull := value.(runtime.Null); isNull {
		return want == "any" || elementArgAllowsNull(want)
	}
	return valueMatchesType(value, strings.TrimPrefix(want, "?"))
}

func elementArgAllowsNull(want string) bool {
	if strings.HasPrefix(want, "?") {
		return true
	}
	for _, arm := range strings.Split(want, "|") {
		if strings.TrimSpace(arm) == "null" {
			return true
		}
	}
	return false
}

// valueSatisfiesElementTag is the element-tag write barrier: name-level
// match first, then the value's class hierarchy (subclass and
// implementer writes into honestly-tagged collections are legal).
// elementTagBase drops a stored tag's nullable marker; instanceof and
// reflect read the base type, leaving nullability to the write barrier.
func elementTagBase(s string) string {
	return runtime.ElementTagDisplay(strings.TrimPrefix(s, "?"))
}

// elementTagName renders a generic argument as a stored element tag,
// preserving a leading ? so the write barrier can accept null.
func elementTagName(ref *ast.TypeRef) string {
	if ref == nil {
		return ""
	}
	tag := ref.Name
	if ref.CanonicalName != "" && ref.Operator == "" && len(ref.Arguments) == 0 {
		tag = runtime.IdentityTag(ref.Name, ref.CanonicalName)
	}
	if ref.Nullable {
		return "?" + tag
	}
	return tag
}

func valueSatisfiesElementTag(value runtime.Value, tag string) bool {
	// A nullable element tag (?T) accepts null; otherwise match the base.
	if strings.HasPrefix(tag, "?") {
		if _, ok := value.(runtime.Null); ok {
			return true
		}
		tag = tag[1:]
	}
	if written, canonical, ok := runtime.SplitIdentityTag(tag); ok {
		switch value.(type) {
		case *runtime.Instance, runtime.EnumVariant, runtime.Error:
			module, name := runtime.SplitCanonicalTypeName(canonical)
			return runtime.ValueIsNominalType(value, module, name)
		}
		tag = written
	}
	if typeNameSatisfies(value.TypeName(), tag) {
		return true
	}
	if arms, ok := splitTopLevelUnion(tag); ok {
		for _, arm := range arms {
			if valueSatisfiesElementTag(value, arm) {
				return true
			}
		}
		return false
	}
	return runtime.ValueSatisfiesHierarchyLeaf(value, simpleTypeName(strings.TrimSpace(tag)))
}

func typeNameSatisfies(have, want string) bool {
	if want == "any" || want == "?any" {
		return true
	}
	if arms, ok := splitTopLevelUnion(want); ok {
		for _, arm := range arms {
			if typeNameSatisfies(have, arm) {
				return true
			}
		}
		return false
	}
	if isCallableTypeName(want) && isCallableTypeName(have) {
		return true
	}
	return typeNamesEqual(have, want)
}

func (e *Evaluator) checkTypeParamConstraints(fn runtime.Function, callEnv *runtime.Environment) error {
	if len(fn.TypeParamConstraints) == 0 {
		return nil
	}
	for name, constraint := range fn.TypeParamConstraints {
		boundName, ok := callEnv.GetTypeBinding(name)
		if !ok {
			continue
		}
		if err := e.checkConstraintSatisfied(boundName, name, constraint, callEnv); err != nil {
			return err
		}
	}
	return nil
}

func (e *Evaluator) checkClassTypeParamConstraints(class *runtime.Class, bindings map[string]string) error {
	if class == nil || len(class.TypeParamConstraints) == 0 {
		return nil
	}
	env := class.Env
	for name, constraint := range class.TypeParamConstraints {
		boundName, ok := bindings[name]
		if !ok {
			continue
		}
		if err := e.checkConstraintSatisfied(boundName, name, constraint, env); err != nil {
			return err
		}
	}
	return nil
}

func (e *Evaluator) checkConstraintSatisfied(typeName, paramName string, constraint *ast.TypeRef, env *runtime.Environment) error {
	if constraint == nil || e.constraintSatisfied(typeName, constraint, env) {
		return nil
	}
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("type %s does not satisfy constraint %s for type parameter %s", runtime.DisplayTypeText(typeName), constraintDisplayString(constraint), paramName)}
}

func (e *Evaluator) constraintSatisfied(typeName string, constraint *ast.TypeRef, env *runtime.Environment) bool {
	if constraint == nil {
		return true
	}
	switch constraint.Operator {
	case "|":
		return e.constraintSatisfied(typeName, constraint.Left, env) || e.constraintSatisfied(typeName, constraint.Right, env)
	case "&":
		return e.constraintSatisfied(typeName, constraint.Left, env) && e.constraintSatisfied(typeName, constraint.Right, env)
	}
	leaf := constraint.Name
	module, name, declared := scopeTypeIdentity(leaf, env)
	if !declared {
		resolved := e.resolveTypeRef(&ast.TypeRef{Name: leaf}, env)
		if resolved.Operator != "" {
			return e.constraintSatisfied(typeName, resolved, env)
		}
		leaf = resolved.Name
		module, name = runtime.SplitCanonicalTypeName(resolved.CanonicalName)
	}
	if name != "" {
		bound, _, _ := strings.Cut(typeName, "<")
		boundModule, bare := runtime.SplitCanonicalTypeName(bound)
		if strings.EqualFold(bare, name) && strings.EqualFold(boundModule, module) {
			return true
		}
		if value, ok := e.canonicalNominal(boundModule, bare, env); ok {
			return runtime.NominalSatisfies(value, module, name)
		}
		if strings.EqualFold(bare, name) {
			return false
		}
	}
	// Identity covers primitives and exact class names.
	if typeNamesEqual(typeName, leaf) {
		return true
	}
	boundClass := e.constraintBoundClass(typeName, env)
	if boundClass == nil {
		return false
	}
	leafVal, ok := env.Get(leaf)
	if !ok {
		return false
	}
	if _, isIface := leafVal.(*runtime.Interface); isIface {
		return classImplementsInterface(boundClass, leaf)
	}
	leafClass, isClass := leafVal.(*runtime.Class)
	return isClass && runtime.InstanceClassMatchesExact(boundClass, leafClass.IdentityModule(), leafClass.Name)
}

// scopeTypeIdentity is the declaring module and name of the type that a bare, unaliased name binds in env.
func scopeTypeIdentity(name string, env *runtime.Environment) (string, string, bool) {
	value, ok := env.Get(name)
	if !ok {
		return "", "", false
	}
	if _, aliased := env.GetTypeAlias(name); aliased {
		return "", "", false
	}
	switch nominal := value.(type) {
	case *runtime.Class:
		return nominal.IdentityModule(), nominal.Name, true
	case *runtime.EnumDef:
		return nominal.Module, nominal.Name, true
	case *runtime.Interface:
		module, bare := runtime.SplitCanonicalTypeName(runtime.QualifiedTypeName(nominal.Module, nominal.Name))
		return module, bare, true
	}
	return "", "", false
}

// canonicalNominal finds the class or enum that module declares as name; the entry script has no module name.
func (e *Evaluator) canonicalNominal(module, name string, env *runtime.Environment) (runtime.Value, bool) {
	if value, ok := env.Get(name); ok && runtime.IsNominal(value, module, name) {
		return value, true
	}
	if module == runtime.BuiltinModule {
		class, ok := runtime.BuiltinErrorClass(name)
		return class, ok
	}
	value := e.typeInModule(module, name)
	return value, runtime.IsNominal(value, module, name)
}

// constraintBoundClass resolves a type argument's class, falling back to the cross-module registry for a class declared outside the generic's module.
func (e *Evaluator) constraintBoundClass(typeName string, env *runtime.Environment) *runtime.Class {
	if value, ok := env.Get(typeName); ok {
		if class, isClass := value.(*runtime.Class); isClass {
			return class
		}
	}
	bare := typeName
	if dot := strings.LastIndexByte(bare, '.'); dot >= 0 {
		bare = bare[dot+1:]
	}
	if value, ok := e.resolveDeserializeClass(bare); ok {
		class, _ := value.(*runtime.Class)
		return class
	}
	return nil
}

// constraintDisplayString matches the VM's stored constraint expr with
// the outermost parens stripped, keeping messages byte-identical.
func constraintDisplayString(ref *ast.TypeRef) string {
	if ref == nil {
		return ""
	}
	if ref.Operator != "" {
		return constraintRefString(ref.Left) + ref.Operator + constraintRefString(ref.Right)
	}
	return cmp.Or(ref.Written, ref.Name)
}

func constraintRefString(ref *ast.TypeRef) string {
	if ref == nil {
		return ""
	}
	if ref.Operator != "" {
		return "(" + constraintRefString(ref.Left) + ref.Operator + constraintRefString(ref.Right) + ")"
	}
	return cmp.Or(ref.Written, ref.Name)
}

func typeNameFromExpression(expr ast.Expression) (string, error) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, nil
	case *ast.SelectorExpression:
		if expr.Name.Value == "type" {
			return expr.Object.String(), nil
		}
		return expr.String(), nil
	}
	return "", fmt.Errorf("expected type name, got %s", expr.String())
}

func castDunderName(target string) string {
	switch strings.ToLower(strings.TrimPrefix(target, "?")) {
	case "string":
		return "__string"
	case "int":
		return "__int"
	case "float":
		return "__float"
	case "bool":
		return "__bool"
	case "decimal":
		return "__decimal"
	case "bytes":
		return "__bytes"
	}
	return ""
}

func checkCastDunderReturn(target string, value runtime.Value) error {
	want := strings.ToLower(strings.TrimPrefix(target, "?"))
	switch want {
	case "string":
		if _, ok := value.(runtime.String); !ok {
			return fmt.Errorf("__string must return string, got %s", value.TypeName())
		}
	case "int":
		switch value.(type) {
		case runtime.SmallInt, runtime.Int:
		default:
			return fmt.Errorf("__int must return int, got %s", value.TypeName())
		}
	case "float":
		if _, ok := value.(runtime.Float); !ok {
			return fmt.Errorf("__float must return float, got %s", value.TypeName())
		}
	case "bool":
		if _, ok := value.(runtime.Bool); !ok {
			return fmt.Errorf("__bool must return bool, got %s", value.TypeName())
		}
	case "decimal":
		if _, ok := value.(runtime.Decimal); !ok {
			return fmt.Errorf("__decimal must return decimal, got %s", value.TypeName())
		}
	case "bytes":
		if _, ok := value.(runtime.Bytes); !ok {
			return fmt.Errorf("__bytes must return bytes, got %s", value.TypeName())
		}
	}
	return nil
}

func castValue(value runtime.Value, target string) (runtime.Value, error) {
	if valueMatchesType(value, target) {
		return value, nil
	}
	/* Nullable targets accept null directly; non-null values fall
	 * through to the underlying type's cast logic. */
	if strings.HasPrefix(target, "?") {
		if _, isNull := value.(runtime.Null); isNull {
			return runtime.Null{}, nil
		}
		return castValue(value, target[1:])
	}
	switch target {
	case "string":
		/* `bytes as string` decodes UTF-8 (errors on invalid bytes)
		 * rather than producing the hex form `value.Inspect()` returns
		 * for bytes. Other types still use `Inspect()` as the canonical
		 * string representation. */
		if v, ok := value.(runtime.Bytes); ok {
			if !utf8.Valid(v.Value) {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: "bytes value is not valid UTF-8"}
			}
			return runtime.String{Value: string(v.Value)}, nil
		}
		if text, ok := native.DateTimeText(value); ok {
			return runtime.String{Value: text}, nil
		}
		return runtime.String{Value: value.Inspect()}, nil
	case "int":
		switch v := value.(type) {
		case runtime.String:
			value, err := runtime.ParseIntText(v.Value)
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			return value, nil
		case runtime.Decimal:
			/* Truncate toward zero: matches the C/Java/Go integer-
			 * cast convention. Use big.Int division of num/den so
			 * arbitrary-precision decimals round correctly. */
			num := new(big.Int).Set(v.Value.Num())
			den := v.Value.Denom()
			q := new(big.Int).Quo(num, den)
			return runtime.Int{Value: q}, nil
		case runtime.Float:
			return native.FloatToInt(v.Value)
		case runtime.Bool:
			if v.Value {
				return runtime.SmallInt{Value: 1}, nil
			}
			return runtime.SmallInt{Value: 0}, nil
		}
	case "decimal":
		switch v := value.(type) {
		case runtime.SmallInt:
			return native.SmallIntToDecimal(v), nil
		case runtime.Int:
			return intToDecimal(v), nil
		case runtime.Float:
			value, err := runtime.NewDecimalLiteral(strconv.FormatFloat(v.Value, 'g', -1, 64))
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			return value, nil
		case runtime.String:
			value, err := runtime.ParseDecimalText(v.Value)
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			return value, nil
		}
	case "float":
		switch v := value.(type) {
		case runtime.SmallInt:
			return runtime.Float{Value: float64(v.Value)}, nil
		case runtime.Int:
			f, _ := new(big.Rat).SetInt(v.Value).Float64()
			return runtime.Float{Value: f}, nil
		case runtime.Decimal:
			f, _ := v.Value.Float64()
			return runtime.Float{Value: f}, nil
		case runtime.String:
			f, err := strconv.ParseFloat(v.Value, 64)
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			return runtime.Float{Value: f}, nil
		}
	case "bool":
		switch v := value.(type) {
		case runtime.Bool:
			return v, nil
		case runtime.SmallInt:
			return runtime.Bool{Value: v.Value != 0}, nil
		case runtime.Int:
			return runtime.Bool{Value: v.Value.Sign() != 0}, nil
		case runtime.Float:
			return runtime.Bool{Value: v.Value != 0}, nil
		case runtime.Decimal:
			return runtime.Bool{Value: v.Value.Sign() != 0}, nil
		case runtime.String:
			switch v.Value {
			case "true":
				return runtime.Bool{Value: true}, nil
			case "false":
				return runtime.Bool{Value: false}, nil
			}
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("cannot cast %s to %s", value.TypeName(), runtime.DisplayTypeText(target))}
		case runtime.Null:
			return runtime.Bool{Value: false}, nil
		}
	case "bytes":
		/* `string as bytes` encodes UTF-8. Go strings are already UTF-8,
		 * so we copy out the underlying byte sequence. The inverse
		 * (`bytes as string`) is handled below. */
		if v, ok := value.(runtime.String); ok {
			b := make([]byte, len(v.Value))
			copy(b, v.Value)
			return runtime.Bytes{Value: b}, nil
		}
	case "list":
		/* `set as list` materializes in iteration order (the underlying
		 * map's range order; not insertion order - sets are unordered
		 * by design). To get a deterministic order, sort the result. */
		if v, ok := value.(runtime.Set); ok {
			out := make([]runtime.Value, 0, v.Len())
			for _, entry := range v.All() {
				out = append(out, entry.Value)
			}
			return &runtime.List{Elements: out}, nil
		}
	case "set":
		/* `list as set` de-duplicates. First occurrence wins; later
		 * duplicates are dropped. */
		if v, ok := value.(*runtime.List); ok {
			items := v.Items()
			elements := make(map[string]runtime.SetEntry, len(items))
			for _, elem := range items {
				k, err := native.DictKeyChecked(elem)
				if err != nil {
					return nil, err
				}
				if _, seen := elements[k]; seen {
					continue
				}
				elements[k] = runtime.SetEntry{Value: elem}
			}
			return runtime.NewSet(elements), nil
		}
	}
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("cannot cast %s to %s", value.TypeName(), runtime.DisplayTypeText(target))}
}

func primitiveConversionTarget(name string) (string, bool) {
	switch name {
	case "toInt":
		return "int", true
	case "toDecimal":
		return "decimal", true
	case "toFloat":
		return "float", true
	case "toBool":
		return "bool", true
	}
	return "", false
}

// snapshotEnvTypeBindings walks the environment chain and copies the
// accumulated type-parameter bindings into a fresh map. Used when a
// FunctionLiteral or identifier-as-callable creates a function value
// whose enclosing scope has active generic bindings.
func snapshotEnvTypeBindings(env *runtime.Environment) map[string]string {
	if env == nil {
		return nil
	}
	out := map[string]string{}
	for _, name := range env.TypeBindingNames() {
		if v, ok := env.GetTypeBinding(name); ok {
			out[name] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// matchValueToTypeRefWith is matchValueToTypeRef extended with an
// inheritedBindings map. When a type-parameter name in the spec is not
// declared by the function being entered but IS bound by the caller's
// outer generic frame, the binding's concrete type is substituted and
// re-checked.
func matchValueToTypeRefWith(typeParams map[string]bool, inherited map[string]string, value runtime.Value, typ *ast.TypeRef) bool {
	if typ == nil {
		return true
	}
	if len(inherited) > 0 && typ.Operator == "" && len(typ.Arguments) == 0 && !typ.ListAlias {
		if bound, ok := inherited[typ.Name]; ok && bound != "" {
			// Substitute the concrete type and re-check via the
			// existing path.
			substituted := &ast.TypeRef{Token: typ.Token, Name: bound, Nullable: typ.Nullable}
			if parsed := boundTypeRefOrNil(bound); parsed != nil {
				copied := *parsed
				substituted = &copied
				if typ.Nullable {
					substituted = copied.NullableForm()
				}
			}
			return runtime.MatchesCheckedCast(value, substituted, func(value runtime.Value, typ *ast.TypeRef) bool { return matchValueToTypeRef(typeParams, value, typ) })
		}
	}
	if len(inherited) > 0 {
		if substituted, ok := runtime.SubstituteNestedTypeBindings(typ, inherited, boundTypeRefOrNil); ok {
			return runtime.MatchesCheckedCast(value, substituted, func(value runtime.Value, typ *ast.TypeRef) bool { return matchValueToTypeRef(typeParams, value, typ) })
		}
	}
	return matchValueToTypeRef(typeParams, value, typ)
}

// substituteEnvBindings replaces ref's bound type-parameter names with their canonical bindings.
func substituteEnvBindings(ref *ast.TypeRef, env *runtime.Environment) *ast.TypeRef {
	bindings := map[string]string{}
	collectEnvBindings(ref, env, bindings)
	out, _ := runtime.SubstituteTypeBindings(ref, bindings, boundTypeRefOrNil)
	return out
}

func collectEnvBindings(ref *ast.TypeRef, env *runtime.Environment, bindings map[string]string) {
	if ref == nil {
		return
	}
	if bound, ok := env.GetTypeBinding(ref.Name); ok && bound != "" {
		bindings[ref.Name] = bound
	}
	collectEnvBindings(ref.Left, env, bindings)
	collectEnvBindings(ref.Right, env, bindings)
	for _, arg := range ref.Arguments {
		collectEnvBindings(arg, env, bindings)
	}
}

var canonicalBoundRefs sync.Map

// boundTypeRefOrNil parses a stored binding, which names its types module-canonically wherever it is checked.
func boundTypeRefOrNil(bound string) *ast.TypeRef {
	if cached, ok := canonicalBoundRefs.Load(bound); ok {
		ref, _ := cached.(*ast.TypeRef)
		return ref
	}
	parsed, _ := parsedBoundTypeRef(bound)
	ref := runtime.CanonicalBindingRef(parsed)
	canonicalBoundRefs.Store(bound, ref)
	return ref
}

func returnTypeChecked(fn runtime.Function) bool {
	ref := fn.ReturnType
	if ref == nil || fn.IsGenerator || (fn.OwnerClass != nil && fn.OwnerClass.Name == fn.Name) {
		return false
	}
	if ref.Operator != "" {
		return true
	}
	switch ref.Name {
	case "", "void":
		return false
	}
	return !isAnyTypeRef(ref)
}

// isAnyTypeRef reports the type any, which any[] also names.
func isAnyTypeRef(ref *ast.TypeRef) bool {
	return ref.Name == "any" && !ref.ListAlias
}

// returnTypeScopes resolves an expected type by its canonical name and a declared one in the scope of its function.
type returnTypeScopes struct {
	e   *Evaluator
	env *runtime.Environment
}

func (s returnTypeScopes) ExpectedIdentity(ref *ast.TypeRef) (string, string, bool) {
	return nominalIdentity(ref, nil)
}

func (s returnTypeScopes) DeclaredIdentity(ref *ast.TypeRef) (string, string, bool) {
	switch declared := s.DeclaredNominal(ref).(type) {
	case *runtime.Class:
		return declared.IdentityModule(), declared.Name, true
	case *runtime.Interface:
		return declared.Module, declared.Name, true
	case *runtime.EnumDef:
		return declared.Module, declared.Name, true
	}
	return nominalIdentity(ref, nil)
}

func (s returnTypeScopes) DeclaredNominal(ref *ast.TypeRef) runtime.Value {
	if s.env != nil {
		if declared, found, _ := s.e.resolveTypeValue(ref, s.env); found {
			return declared
		}
	}
	if class, builtin := runtime.BuiltinErrorClass(ref.Name); builtin {
		return class
	}
	return nil
}

// returnFit ranks how well what fn returns suits the type its call site expects.
func (e *Evaluator) returnFit(fn runtime.Function, expected *ast.TypeRef) runtime.ReturnFit {
	if expected == nil {
		return runtime.ReturnExact
	}
	declared, typeParams, async, scopes := e.declaredReturn(fn)
	return runtime.FitCall(expected, declared, typeParams, async, scopes)
}

func (e *Evaluator) returnRank(fn runtime.Function, expected *ast.TypeRef) runtime.ReturnRank {
	declared, typeParams, async, scopes := e.declaredReturn(fn)
	return runtime.RankReturn(expected, declared, typeParams, async, scopes)
}

func (e *Evaluator) declaredReturn(fn runtime.Function) (declared *ast.TypeRef, typeParams map[string]bool, async bool, scopes returnTypeScopes) {
	env := fn.Env
	if fn.OriginalEnv != nil {
		fn.ReturnType, env = fn.OriginalReturnType, fn.OriginalEnv
	}
	return fn.ReturnType, functionTypeParameterSetOrNil(fn), (fn.Async || fn.DecoratedAsync) && !fn.IsGenerator, returnTypeScopes{e: e, env: env}
}

func valueMatchesTypeRef(typeParams map[string]bool, value runtime.Value, typ *ast.TypeRef) bool {
	if typ == nil || typ.Operator != "" || isAnyTypeRef(typ) {
		return true
	}
	if _, ok := value.(runtime.Null); ok {
		return typ.Nullable
	}
	typeName := simpleTypeName(typ.Name)
	if typ.ListAlias || typeName == "list" {
		return value.TypeName() == "list"
	}
	if typeName == "set" {
		return value.TypeName() == "set"
	}
	if typeName == "dict" {
		return value.TypeName() == "dict"
	}
	if module, name, ok := nominalIdentity(typ, typeParams); ok {
		switch v := value.(type) {
		case *runtime.Instance:
			return runtime.ValueIsNominalType(v, module, name) && instanceMatchesTypeArgs(typeParams, v, typ)
		case runtime.EnumVariant:
			return runtime.ValueIsNominalType(v, module, name) && interfaceTypeArgsMatch(typeParams, v, typ)
		case runtime.Error:
			return runtime.ValueIsNominalType(v, module, name)
		default:
			if !native.IsNativeModule(module) {
				return false
			}
		}
	}
	if typeName == "Task" {
		if _, ok := value.(*runtime.Task); ok {
			return true
		}
		/* Not the runtime async Task. Fall through so a user-defined
		 * class named `Task` still matches its own instance. The
		 * built-in runtime Task is reachable only through `async`-
		 * returning callsites, so masking a user class with this
		 * name would otherwise reject every dispatch. */
	}
	if isCallableTypeName(typeName) {
		if typ.Signature {
			return runtime.ValueFitsSignature(value, typ, runtime.ScopedSignatureTypes{TypeParams: typeParams, Scope: runtime.CallableScope(value)}, nil)
		}
		return runtime.IsCallableValue(value)
	}
	if typeName == "iterable" {
		return forInAccepts(value)
	}
	if isGeneratorTypeName(typeName) {
		_, ok := value.(*runtime.Generator)
		return ok
	}
	if typeNamesEqual(value.TypeName(), typ.Name) {
		if instance, ok := value.(*runtime.Instance); ok && !instanceMatchesTypeArgs(typeParams, instance, typ) {
			return false
		}
		return true
	}
	if errValue, ok := value.(runtime.Error); ok {
		return runtime.ValueSatisfiesHierarchyLeaf(errValue, typ.Name)
	}
	if ev, ok := value.(runtime.EnumVariant); ok {
		return runtime.EnumImplements(ev.Enum, simpleTypeName(typ.Name)) && interfaceTypeArgsMatch(typeParams, ev, typ)
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return false
	}
	for class := instance.Class.Parent; class != nil; class = class.Parent {
		if typeNamesEqual(class.Name, typ.Name) {
			if !instanceMatchesTypeArgs(typeParams, instance, typ) {
				return false
			}
			return true
		}
	}
	return classImplementsInterface(instance.Class, simpleTypeName(typ.Name)) && instanceMatchesTypeArgs(typeParams, instance, typ)
}

func nominalIdentity(typ *ast.TypeRef, typeParams map[string]bool) (string, string, bool) {
	if typeParams[typ.Name] {
		return "", "", false
	}
	if typ.CanonicalName == "" {
		if runtime.IsBuiltinErrorClass(typ.Name) {
			return runtime.BuiltinModule, typ.Name, true
		}
		return "", "", false
	}
	if runtime.IsLanguageTypeName(typ.CanonicalName) {
		return "", "", false
	}
	module, name := runtime.SplitCanonicalTypeName(typ.CanonicalName)
	return module, name, true
}

// instanceMatchesTypeArgs enforces invariance on the type arguments of a
// reified generic class instance. When the parameter type carries explicit
// arguments (e.g. `Box<Base>`) the instance's `TypeBindings` must match
// each argument exactly - a `Box<Sub>` is NOT a `Box<Base>` even though
// `Sub extends Base`, because mutating methods on the parameter could
// otherwise insert a sibling `Base` subtype that violates the original
// container's declared element type.
//
// When the parameter type carries no arguments, or the instance has no
// recorded bindings (raw polymorphic construction), the check passes -
// invariance only fires when both sides explicitly carry type arguments.
func instanceMatchesTypeArgs(typeParams map[string]bool, instance *runtime.Instance, typ *ast.TypeRef) bool {
	if instance == nil || typ == nil || len(typ.Arguments) == 0 {
		return true
	}
	module, name, ok := nominalIdentity(typ, typeParams)
	if !ok {
		module, name = runtime.AnyModule, simpleTypeName(typ.Name)
	}
	declaring := runtime.DeclaringAncestor(instance.Class, module, name)
	if declaring == nil {
		return interfaceTypeArgsMatch(typeParams, instance, typ)
	}
	if len(declaring.TypeParameters) == 0 {
		return true
	}
	if !instance.HasTypeBindings() {
		return true
	}
	bindings := runtime.DeclaringClassBindings(instance, declaring)
	for i, arg := range typ.Arguments {
		if i >= len(declaring.TypeParameters) {
			break
		}
		if arg == nil || (arg.Operator == "" && arg.Name == "") || isAnyTypeRef(arg) || typeParams[strings.ToLower(arg.Name)] {
			continue
		}
		paramName := declaring.TypeParameters[i]
		bound, ok := bindings[paramName]
		if !ok || bound == "" || isOwnTypeParameter(declaring.TypeParameters, bound) {
			continue
		}
		if !typeArgMatchesBinding(typeParams, bound, arg) {
			return false
		}
	}
	return true
}

func typeArgMatchesBinding(typeParams map[string]bool, bound string, arg *ast.TypeRef) bool {
	if runtime.TypeRefUsesTypeParameter(arg, typeParams) {
		return runtime.BindingMatchesTypeArgPattern(bound, arg, typeParams, typealias.EquivalentNames)
	}
	return typealias.EquivalentNames(bound, typealias.Qualified(arg).String())
}

// interfaceTypeArgsMatch checks typ's arguments against those the instance's or enum's implements clauses bind; an unbound one accepts anything.
func interfaceTypeArgsMatch(typeParams map[string]bool, instance runtime.Value, typ *ast.TypeRef) bool {
	module, name := runtime.AnyModule, simpleTypeName(typ.Name)
	if typ.CanonicalName != "" {
		module, name = runtime.SplitCanonicalTypeName(typ.CanonicalName)
	}
	bound, ok := runtime.InterfaceTypeArguments(instance, module, name)
	if !ok {
		return true
	}
	for i, arg := range typ.Arguments {
		if i >= len(bound) {
			break
		}
		if arg == nil || (arg.Operator == "" && arg.Name == "") || isAnyTypeRef(arg) || typeParams[strings.ToLower(arg.Name)] || bound[i] == "" {
			continue
		}
		if !typeArgMatchesBinding(typeParams, bound[i], arg) {
			return false
		}
	}
	return true
}

// A binding naming the class's own type parameter was never resolved.
func isOwnTypeParameter(params []string, name string) bool {
	for _, p := range params {
		if strings.EqualFold(p, name) {
			return true
		}
	}
	return false
}

func simpleTypeName(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[dot+1:]
	}
	return name
}

// typeNamesEqual ignores case except for built-in names, whose other spellings name user types.
func typeNamesEqual(left, right string) bool {
	return runtime.TypeNamesMatch(simpleTypeName(left), simpleTypeName(right))
}

func isCallableTypeName(name string) bool {
	return name == "func" || name == "callable" || name == "function"
}

func isGeneratorTypeName(name string) bool {
	return name == "generator" || name == "iterable"
}

// descriptiveTypeName returns a type name including element types where detectable,
// e.g. "list<string>" instead of "list", "dict<string,int>" instead of "dict".
// For reified user-defined generic class instances it also unspools the
// recorded TypeBindings - "Container<Sub>" rather than the bare "Container" -
// so error messages about invariant-parameter mismatches surface the
// caller's actual binding rather than just the class name.
func descriptiveTypeName(value runtime.Value) string {
	switch v := value.(type) {
	case *runtime.List:
		if first, ok := v.At(0); ok {
			return "list<" + first.TypeName() + ">"
		}
		return "list"
	case runtime.Set:
		for _, entry := range v.All() {
			return "set<" + entry.Value.TypeName() + ">"
		}
		return "set"
	case runtime.Dict:
		result := "dict"
		v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			result = "dict<" + entry.Key.TypeName() + "," + entry.Value.TypeName() + ">"
			return false
		})
		return result
	case *runtime.Instance:
		if v == nil || v.Class == nil || len(v.Class.TypeParameters) == 0 || len(v.TypeBindings) == 0 {
			return value.TypeName()
		}
		parts := make([]string, 0, len(v.Class.TypeParameters))
		for _, p := range v.Class.TypeParameters {
			if bound, ok := v.TypeBindings[p]; ok && bound != "" {
				parts = append(parts, bound)
			}
		}
		if len(parts) == 0 {
			return value.TypeName()
		}
		return v.Class.Name + "<" + strings.Join(parts, ", ") + ">"
	}
	return runtime.CallableTypeName(value, nil)
}

func valueMatchesFunctionTypeRef(fn runtime.Function, value runtime.Value, typ *ast.TypeRef) bool {
	return matchValueToTypeRef(functionTypeParameterSetOrNil(fn), value, typ)
}

// matchValueToTypeRef is the recursive implementation of collection element type checking.
// typeParams is the pre-computed generic type parameter set (nil for non-generic contexts); a nil
// map is safe - Go map lookups on nil maps return the zero value.
func matchValueToTypeRef(typeParams map[string]bool, value runtime.Value, typ *ast.TypeRef) bool {
	if typ == nil || isAnyTypeRef(typ) {
		return true
	}
	if typ.Operator == "|" {
		return matchValueToTypeRef(typeParams, value, typ.Left) || matchValueToTypeRef(typeParams, value, typ.Right)
	}
	if typ.Operator == "&" {
		return matchValueToTypeRef(typeParams, value, typ.Left) && matchValueToTypeRef(typeParams, value, typ.Right)
	}
	if typ.Operator != "" {
		return true
	}
	// Generic type parameter accepts any value incl null at runtime, matching the VM.
	if typeParams[strings.ToLower(typ.Name)] {
		return true
	}
	// Null matches only a nullable type; also avoids null-deref in the element checks below.
	if _, isNull := value.(runtime.Null); isNull {
		return typ.Nullable
	}
	typeName := simpleTypeName(typ.Name)
	if isCollectionTypeRef(typ) && !runtime.TypeRefUsesTypeParameter(typ, typeParams) {
		if matched, handled := runtime.MatchCollectionType(value, typ, func(value runtime.Value, ref *ast.TypeRef) bool {
			return matchValueToTypeRef(typeParams, value, ref)
		}); handled {
			return matched
		}
	}
	if typeName == "iterable" {
		if !forInAccepts(value) {
			return false
		}
		if len(typ.Arguments) == 1 && !isAnyTypeRef(typ.Arguments[0]) && !typeParams[strings.ToLower(typ.Arguments[0].Name)] {
			for _, elem := range runtime.IterableElementsToCheck(value) {
				if !matchValueToTypeRef(typeParams, elem, typ.Arguments[0]) {
					return false
				}
			}
		}
		return true
	}
	if typ.ListAlias || typeName == "list" {
		if value.TypeName() != "list" {
			return false
		}
		var elemType *ast.TypeRef
		if typ.ListAlias {
			elemType = typ.ListForm().Arguments[0]
		} else if len(typ.Arguments) > 0 {
			elemType = typ.Arguments[0]
		}
		if elemType != nil && !isAnyTypeRef(elemType) && !typeParams[strings.ToLower(elemType.Name)] {
			lst := value.(*runtime.List)
			for _, elem := range lst.Items() {
				if !matchValueToTypeRef(typeParams, elem, elemType) {
					return false
				}
			}
		}
		return true
	}
	if typeName == "set" {
		if value.TypeName() != "set" {
			return false
		}
		if len(typ.Arguments) > 0 && !isAnyTypeRef(typ.Arguments[0]) && !typeParams[strings.ToLower(typ.Arguments[0].Name)] {
			s := value.(runtime.Set)
			for _, entry := range s.All() {
				if !matchValueToTypeRef(typeParams, entry.Value, typ.Arguments[0]) {
					return false
				}
			}
		}
		return true
	}
	if typeName == "dict" {
		if value.TypeName() != "dict" {
			return false
		}
		if len(typ.Arguments) >= 2 {
			keyIsTP := isAnyTypeRef(typ.Arguments[0]) || typeParams[strings.ToLower(typ.Arguments[0].Name)]
			valIsTP := isAnyTypeRef(typ.Arguments[1]) || typeParams[strings.ToLower(typ.Arguments[1].Name)]
			d := value.(runtime.Dict)
			if typ.Arguments[0].Name == "string" && !typ.Arguments[0].Nullable && valIsTP {
				return d.HasOnlyStringKeys()
			}
			if keyIsTP && valIsTP {
				return true
			}
			ok := true
			d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
				if !keyIsTP && !matchValueToTypeRef(typeParams, entry.Key, typ.Arguments[0]) {
					ok = false
					return false
				}
				if !valIsTP && !matchValueToTypeRef(typeParams, entry.Value, typ.Arguments[1]) {
					ok = false
					return false
				}
				return true
			})
			if !ok {
				return false
			}
		}
		return true
	}
	return valueMatchesTypeRef(typeParams, value, typ)
}

// collectionMismatchSuffix returns a detail string like " (element at index 1 is string)"
// describing the first element that fails the type check. Returns "" when no mismatch is found
// or the type has no element-type arguments to check against.
func collectionMismatchSuffix(value runtime.Value, typ *ast.TypeRef) string {
	if typ == nil {
		return ""
	}
	switch v := value.(type) {
	case *runtime.List:
		var elemType *ast.TypeRef
		if typ.ListAlias {
			elemType = typ.ListForm().Arguments[0]
		} else if len(typ.Arguments) > 0 {
			elemType = typ.Arguments[0]
		}
		if elemType == nil {
			return ""
		}
		for i, elem := range v.Items() {
			if !matchValueToTypeRef(nil, elem, elemType) {
				return fmt.Sprintf(" (element at index %d is %s)", i, runtime.CallableTypeName(elem, nil))
			}
		}
	case runtime.Set:
		if len(typ.Arguments) == 0 {
			return ""
		}
		for _, entry := range v.All() {
			if !matchValueToTypeRef(nil, entry.Value, typ.Arguments[0]) {
				return fmt.Sprintf(" (element %s is %s)", entry.Value.Inspect(), runtime.CallableTypeName(entry.Value, nil))
			}
		}
	case runtime.Dict:
		if len(typ.Arguments) < 2 {
			return ""
		}
		msg := ""
		v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			if !matchValueToTypeRef(nil, entry.Value, typ.Arguments[1]) {
				msg = fmt.Sprintf(" (value for key %s is %s)", entry.Key.Inspect(), runtime.CallableTypeName(entry.Value, nil))
				return false
			}
			return true
		})
		if msg != "" {
			return msg
		}
	}
	return ""
}

func typeRefUsesFunctionTypeParameter(fn runtime.Function, typ *ast.TypeRef) bool {
	if typ == nil {
		return false
	}
	params := functionTypeParameterSetOrNil(fn)
	if params == nil {
		return false
	}
	return runtime.TypeRefUsesTypeParameter(typ, params)
}

func functionTypeParameterSet(fn runtime.Function) map[string]bool {
	params := map[string]bool{}
	for _, name := range fn.TypeParameters {
		params[strings.ToLower(name)] = true
	}
	for _, name := range fn.OuterTypeParameters {
		params[strings.ToLower(name)] = true
	}
	return params
}

func functionTypeParameterSetOrNil(fn runtime.Function) map[string]bool {
	if len(fn.TypeParameters) == 0 && len(fn.OuterTypeParameters) == 0 {
		return nil
	}
	return functionTypeParameterSet(fn)
}

func (e *Evaluator) enclosingTypeParameters() []string {
	var names []string
	if fn := e.currentFunction(); fn != nil {
		names = append(names, fn.TypeParameters...)
		names = append(names, fn.OuterTypeParameters...)
	}
	if n := len(e.classStack); n > 0 {
		names = append(names, e.classStack[n-1].TypeParameters...)
	}
	return names
}

func (e *Evaluator) typeParamInScope(name string) bool {
	if fn := e.currentFunction(); fn != nil {
		for _, param := range fn.TypeParameters {
			if strings.EqualFold(param, name) {
				return true
			}
		}
	}
	if n := len(e.classStack); n > 0 {
		for _, param := range e.classStack[n-1].TypeParameters {
			if strings.EqualFold(param, name) {
				return true
			}
		}
	}
	return false
}

var boundTypeRefs sync.Map

// parsedBoundTypeRef caches compound binding strings; callers must copy before mutating.
func parsedBoundTypeRef(bound string) (*ast.TypeRef, bool) {
	if cached, ok := boundTypeRefs.Load(bound); ok {
		ref, _ := cached.(*ast.TypeRef)
		return ref, ref != nil
	}
	parsed, err := parser.ParseTypeRef(bound)
	if err != nil {
		parsed = nil
	}
	boundTypeRefs.Store(bound, parsed)
	return parsed, parsed != nil
}
