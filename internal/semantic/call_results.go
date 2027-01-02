package semantic

import (
	"fmt"
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/binding"
	"geblang/internal/native"
)

// callResultType types a call by its callee's declared return (a class method, an imported function or, when local, a same-file function).
func (a *Analyzer) callResultType(expr ast.Expression, local bool) (typeInfo, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 {
		return typeInfo{}, false
	}
	for _, arg := range call.Arguments {
		if arg.Spread || arg.Name != nil {
			return typeInfo{}, false
		}
	}
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		if callee.Name == nil || callee.Optional {
			return typeInfo{}, false
		}
		if result, ok := a.nativeCallResult(call); ok {
			return result, true
		}
		if ident, ok := callee.Object.(*ast.Identifier); ok && a.moduleAliases[ident.Value] {
			if _, shadowed := a.lookup(ident.Value); shadowed || a.moduleFuncSigs == nil {
				return typeInfo{}, false
			}
			if a.sourceTypes != nil && a.sourceTypes.isClass(a.memberTypeName(ident.Value, callee.Name.Value)) {
				return typeInfo{}, false
			}
			sigs, ok := a.moduleFuncSigs(ident.Value, callee.Name.Value)
			if !ok {
				return typeInfo{}, false
			}
			return a.agreedReturn(sigs, len(call.Arguments))
		}
		recv, ok := a.methodReceiver(callee.Object)
		if !ok {
			return a.nativeMethodResult(call, callee)
		}
		if a.classMethodSigs == nil {
			return typeInfo{}, false
		}
		sigs, ok := a.classMethodSigs(recv.name, strings.ToLower(callee.Name.Value), a.methodReceiverArgs(recv))
		if !ok {
			return typeInfo{}, false
		}
		return a.agreedReturn(sigs, len(call.Arguments))
	case *ast.Identifier:
		if a.shadowsModuleFunction(callee.Value) {
			return typeInfo{}, false
		}
		overloads := a.functions[strings.ToLower(callee.Value)]
		if result, ok := a.nativeCallResult(call); ok {
			return result, true
		}
		if len(overloads) == 0 {
			if !a.importedNames[callee.Value] || a.moduleFuncSigs == nil || (a.sourceTypes != nil && a.sourceTypes.isClass(callee.Value)) {
				return typeInfo{}, false
			}
			sigs, ok := a.moduleFuncSigs("", callee.Value)
			if !ok {
				return typeInfo{}, false
			}
			return a.agreedReturn(sigs, len(call.Arguments))
		}
		if !local {
			return typeInfo{}, false
		}
		var result typeInfo
		found := false
		for _, overload := range overloads {
			if len(call.Arguments) < overload.minArgs || (!overload.variadic && len(call.Arguments) > len(overload.parameters)) {
				continue
			}
			if overload.decorated || overload.async || overload.generator || len(overload.typeParams) > 0 || !overload.returnType.known {
				return typeInfo{}, false
			}
			if found && !sameResult(result, overload.returnType) {
				return typeInfo{}, false
			}
			result, found = overload.returnType, true
		}
		return result, found
	}
	return typeInfo{}, false
}

// methodReceiver types the class a method call dispatches on: a statically typed instance with its type arguments, or the class itself for a static call.
func (a *Analyzer) methodReceiver(obj ast.Expression) (typeInfo, bool) {
	if class, ok := a.staticClassReceiver(obj); ok {
		return typeInfo{name: class, known: true}, true
	}
	if ident, ok := obj.(*ast.Identifier); ok && ident.Value == "parent" {
		return typeInfo{}, false
	}
	recv := a.receiverTypeName(obj)
	if !recv.known || recv.nullable || len(recv.union) > 0 || !a.isClassName(recv.name) {
		return typeInfo{}, false
	}
	return recv, true
}

// receiverTypeName types a method or field receiver, also through a method call's declared return or a let holding one.
func (a *Analyzer) receiverTypeName(expr ast.Expression) typeInfo {
	if t := a.expressionTypeName(expr); t.known {
		return t
	}
	switch e := expr.(type) {
	case *ast.CallExpression:
		if selector, ok := e.Callee.(*ast.SelectorExpression); ok && selector.Name != nil && !selector.Optional {
			if result, ok := a.methodResultType(e, selector); ok {
				return result
			}
		}
	case *ast.Identifier:
		if bound, ok := a.lookup(e.Value); ok && bound.callResult != nil {
			return *bound.callResult
		}
	case *ast.IndexExpression:
		if elem, ok := a.elementType(e); ok {
			return elem
		}
	}
	return typeInfo{}
}

// methodResultType types a class method call by the return its overloads agree on, bound to the receiver's type arguments.
func (a *Analyzer) methodResultType(call *ast.CallExpression, selector *ast.SelectorExpression) (typeInfo, bool) {
	if a.classMethodSigs == nil || len(call.TypeArguments) > 0 {
		return typeInfo{}, false
	}
	for _, arg := range call.Arguments {
		if arg.Spread || arg.Name != nil {
			return typeInfo{}, false
		}
	}
	if ident, ok := selector.Object.(*ast.Identifier); ok && a.moduleAliases[ident.Value] {
		return typeInfo{}, false
	}
	recv, ok := a.methodReceiver(selector.Object)
	if !ok {
		return typeInfo{}, false
	}
	sigs, ok := a.classMethodSigs(recv.name, strings.ToLower(selector.Name.Value), a.methodReceiverArgs(recv))
	if !ok {
		return typeInfo{}, false
	}
	result, ok := a.agreedReturn(sigs, len(call.Arguments))
	if !ok || result.name == "void" || !a.nameableHere(result) {
		return typeInfo{}, false
	}
	if _, builtin := certainBuiltin(result); builtin && a.missingMethodReports && a.resultOverridden != nil && a.resultOverridden(recv.name, strings.ToLower(selector.Name.Value), result.name) {
		return typeInfo{}, false
	}
	return result, true
}

// receiverFieldType is a field's declared type with a generic receiver's type arguments bound.
func (a *Analyzer) receiverFieldType(recv typeInfo, fieldLower string) (*ast.TypeRef, bool) {
	cls := a.classes[recv.name]
	if (len(recv.args) > 0 || (a.recordCallResults && cls.parent != "")) && a.boundFieldType != nil {
		ref, ok := a.boundFieldType(recv.name, fieldLower, a.methodReceiverArgs(recv))
		if ok && a.nameableHere(a.typeInfoFromRef(ref)) {
			return ref, true
		}
	}
	ref, ok := a.classFieldType(recv.name, fieldLower)
	if ok && refNamesAny(ref, a.unboundClassParams(cls.typeParams, len(recv.args) > 0)) {
		return nil, false
	}
	return ref, ok
}

// unboundClassParams is the class parameters a field type cannot name at this site: all of them for a parameterized receiver, else those out of scope.
func (a *Analyzer) unboundClassParams(params []string, parameterized bool) []string {
	if parameterized {
		return params
	}
	var out []string
	for _, p := range params {
		if a.typeParamScope[p] == 0 {
			out = append(out, p)
		}
	}
	return out
}

// nameableHere reports whether every type t names resolves in this file, so later checks compare it against the right declaration.
func (a *Analyzer) nameableHere(t typeInfo) bool {
	members := t.union
	if len(t.intersection) > 0 {
		members = t.intersection
	}
	if len(members) > 0 {
		for _, member := range members {
			if !a.nameableHere(member) {
				return false
			}
		}
		return true
	}
	if !t.known {
		return false
	}
	if a.typeParamScope[t.name] == 0 && !a.declaresTypeHere(t.name) {
		if a.sourceTypes == nil {
			return false
		}
		if _, ok := a.sourceTypes.decl(a.sourceTypes.root, t.name); !ok {
			return false
		}
	}
	for _, arg := range t.args {
		if !a.nameableHere(arg) {
			return false
		}
	}
	return true
}

// staticClassReceiver names the class a bare, from-imported or module-qualified class reference denotes.
func (a *Analyzer) staticClassReceiver(obj ast.Expression) (string, bool) {
	switch o := obj.(type) {
	case *ast.Identifier:
		_, local := a.classes[o.Value]
		if local || (a.importedNames[o.Value] && a.isClassName(o.Value)) {
			if bound, shadowed := a.lookup(o.Value); !shadowed || bound.name == o.Value {
				return o.Value, true
			}
		}
	case *ast.SelectorExpression:
		if ident, ok := o.Object.(*ast.Identifier); ok && o.Name != nil && !o.Optional && a.moduleAliases[ident.Value] {
			class := a.memberTypeName(ident.Value, o.Name.Value)
			if _, shadowed := a.lookup(ident.Value); !shadowed && a.isClassName(class) {
				return class, true
			}
		}
	}
	return "", false
}

func (a *Analyzer) isClassName(name string) bool {
	if _, ok := a.classes[name]; ok {
		return true
	}
	return a.sourceTypes != nil && a.sourceTypes.isClass(name)
}

// agreedReturn is the return type every overload taking argCount arguments declares, when they agree and none is generic.
func (a *Analyzer) agreedReturn(sigs []MethodSignature, argCount int) (typeInfo, bool) {
	var result typeInfo
	found := false
	for _, sig := range sigs {
		if argCount < sig.Required || (!sig.Variadic && argCount > len(sig.Params)) {
			continue
		}
		if sig.Return == nil || refNamesAny(sig.Return, sig.TypeParams) {
			return typeInfo{}, false
		}
		info := a.typeInfoFromRef(sig.Return)
		if !info.known && !(a.unionReturns && len(info.union) > 0) || (found && !sameResult(result, info)) {
			return typeInfo{}, false
		}
		result, found = info, true
	}
	return result, found
}

// sameResult is sameTypeInfo that also compares union members, in any order and at any depth.
func sameResult(left, right typeInfo) bool {
	if !sameTypeInfo(left, right) || left.nullable != right.nullable {
		return false
	}
	if !coversResults(left.union, right.union) || !coversResults(right.union, left.union) {
		return false
	}
	for i := range left.args {
		if len(right.args) != len(left.args) || !sameResult(left.args[i], right.args[i]) {
			return false
		}
	}
	return true
}

func coversResults(members, others []typeInfo) bool {
	for _, member := range members {
		if !slices.ContainsFunc(others, func(other typeInfo) bool { return sameResult(member, other) }) {
			return false
		}
	}
	return true
}

func refNamesAny(ref *ast.TypeRef, names []string) bool {
	if ref == nil {
		return false
	}
	for _, name := range names {
		if strings.EqualFold(ref.Name, name) {
			return true
		}
	}
	for _, arg := range ref.NestedTypes() {
		if refNamesAny(arg, names) {
			return true
		}
	}
	return refNamesAny(ref.Left, names) || refNamesAny(ref.Right, names)
}

// resultMisfits reports a declared call result no value of which fits target; a subclass, interface or null result that might fit stays silent.
func (a *Analyzer) resultMisfits(target, actual typeInfo) bool {
	if !target.known || !actual.known || len(target.union) > 0 || len(actual.union) > 0 {
		return false
	}
	if a.typeParamScope[target.name] > 0 || a.typeParamScope[actual.name] > 0 {
		return false
	}
	if actual.nullable && target.acceptsNull() {
		return false
	}
	if actual.name == "null" {
		return true
	}
	if target.name == actual.name && len(target.args) == len(actual.args) {
		for i := range target.args {
			if a.resultMisfits(target.args[i], actual.args[i]) {
				return true
			}
		}
		return false
	}
	t := typeInfo{name: target.name, known: true}
	v := typeInfo{name: actual.name, known: true}
	if a.isAssignable(t, v) {
		return false
	}
	tk, vk := a.staticKind(t.name), a.staticKind(v.name)
	switch {
	case tk == "" || vk == "":
		return false
	case tk == "class" && vk == "class":
		return !a.isAssignable(v, t)
	case tk == "native" || vk == "native":
		return tk == "primitive" || vk == "primitive"
	}
	return true
}

func (a *Analyzer) staticKind(name string) string {
	switch name {
	case "int", "float", "decimal", "string", "bool", "bytes", "list", "dict", "set":
		return "primitive"
	}
	if _, isInterface := a.interfaces[name]; isInterface {
		return ""
	}
	if a.isClassName(name) {
		return "class"
	}
	if name == "Type" {
		return "type"
	}
	if canonical := a.canonicalNativeType(name); strings.Contains(canonical, ".") {
		if kind, ok := native.HandleKindNamed(canonical); ok && kind.String() == canonical {
			return "handle"
		}
	}
	if a.nativeClassKind(name) {
		return "native"
	}
	return ""
}

// checkCallResultInto reports a call whose declared result cannot fit a typed target; format has one %s for the result type.
func (a *Analyzer) checkCallResultInto(target typeInfo, value ast.Expression, local bool, format string) {
	if !a.methodChecks {
		return
	}
	if known := a.expressionTypeName(value); known.known {
		return
	}
	actual, ok := a.callResultType(value, local)
	if !ok {
		var results []typeInfo
		if results, ok = a.nativeResultsByArgument(value); !ok {
			return
		}
		actual = results[0]
		if len(results) > 1 {
			actual = typeInfo{union: results}
		}
		if !slices.ContainsFunc(results, func(result typeInfo) bool { return a.misfitsEveryBranch(target, result) }) {
			return
		}
	} else if !a.resultMisfits(target, actual) {
		return
	}
	tok := tokenOfExpression(value)
	if selector, ok := value.(*ast.CallExpression).Callee.(*ast.SelectorExpression); ok {
		tok = selector.Name.Token
	}
	a.errorAt(tok, "%s", fmt.Sprintf(format, actual.display()))
}

func (a *Analyzer) misfitsEveryBranch(target, actual typeInfo) bool {
	if len(target.union) == 0 {
		return a.resultMisfits(target, actual)
	}
	return !slices.ContainsFunc(target.union, func(branch typeInfo) bool { return !a.resultMisfits(branch, actual) })
}

// checkLocalCallPartialFit reports a same-file function call whose nullable or union result only partly fits target, as a typed declaration does.
func (a *Analyzer) checkLocalCallPartialFit(target typeInfo, value ast.Expression, format string) {
	if !target.known || target.name == "any" || a.typeParamScope[target.name] > 0 {
		return
	}
	actual, ok := a.localCallResult(value)
	if !ok || !a.resultFitsSome(target, actual) || a.resultFitsAll(target, actual) {
		return
	}
	a.errorAt(tokenOfExpression(value), "%s", fmt.Sprintf(format, actual.display()))
}

// declaredUnionResult is the union or nullable type a call's callee declares to return.
func (a *Analyzer) declaredUnionResult(value ast.Expression) (typeInfo, bool) {
	if result, ok := a.localCallResult(value); ok {
		return result, true
	}
	a.unionReturns = true
	defer func() { a.unionReturns = false }()
	return a.callResultType(value, false)
}

// localCallResult is the declared result, union included, of the one same-file function overload a positional call can select.
func (a *Analyzer) localCallResult(value ast.Expression) (typeInfo, bool) {
	call, ok := value.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 {
		return typeInfo{}, false
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return typeInfo{}, false
	}
	if a.shadowsModuleFunction(ident.Value) {
		return typeInfo{}, false
	}
	for _, arg := range call.Arguments {
		if arg.Spread {
			return typeInfo{}, false
		}
	}
	var result typeInfo
	found := false
	for _, overload := range a.functions[strings.ToLower(ident.Value)] {
		if !overloadBindsCall(overload, call.Arguments) {
			continue
		}
		if found || overload.decorated || overload.async || overload.generator || len(overload.typeParams) > 0 {
			return typeInfo{}, false
		}
		result, found = overload.returnType, overload.returnType.known || len(overload.returnType.union) > 0
	}
	return result, found
}

func (a *Analyzer) resultFitsAll(target, actual typeInfo) bool {
	if len(actual.union) > 0 {
		for _, member := range actual.union {
			if !a.resultFitsAll(target, member) {
				return false
			}
		}
		return true
	}
	if !actual.known || isAnyType(actual) || a.typeParamScope[actual.name] > 0 {
		return true
	}
	if actual.name == "null" || actual.nullable {
		if !target.acceptsNull() {
			return false
		}
		if actual.name == "null" {
			return true
		}
	}
	base := actual
	base.nullable, base.declaredNullable = false, false
	return a.isAssignable(target, base)
}

func (a *Analyzer) resultFitsSome(target, actual typeInfo) bool {
	if len(actual.union) > 0 {
		for _, member := range actual.union {
			if a.resultFitsSome(target, member) {
				return true
			}
		}
		return false
	}
	if !actual.known || isAnyType(actual) || a.typeParamScope[actual.name] > 0 {
		return false
	}
	if actual.name == "null" {
		return target.acceptsNull()
	}
	base := actual
	base.nullable, base.declaredNullable = false, false
	return a.isAssignable(target, base)
}

// overloadBindsCall reports whether call's positional and named arguments bind to overload's parameters.
func overloadBindsCall(overload methodInfo, args []ast.CallArgument) bool {
	named := false
	bound := make([]binding.Arg, len(args))
	for i, arg := range args {
		if arg.Name != nil {
			bound[i].Name = arg.Name.Value
			named = true
		}
	}
	if !named {
		return len(args) >= overload.minArgs && (overload.variadic || len(args) <= len(overload.parameters))
	}
	if len(overload.paramNames) != len(overload.parameters) {
		return false
	}
	_, err := binding.Order(binding.Signature{ParamNames: overload.paramNames, HasDefault: overload.hasDefault, Variadic: overload.variadic}, bound)
	return err == nil
}

// unionValueMisfits reports a non-call value of union type not every member of which fits a non-union target; call results follow the call-result rules.
func (a *Analyzer) unionValueMisfits(target typeInfo, value ast.Expression, actual typeInfo) bool {
	if len(actual.union) == 0 || len(target.union) > 0 || len(target.intersection) > 0 || !target.known || target.name == "any" || a.typeParamScope[target.name] > 0 {
		return false
	}
	if _, isCall := value.(*ast.CallExpression); isCall {
		return false
	}
	return !a.resultFitsAll(target, actual)
}
