package bytecode

import (
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
)

// unboundClassTypeParamTarget rewrites the still-unbound class type parameters in target to any; "" when none remain.
func unboundClassTypeParamTarget(target, classParams string) string {
	if classParams == "" {
		return ""
	}
	params := strings.Split(classParams, ",")
	ref, err := parser.ParseTypeRef(target)
	if err != nil {
		return ""
	}
	found := false
	expanded := typealias.Expand(ref, func(name string) (string, bool) {
		if slices.Contains(params, name) {
			found = true
			return "any", true
		}
		return "", false
	}).String()
	if !found {
		return ""
	}
	return expanded
}

// instanceofDecided pushes the result of an any or null-nullable target, else strips the target's leading `?`.
func (vm *VM) instanceofDecided(value runtime.Value, target *string) bool {
	rest, result, decided := runtime.InstanceofNullable(value, *target)
	if decided {
		vm.push(runtime.Bool{Value: result})
	}
	*target = rest
	return decided
}

// instanceofMemo caches the last class decided at an OpInstanceOfLocal; a class's ancestry is fixed once built.
type instanceofMemo struct {
	instruction *Instruction
	class       *runtime.Class
	module      string
	matched     bool
}

// instanceOfLocal decides instances and enum variants from the precomputed name; other values take the OpInstanceOf path.
func (vm *VM) instanceOfLocal(instruction *Instruction) error {
	value, err := vm.pop()
	if err != nil {
		return vm.callPropagate(*instruction, err)
	}
	if instruction.Operands[2] != 0 && runtime.IsNull(value) {
		vm.push(runtime.Bool{Value: true})
		return nil
	}
	switch v := value.(type) {
	case *runtime.Instance:
		memo := &vm.instanceofMemo
		if len(v.ExtraTypeNames) == 0 && memo.instruction == instruction && memo.class == v.Class && memo.module == vm.moduleName {
			vm.push(runtime.Bool{Value: memo.matched})
			return nil
		}
		name := vm.constantValue(instruction.Operands[1]).(runtime.String).Value
		matched := runtime.InstanceClassMatchesExact(v.Class, vm.moduleName, name)
		if len(v.ExtraTypeNames) == 0 {
			*memo = instanceofMemo{instruction: instruction, class: v.Class, module: vm.moduleName, matched: matched}
		}
		for _, extra := range v.ExtraTypeNames {
			if matched {
				break
			}
			matched = strings.EqualFold(stripModulePrefix(extra), name)
		}
		vm.push(runtime.Bool{Value: matched})
		return nil
	case runtime.EnumVariant:
		name := vm.constantValue(instruction.Operands[1]).(runtime.String).Value
		vm.push(runtime.Bool{Value: runtime.EnumMatchesExact(v.Enum, vm.moduleName, name)})
		return nil
	}
	vm.push(value)
	vm.push(vm.constantValue(instruction.Operands[0]))
	return vm.instanceOf(Instruction{Op: OpInstanceOf, Line: instruction.Line, Column: instruction.Column})
}

func (vm *VM) instanceOf(instruction Instruction) error {
	target, err := vm.popString(instruction, "instanceof target must be string")
	if err != nil {
		return err
	}
	value, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	if vm.instanceofDecided(value, &target) {
		return nil
	}
	if sig := runtime.ParseSignatureTypeString(target); sig != nil {
		vm.push(runtime.Bool{Value: vm.valueFitsSignature(nil, value, sig)})
		return nil
	}
	target = vm.expandInstanceofTarget(target)
	if vm.instanceofDecided(value, &target) {
		return nil
	}
	if len(vm.frames) > 0 && !vm.canonicalNames {
		if bindings := vm.frames[len(vm.frames)-1].typeBindings; bindings != nil {
			if bound, ok := bindings[target]; ok {
				if matched, handled := runtime.InstanceofBinding(value, bound); handled {
					vm.push(runtime.Bool{Value: matched})
					return nil
				}
				return vm.instanceOfCanonical(instruction, value, bound)
			} else if len(bindings) > 0 && strings.ContainsAny(target, "<|&[") {
				if canonical := vm.castTypeRef(vm.canonicalUnboundName(target, bindings)); canonical != nil {
					if substituted, changed := runtime.SubstituteTypeBindings(canonical, bindings, vm.castTypeRef); changed {
						return vm.instanceOfCanonical(instruction, value, substituted.String())
					}
				}
			}
		}
	}
	if len(instruction.Operands) > 0 {
		classParams, _ := vm.constantStringAt(instruction, instruction.Operands[0], "instanceof type parameters must be string")
		if unbound := unboundClassTypeParamTarget(target, classParams); unbound != "" {
			switch unbound {
			case "any":
				vm.push(runtime.Bool{Value: !runtime.IsNull(value)})
				return nil
			case "?any":
				vm.push(runtime.Bool{Value: true})
				return nil
			}
			target = unbound
		}
	}
	if vm.instanceofDecided(value, &target) {
		return nil
	}
	target = runtime.ExpandListAliasTypeName(target)
	if vm.canonicalNames {
		if matched, handled := runtime.InstanceofBinding(value, target); handled {
			vm.push(runtime.Bool{Value: matched})
			return nil
		}
	}
	if module, name, ok := vm.nominalTarget(target); ok {
		if instance, ok := value.(*runtime.Instance); ok {
			matched := runtime.InstanceClassMatchesExact(instance.Class, module, name)
			for _, extra := range instance.ExtraTypeNames {
				if matched {
					break
				}
				matched = strings.EqualFold(stripModulePrefix(extra), name)
			}
			vm.push(runtime.Bool{Value: matched})
			return nil
		}
		if ev, ok := value.(runtime.EnumVariant); ok {
			vm.push(runtime.Bool{Value: runtime.EnumMatchesExact(ev.Enum, module, name)})
			return nil
		}
		if errValue, ok := value.(runtime.Error); ok {
			vm.push(runtime.Bool{Value: vm.errorHasIdentity(errValue, module, name)})
			return nil
		}
		// Native values carry their module in TypeName, unlike class instances.
		if value.TypeName() == module+"."+name {
			vm.push(runtime.Bool{Value: true})
			return nil
		}
		if !native.IsNativeModule(module) {
			vm.push(runtime.Bool{Value: false})
			return nil
		}
		target = name
	}
	if vmCallableTypeName(target) {
		vm.push(runtime.Bool{Value: vm.isCallableValue(value)})
		return nil
	}
	if target == "iterable" {
		vm.push(runtime.Bool{Value: vm.forInAccepts(value)})
		return nil
	}
	if base, args, ok := vmSplitGenericTypeName(target); ok && base == "iterable" && len(args) == 1 {
		matched := vm.forInAccepts(value)
		if matched {
			matched, err = vm.collectionElementsAreInstances(instruction, &runtime.List{Elements: runtime.IterableElementsToCheck(value)}, "list", args)
			if err != nil {
				return err
			}
		}
		vm.push(runtime.Bool{Value: matched})
		return nil
	}
	if arms, ok := vmSplitTopLevelUnion(target); ok {
		for _, arm := range arms {
			vm.push(value)
			vm.push(runtime.String{Value: vm.instanceofArm(arm)})
			if err := vm.instanceOf(instruction); err != nil {
				return err
			}
			result, perr := vm.pop()
			if perr != nil {
				return vm.runtimeError(instruction, "%s", perr.Error())
			}
			if b, ok := result.(runtime.Bool); ok && b.Value {
				vm.push(runtime.Bool{Value: true})
				return nil
			}
		}
		vm.push(runtime.Bool{Value: false})
		return nil
	}
	if members, ok := runtime.SplitTopLevelIntersection(target); ok {
		for _, member := range members {
			vm.push(value)
			vm.push(runtime.String{Value: vm.instanceofArm(member)})
			if err := vm.instanceOf(instruction); err != nil {
				return err
			}
			result, perr := vm.pop()
			if perr != nil {
				return vm.runtimeError(instruction, "%s", perr.Error())
			}
			if b, ok := result.(runtime.Bool); !ok || !b.Value {
				vm.push(runtime.Bool{Value: false})
				return nil
			}
		}
		vm.push(runtime.Bool{Value: true})
		return nil
	}
	target = vm.canonicalGenericBase(target)
	if ev, ok := value.(runtime.EnumVariant); ok {
		// `[module.]Enum.Variant` is a variant test; a `module.Interface` or `module.Enum` qualified name falls through to the name/interface check below.
		if dot := strings.LastIndexByte(target, '.'); dot > 0 && !strings.Contains(target, "<") {
			if module, name, ok := vm.nominalIdentity(target[:dot]); ok {
				vm.push(runtime.Bool{Value: runtime.IsNominal(ev.Enum, module, name) && strings.EqualFold(ev.Variant, target[dot+1:])})
				return nil
			}
		}
		if base, gargs, isGeneric := vmSplitGenericTypeName(target); isGeneric {
			module, name := vm.genericBaseIdentity(base)
			vm.push(runtime.Bool{Value: runtime.InstanceMatchesParameterizedInterface(ev, module, name, gargs, vm.canonicalTypeName)})
			return nil
		}
		stripped := stripModulePrefix(target)
		vm.push(runtime.Bool{Value: strings.EqualFold(ev.Enum.Name, stripped) || runtime.EnumImplements(ev.Enum, stripped)})
		return nil
	}
	if instance, ok := value.(*runtime.Instance); ok {
		if base, gargs, isGeneric := vmSplitGenericTypeName(target); isGeneric {
			// Frame-bound type-param names in the args resolve first.
			if len(vm.frames) > 0 {
				if bindings := vm.frames[len(vm.frames)-1].typeBindings; bindings != nil {
					for i, a := range gargs {
						if bound, ok := bindings[a]; ok {
							gargs[i] = bound
						}
					}
				}
			}
			module, name := vm.genericBaseIdentity(base)
			vm.push(runtime.Bool{Value: runtime.InstanceMatchesParameterizedClass(instance, module, name, gargs, vm.canonicalTypeName)})
			return nil
		}
		// Try the chunk-local ClassInfo first (cheaper and lets
		// classImplements consult the per-chunk interface table).
		// Fall back to a direct walk of the runtime.Class parent
		// chain so cross-chunk class hierarchies - e.g. a class
		// imported from another module - also resolve correctly.
		stripped := stripModulePrefix(target)
		if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
			if vm.classMatches(classInfo, stripped) || vm.classImplements(classInfo, stripped) {
				vm.push(runtime.Bool{Value: true})
				return nil
			}
		}
		if runtimeClassMatches(instance.Class, stripped) {
			vm.push(runtime.Bool{Value: true})
			return nil
		}
		for _, extra := range instance.ExtraTypeNames {
			if strings.EqualFold(stripModulePrefix(extra), stripped) {
				vm.push(runtime.Bool{Value: true})
				return nil
			}
		}
		vm.push(runtime.Bool{Value: false})
		return nil
	}
	if errValue, ok := value.(runtime.Error); ok {
		vm.push(runtime.Bool{Value: vm.errorMatches(errValue, target)})
		return nil
	}
	if handle, ok := value.(runtime.NativeObject); ok && !strings.ContainsAny(target, "<|&") {
		vm.push(runtime.Bool{Value: runtime.TypeNamesMatch(handle.Kind, stripModulePrefix(target))})
		return nil
	}
	if ref := vm.nominalCollectionTarget(target); ref != nil {
		vm.push(runtime.Bool{Value: runtime.CollectionInstanceof(value, ref, vm.signatureFits)})
		return nil
	}
	// `instanceof list<int>` and friends: split off the generic args
	// and dispatch element-aware matching. Tagged collections compare
	// the recorded element types; untagged collections walk elements.
	if base, args, ok := vmSplitGenericTypeName(target); ok {
		if slices.ContainsFunc(args, vm.nominalElementArg) {
			matched, err := vm.collectionElementsAreInstances(instruction, value, base, args)
			if err != nil {
				return err
			}
			vm.push(runtime.Bool{Value: matched})
			return nil
		}
		vm.push(runtime.Bool{Value: vmCollectionMatchesGeneric(value, base, args)})
		return nil
	}
	vm.push(runtime.Bool{Value: value.TypeName() == target})
	return nil
}

// instanceofArm pins a union or intersection member naming a class to its module, as a plain target is.
func (vm *VM) instanceofArm(arm string) string {
	if vm.canonicalNames {
		return arm
	}
	name, nullable := strings.TrimSpace(arm), ""
	if strings.HasPrefix(name, "?") {
		name, nullable = name[1:], "?"
	}
	if module, bare, ok := vm.nominalIdentity(name); ok {
		return nullable + encodeExactInstanceofTarget(module, bare)
	}
	if module, bare, ok := splitQualifiedClassName(vm.expandTypeAliases(name)); ok && native.IsNativeType(module, bare) {
		return nullable + encodeExactInstanceofTarget(module, bare)
	}
	return arm
}

// nominalCollectionTarget parses a collection target naming a class element, each name pinned to its module identity; nil when none or one does not resolve.
func (vm *VM) nominalCollectionTarget(target string) *ast.TypeRef {
	if !strings.Contains(target, "<") {
		return nil
	}
	key := typeAliasKey{mod: vm.curMod, name: target}
	if vm.canonicalNames {
		key.mod = canonicalScopeKey
	}
	if ref, ok := vm.instanceofTargets[key]; ok {
		return ref
	}
	var out *ast.TypeRef
	if ref, err := parser.ParseTypeRef(target); err == nil && runtime.NominalCollectionTarget(ref) {
		if vm.canonicalNames {
			out = runtime.CanonicalBindingRef(ref)
		} else if pinned, ok := runtime.PinNominalLeaves(ref, func(name string) (string, bool) {
			module, bare, ok := vm.nominalIdentity(name)
			return runtime.QualifiedTypeName(module, bare), ok
		}); ok {
			out = pinned
		}
	}
	if vm.instanceofTargets == nil {
		vm.instanceofTargets = map[typeAliasKey]*ast.TypeRef{}
	}
	vm.instanceofTargets[key] = out
	return out
}

// nominalElementArg reports an element type that name comparison cannot decide: a module-qualified or parameterized name, or any class name read canonically.
func (vm *VM) nominalElementArg(arg string) bool {
	if strings.ContainsAny(arg, ".<") {
		return true
	}
	arg = strings.TrimPrefix(strings.TrimSpace(arg), "?")
	return vm.canonicalNames && arg != "" && !runtime.IsBuiltinTypeName(arg) && !strings.ContainsAny(arg, "|&[")
}

// instanceOfCanonical decides instanceof against a target spelled with bound type arguments, reading every name module-canonically.
func (vm *VM) instanceOfCanonical(instruction Instruction, value runtime.Value, target string) error {
	var err error
	vm.matchCanonical(func() bool {
		vm.push(value)
		vm.push(runtime.String{Value: target})
		err = vm.instanceOf(Instruction{Op: OpInstanceOf, Line: instruction.Line, Column: instruction.Column})
		return true
	})
	return err
}

// nominalTagSatisfies compares a declared element tag ignoring module qualifiers, as the evaluator does.
func nominalTagSatisfies(tag, want string) bool {
	if elementTagSatisfies(tag, want) {
		return true
	}
	if strings.HasPrefix(tag, "?") && !elementArgAllowsNull(want) {
		return false
	}
	have := runtime.ElementTagDisplay(strings.TrimPrefix(tag, "?"))
	arms, ok := vmSplitTopLevelUnion(want)
	if !ok {
		arms = []string{want}
	}
	for _, arm := range arms {
		arm = strings.TrimPrefix(strings.TrimSpace(arm), "?")
		if typeArgNamesEqual(have, arm) || nativeQualifiedTypesEqual(have, arm) {
			return true
		}
	}
	return false
}

// nativeQualifiedTypesEqual matches two qualified spellings of one native type, whose qualifiers may be aliases from different modules.
func nativeQualifiedTypesEqual(have, want string) bool {
	if !strings.Contains(have, ".") || !strings.Contains(want, ".") {
		return false
	}
	bare := stripModulePrefix(have)
	if !strings.EqualFold(bare, stripModulePrefix(want)) {
		return false
	}
	if _, ok := native.HandleKindNamed(bare); ok {
		return true
	}
	for module := range native.NativeModuleNames {
		if native.IsKnownBuiltinMember(module, bare) {
			return true
		}
	}
	return false
}

func (vm *VM) collectionElementsAreInstances(instruction Instruction, value runtime.Value, base string, args []string) (bool, error) {
	check := func(element runtime.Value, want string) (bool, error) {
		want = vm.resolveModuleAliasQualifier(want)
		if !vm.nominalElementArg(want) {
			return elementValueMatches(element, want), nil
		}
		vm.push(element)
		vm.push(runtime.String{Value: want})
		if err := vm.instanceOf(instruction); err != nil {
			return false, err
		}
		result, err := vm.pop()
		if err != nil {
			return false, err
		}
		b, ok := result.(runtime.Bool)
		return ok && b.Value, nil
	}
	if tags := runtime.CollectionElementTypes(value); len(tags) >= len(args) && len(args) > 0 {
		if !strings.EqualFold(value.TypeName(), base) {
			return false, nil
		}
		for i, arg := range args {
			if !nominalTagSatisfies(tags[i], vm.canonicalTypeName(vm.resolveModuleAliasQualifier(arg))) {
				return false, nil
			}
		}
		return true, nil
	}
	switch v := value.(type) {
	case *runtime.List:
		if base != "list" || len(args) != 1 {
			return false, nil
		}
		for _, element := range v.Items() {
			if ok, err := check(element, args[0]); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	case runtime.Set:
		if base != "set" || len(args) != 1 {
			return false, nil
		}
		for _, entry := range v.All() {
			if ok, err := check(entry.Value, args[0]); err != nil || !ok {
				return false, err
			}
		}
		return true, nil
	case runtime.Dict:
		if base != "dict" || len(args) != 2 {
			return false, nil
		}
		matched := true
		var failure error
		v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			keyOK, err := check(entry.Key, args[0])
			if err != nil || !keyOK {
				matched, failure = false, err
				return false
			}
			valueOK, err := check(entry.Value, args[1])
			matched, failure = valueOK, err
			return err == nil && valueOK
		})
		return matched, failure
	}
	return vmCollectionMatchesGeneric(value, base, args), nil
}

// genericBaseIdentity is the identity of a generic target's base; one that resolves to nothing is matched by name.
func (vm *VM) genericBaseIdentity(base string) (module, name string) {
	if module, name, ok := vm.nominalIdentity(base); ok {
		return module, name
	}
	return runtime.AnyModule, stripModulePrefix(base)
}

// canonicalGenericBase resolves a from-import alias naming a generic target's base, keeping its arguments as written.
func (vm *VM) canonicalGenericBase(target string) string {
	base, args, isGeneric := vmSplitGenericTypeName(target)
	if !isGeneric {
		return target
	}
	canonical := vm.canonicalNominalName(base)
	if canonical == base {
		return target
	}
	return canonical + "<" + strings.Join(args, ", ") + ">"
}

// interfaceTypeArgsMatch checks spec's arguments against those the instance's or enum's implements clauses bind; an unbound one accepts anything.
func (vm *VM) interfaceTypeArgsMatch(typeParams map[string]bool, instance runtime.Value, spec vmTypeSpec) bool {
	module, name := vm.genericBaseIdentity(spec.base)
	bound, ok := runtime.InterfaceTypeArguments(instance, module, name)
	if !ok {
		return true
	}
	args := make([]string, len(spec.args))
	for i, argSpec := range spec.args {
		args[i] = argSpec.raw
		if typeParams[argSpec.baseLower] || argSpec.raw == "" || argSpec.kind == vmTypeAny {
			args[i] = "any"
		} else if specMentionsTypeParam(argSpec, typeParams) {
			if i < len(bound) && bound[i] != "" && !runtime.BindingMatchesTypeArgPattern(bound[i], vm.castTypeRef(argSpec.raw), typeParams, vm.typeArgLeafEqual) {
				return false
			}
			args[i] = "any"
		}
	}
	return runtime.InstanceMatchesParameterizedInterface(instance, module, name, args, vm.canonicalTypeName)
}

func (vm *VM) typeArgLeafEqual(bound, written string) bool {
	return typeArgNamesEqual(bound, vm.canonicalTypeName(written))
}

// typeArgNamesEqual compares two type-argument names, ignoring the module qualifier one side may carry (an alias in one module, a canonical name in another).
func typeArgNamesEqual(a, b string) bool {
	return typealias.EquivalentNames(a, b)
}

func vmSplitGenericTypeName(typeName string) (string, []string, bool) {
	if strings.HasPrefix(typeName, "?") {
		typeName = typeName[1:]
	}
	lt := strings.IndexByte(typeName, '<')
	if lt < 0 || !strings.HasSuffix(typeName, ">") || runtime.IsSignatureTypeString(typeName) {
		return "", nil, false
	}
	return typeName[:lt], runtime.SplitTypeString(typeName[lt+1:len(typeName)-1], ','), true
}

func vmCollectionMatchesGeneric(value runtime.Value, base string, args []string) bool {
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

func vmValueMatchesSimpleType(value runtime.Value, target string) bool {
	if target == "any" || target == "?any" {
		return true
	}
	if arms, ok := vmSplitTopLevelUnion(target); ok {
		for _, arm := range arms {
			if vmValueMatchesSimpleType(value, arm) {
				return true
			}
		}
		return false
	}
	if base, args, ok := vmSplitGenericTypeName(target); ok {
		return vmCollectionMatchesGeneric(value, base, args)
	}
	switch value.(type) {
	case runtime.SmallInt, runtime.Int:
		return target == "int"
	case runtime.Float:
		return target == "float"
	case runtime.Decimal:
		return target == "decimal"
	case runtime.String:
		return target == "string"
	case runtime.Bool:
		return target == "bool"
	case runtime.Bytes:
		return target == "bytes"
	}
	return strings.EqualFold(value.TypeName(), target)
}

// vmSplitTopLevelUnion splits a union on depth-0 `|`, preserving `|`
// inside nested generic angle brackets.
func vmSplitTopLevelUnion(typeName string) ([]string, bool) {
	if strings.IndexByte(typeName, '|') < 0 {
		return nil, false
	}
	arms := runtime.SplitTypeString(typeName, '|')
	if len(arms) < 2 {
		return nil, false
	}
	return arms, true
}

// vmTypeNameSatisfies handles `any` and union arms over the existing
// case-insensitive invariance rule for tagged collections.
// vmValueSatisfiesElementTag is the element-tag write barrier:
// name-level match first, then the value's class hierarchy (subclass
// and implementer writes into honestly-tagged collections are legal).
// elementSpecTag renders a generic-arg spec as a stored element tag,
// preserving a leading ? so the write barrier can accept null.
func elementSpecTag(a vmTypeSpec) string {
	if a.nullable {
		return "?" + a.base
	}
	return a.base
}

// elementTagSatisfies reports whether a stored element tag meets an instanceof argument; a nullable tag needs a nullable argument.
func elementTagSatisfies(tag, want string) bool {
	if want == "any" || want == "?any" {
		return true
	}
	if strings.HasPrefix(tag, "?") && !elementArgAllowsNull(want) {
		return false
	}
	return vmTypeNameSatisfies(runtime.ElementTagDisplay(strings.TrimPrefix(tag, "?")), strings.TrimPrefix(want, "?"))
}

// elementValueMatches checks one element of an untagged collection; null meets a nullable argument.
func elementValueMatches(value runtime.Value, want string) bool {
	if _, isNull := value.(runtime.Null); isNull {
		return want == "any" || elementArgAllowsNull(want)
	}
	return vmValueMatchesSimpleType(value, strings.TrimPrefix(want, "?"))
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

// elementTagBase drops a stored tag's nullable marker; instanceof and
// reflect read the base type, leaving nullability to the write barrier.
func elementTagBase(s string) string {
	return runtime.ElementTagDisplay(strings.TrimPrefix(s, "?"))
}

func vmValueSatisfiesElementTag(value runtime.Value, tag string) bool {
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
	if vmTypeNameSatisfies(value.TypeName(), tag) {
		return true
	}
	if arms, ok := vmSplitTopLevelUnion(tag); ok {
		for _, arm := range arms {
			if vmValueSatisfiesElementTag(value, arm) {
				return true
			}
		}
		return false
	}
	return runtime.ValueSatisfiesHierarchyLeaf(value, stripModulePrefix(strings.TrimSpace(strings.TrimPrefix(tag, "?"))))
}

// vmCheckDictWriteTags enforces a tagged dict's key and value types on
// any write path.
func (vm *VM) vmCheckDictWriteTags(dict runtime.Dict, key, value runtime.Value) error {
	if len(runtime.CollectionElementTypes(dict)) < 2 {
		return nil
	}
	if runtime.HasCollectionType(dict) {
		if matched, index := runtime.CollectionDictWriteMatches(dict, key, value, vm.signatureFits); !matched {
			if index == 0 {
				return vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot use %s key in dict<%s, %s>", runtime.ElementValueNameWith(key, runtime.CollectionElementTypes(dict)[0], vm.callableShapes), runtime.ElementTagFor(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[1]))}
			}
			return vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot assign %s to dict<%s, %s>", runtime.ElementValueNameWith(value, runtime.CollectionElementTypes(dict)[1], vm.callableShapes), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(value, runtime.CollectionElementTypes(dict)[1]))}
		}
		return nil
	}
	if !vm.collectionWriteMatches(dict, 0, key) {
		return vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot use %s key in dict<%s, %s>", runtime.ElementValueNameWith(key, runtime.CollectionElementTypes(dict)[0], vm.callableShapes), runtime.ElementTagFor(key, runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[1]))}
	}
	if !vm.collectionWriteMatches(dict, 1, value) {
		return vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot assign %s to dict<%s, %s>", runtime.ElementValueNameWith(value, runtime.CollectionElementTypes(dict)[1], vm.callableShapes), runtime.ElementTagDisplay(runtime.CollectionElementTypes(dict)[0]), runtime.ElementTagFor(value, runtime.CollectionElementTypes(dict)[1]))}
	}
	return nil
}

func vmTypeNameSatisfies(have, want string) bool {
	if want == "any" || want == "?any" {
		return true
	}
	if arms, ok := vmSplitTopLevelUnion(want); ok {
		for _, arm := range arms {
			if vmTypeNameSatisfies(have, arm) {
				return true
			}
		}
		return false
	}
	if vmCallableTypeName(want) && vmCallableTypeName(have) {
		return true
	}
	return strings.EqualFold(have, want)
}

func vmCallableTypeName(name string) bool {
	return name == "func" || name == "callable" || name == "function"
}

func (vm *VM) cast(instruction Instruction, ip int) (int, error) {
	if instruction.Operands[1] == castCodeString {
		if n := len(vm.stack); n > 0 && vm.stack[n-1].Kind == runtime.VMKindSmallInt && (len(vm.frames) == 0 || len(vm.frames[len(vm.frames)-1].typeBindings) == 0) {
			vm.stack[n-1] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: strconv.FormatInt(vm.stack[n-1].I64, 10)}}
			return ip, nil
		}
	}
	target, err := vm.constantString(instruction, "cast target must be string")
	if err != nil {
		return 0, err
	}
	if n := len(vm.stack); n > 0 && instruction.Operands[1] != 0 && vmValueHasPrimitiveType(vm.stack[n-1], target) {
		if len(vm.frames) == 0 || vm.frames[len(vm.frames)-1].typeBindings[target] == "" {
			return ip, nil
		}
	}
	var resolvedLocal castTarget
	resolved := vm.resolveCastTarget(instruction, ip, target, &resolvedLocal)
	if resolved.primitive {
		if n := len(vm.stack); n > 0 && !castMayDispatch(vm.stack[n-1]) {
			value, _ := vm.pop()
			converted, err := castValue(value, resolved.expanded)
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			}
			vm.push(converted)
			return ip, nil
		}
	}
	target = resolved.target
	declared := resolved.declared
	spec := resolved.spec
	castRef := resolved.castRef
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if resolved.matched != nil && resolved.acceptsSameClass(value) || resolved.bindFirst && vm.castCollectionBound(value, resolved) {
		vm.push(value)
		return ip, nil
	}
	finish := func(converted runtime.Value) (int, error) {
		if resolved.canonical {
			if message := vm.canonicalCastFailure(converted, declared, spec, castRef); message != "" {
				return vm.throwTyped(instruction, ip, "TypeError", message)
			}
			vm.push(converted)
			return ip, nil
		}
		matches := func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(typ))
		}
		matched := false
		if vm.castUnqualified[castRef] {
			matched = matches(converted, castRef)
		} else {
			matched = runtime.MatchesCheckedCast(converted, castRef, matches)
		}
		if !matched {
			return vm.throwTyped(instruction, ip, "TypeError", runtime.CastFailureMessage(converted, declared, castRef, matches, func(text string, value runtime.Value, got ...string) (string, []string) {
				return vm.qualifyMismatch(text, vm.moduleName, value, got...)
			}, vm.callableShapes))
		}
		if !vm.bindCollection(converted, spec, nil, nil) {
			return vm.throwTyped(instruction, ip, "TypeError", "cannot bind collection cast")
		}
		resolved.noteAccepted(value, converted)
		vm.push(converted)
		return ip, nil
	}
	if spec.kind == vmTypeUnion || spec.kind == vmTypeIntersection {
		return finish(value)
	}
	// Class / interface / parent-chain widening cast: an Error or
	// Instance is assignable to any ancestor in its chain, with the
	// module prefix on the target name stripped (so `e as errors.X`
	// matches `e` whose class extends X declared in any module).
	if _, null := value.(runtime.Null); null && spec.nullable {
		return finish(value)
	}
	stripped := resolved.stripped
	if errValue, ok := runtime.AsError(value); ok {
		if vm.errorMatches(errValue, spec.base) {
			return finish(value)
		}
	}
	if variant, ok := value.(runtime.EnumVariant); ok {
		if strings.EqualFold(variant.Enum.Name, stripped) || runtime.EnumImplements(variant.Enum, stripped) {
			return finish(value)
		}
		if dunder := castDunderName(target); dunder != "" {
			saved := vm.atImplicitCall(instruction.Line)
			result, handled, err := vm.enumDunder(variant, dunder)
			vm.callSiteLine = saved
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			} else if handled {
				if err := checkCastDunderReturn(target, result); err != nil {
					return vm.throwTyped(instruction, ip, "TypeError", err.Error())
				}
				return finish(result)
			}
		}
	}
	if instance, ok := value.(*runtime.Instance); ok {
		if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
			if vm.classMatches(classInfo, stripped) || vm.classImplements(classInfo, stripped) {
				return finish(value)
			}
		}
		if runtimeClassMatches(instance.Class, stripped) {
			return finish(value)
		}
		if dunder := castDunderName(target); dunder != "" {
			saved := vm.atImplicitCall(instruction.Line)
			result, handled, err := vm.invokeInstanceMethod(instance, dunder, nil)
			vm.callSiteLine = saved
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			} else if handled {
				if err := checkCastDunderReturn(target, result); err != nil {
					return vm.throwTyped(instruction, ip, "TypeError", err.Error())
				}
				return finish(result)
			}
		}
	}
	// A callable-typed cast accepts any invocable value as-is (mirrors the evaluator); reflect targets carry their bound callable here.
	if vmCallableTypeName(stripped) && vm.isCallableValue(value) {
		return finish(value)
	}
	if sig := runtime.ParseSignatureTypeString(stripped); sig != nil {
		return finish(value)
	}
	if stripped == "iterable" && vm.forInAccepts(value) {
		return finish(value)
	}
	cast, err := castValue(value, target)
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	return finish(cast)
}

// canonicalCastFailure checks a cast whose target is read by full name, and describes a failure.
func (vm *VM) canonicalCastFailure(value runtime.Value, declared string, spec vmTypeSpec, castRef *ast.TypeRef) string {
	message := ""
	vm.matchCanonical(func() bool {
		matches := func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(typ))
		}
		if !runtime.MatchesCheckedCast(value, castRef, matches) {
			message = runtime.CastFailureMessage(value, declared, castRef, matches, func(text string, value runtime.Value, got ...string) (string, []string) {
				return vm.qualifyMismatch(text, vm.moduleName, value, got...)
			}, vm.callableShapes)
		} else if !vm.bindCollection(value, spec, nil, nil) {
			message = "cannot bind collection cast"
		}
		return message == ""
	})
	return message
}

const castSiteCacheSize = 64

// castTarget is a cast instruction's target resolved independently of the value.
type castTarget struct {
	expanded  string
	primitive bool
	declared  string
	target    string
	stripped  string
	spec      vmTypeSpec
	castRef   *ast.TypeRef
	// bindFirst marks a collection cast whose checked match and binding walk the same type, so one walk does both.
	bindFirst bool
	// canonical marks a target holding a type argument, whose names belong to the caller's file and are only matched in full.
	canonical bool
	// matched is the class of the last object accepted as it is, which decides the cast for its other instances.
	matched *runtime.Class
}

// acceptsSameClass reports an object whose class alone has already settled this cast.
func (t *castTarget) acceptsSameClass(value runtime.Value) bool {
	instance, ok := value.(*runtime.Instance)
	return ok && t.matched != nil && instance.Class == t.matched && len(instance.ExtraTypeNames) == 0
}

// noteAccepted records the class of an object the cast returned unchanged, when no type argument took part.
func (t *castTarget) noteAccepted(value, converted runtime.Value) {
	instance, ok := value.(*runtime.Instance)
	if !ok || len(t.spec.args) > 0 || t.castRef == nil || t.castRef.Operator != "" || t.castRef.ListAlias || len(t.castRef.Arguments) > 0 || len(instance.ExtraTypeNames) > 0 {
		return
	}
	if same, ok := converted.(*runtime.Instance); ok && same == instance {
		t.matched = instance.Class
	}
}

type castSite struct {
	ip          int
	targetIndex int64
	resolved    *castTarget
}

// castSiteCache is per VM, so VMs running in parallel never share it.
type castSiteCache [castSiteCacheSize]castSite

// resolveCastTarget resolves a cast's target into out; a target not rewritten by type bindings is cached per site instead.
func (vm *VM) resolveCastTarget(instruction Instruction, ip int, target string, out *castTarget) *castTarget {
	var bindings map[string]string
	var classParams string
	if len(vm.frames) > 0 {
		bindings = vm.frames[len(vm.frames)-1].typeBindings
		if len(instruction.Operands) > 2 {
			classParams, _ = vm.constantStringAt(instruction, instruction.Operands[2], "cast type parameters must be string")
		}
	}
	var site *castSite
	if len(bindings) == 0 && classParams == "" && !vm.canonicalNames && uint64(instruction.Operands[0]) < uint64(len(vm.curMod.Chunk.Constants)) {
		if vm.castSites == nil {
			vm.castSites = new(castSiteCache)
		}
		site = &vm.castSites[ip&(castSiteCacheSize-1)]
		if site.resolved != nil && site.ip == ip && site.targetIndex == instruction.Operands[0] {
			return site.resolved
		}
	}
	target = vm.expandTypeAliases(target)
	canonical := false
	if len(bindings) > 0 || classParams != "" {
		if ref, err := parser.ParseTypeRef(target); err == nil {
			target = typealias.ExpandOnce(ref, func(name string) (string, bool) {
				if bound := bindings[name]; bound != "" && bound != name {
					canonical = canonical || !runtime.IsBuiltinTypeName(bound)
					return bound, true
				}
				if classParams != "" && slices.Contains(strings.Split(classParams, ","), name) {
					return "any", true
				}
				if vm.frameTypeParams()[strings.ToLower(name)] {
					return name, false
				}
				qualified := vm.canonicalNominalName(name)
				return qualified, qualified != name
			}).String()
		}
	}
	resolved := out
	*resolved = castTarget{expanded: target, primitive: primitiveCastTargets[target], canonical: canonical}
	if !canonical {
		target = vm.canonicalNameBeside(target, vm.frameTypeParams())
	}
	resolved.declared = target
	resolved.spec = vm.typeSpec(target)
	resolved.castRef = vm.castTypeRef(target)
	if spec := resolved.spec; len(spec.args) > 0 && spec.kind != vmTypeUnion && spec.kind != vmTypeIntersection {
		target = spec.base
		if spec.nullable {
			target = "?" + target
		}
	}
	resolved.target = target
	resolved.stripped = stripModulePrefix(strings.TrimPrefix(target, "?"))
	switch resolved.spec.kind {
	case vmTypeList, vmTypeDict, vmTypeSet:
		resolved.bindFirst = !canonical && resolved.castRef != nil && vm.castUnqualified[resolved.castRef] && vm.typeRefSpec(resolved.castRef).raw == resolved.spec.raw
	}
	if site != nil {
		cached := new(castTarget)
		*cached = *resolved
		*site = castSite{ip: ip, targetIndex: instruction.Operands[0], resolved: cached}
		return cached
	}
	return resolved
}

// castCollectionBound checks and binds an untyped collection in one walk; false leaves the value untouched for the full cast path.
func (vm *VM) castCollectionBound(value runtime.Value, resolved *castTarget) bool {
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
	default:
		return false
	}
	if runtime.CollectionDeclaredType(value) != nil {
		return value.TypeName() == resolved.spec.baseLower && runtime.DeclaredCollectionAccepted(value, vm.collectionTypeRef(resolved.spec.raw))
	}
	if value.TypeName() != resolved.spec.baseLower || !vm.runtimeValueMatchesTypeSpec(value, resolved.spec) {
		return false
	}
	matched, handled := runtime.CheckCollectionType(value, vm.collectionTypeRef(resolved.spec.raw), func(value runtime.Value, typ *ast.TypeRef) bool {
		return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(typ))
	})
	return handled && matched
}

func (vm *VM) selectRuntimeFunction(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, paramOffset int) (int64, error) {
	return vm.pickRuntimeFunction(instruction, name, indices, args, paramOffset, nil)
}

// selectRuntimeFunctionWith breaks ties with inherited bindings, then with the written type arguments, which the winner must accept.
func (vm *VM) selectRuntimeFunctionWith(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, paramOffset int, inherited map[string]string, written ...[]string) (int64, error) {
	index, err := vm.pickRuntimeFunction(instruction, name, indices, args, paramOffset, inherited, written...)
	if err != nil {
		return index, err
	}
	return index, vm.writtenTypesFault(instruction, index, args, paramOffset, written...)
}

// writtenTypesFault is the TypeError of an argument that a call's written type arguments refuse.
func (vm *VM) writtenTypesFault(instruction Instruction, index int64, args []runtime.Value, paramOffset int, written ...[]string) error {
	if len(written) == 0 || len(written[0]) == 0 {
		return nil
	}
	function := &vm.curMod.Chunk.Functions[index]
	bindings := vm.writtenBindings(function, written[0])
	if vm.runtimeArgumentsMatchWith(function, args, paramOffset, bindings) {
		return nil
	}
	if message := vm.argumentMismatchMessage(function, args, paramOffset, bindings); message != "" {
		return vm.typedFault(instruction, "TypeError", message)
	}
	return nil
}

// keepWrittenFits keeps the tied overloads that accept their arguments with the written type arguments, or all when none does.
func (vm *VM) keepWrittenFits(matches []int64, argsOf func(i int) []runtime.Value, paramOffset int, written ...[]string) []int64 {
	if len(matches) < 2 || len(written) == 0 || len(written[0]) == 0 {
		return matches
	}
	var kept []int64
	for i, index := range matches {
		function := &vm.curMod.Chunk.Functions[index]
		if vm.runtimeArgumentsFit(function, argsOf(i), paramOffset, vm.writtenBindings(function, written[0]), false) {
			kept = append(kept, index)
		}
	}
	if len(kept) == 0 {
		return matches
	}
	return kept
}

func (vm *VM) pickRuntimeFunction(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, paramOffset int, inherited map[string]string, written ...[]string) (int64, error) {
	/* Fast path: most classes declare a single overload per method.
	 * Skip the slice allocation + post-loop "ambiguous" check and
	 * just verify arity + types directly on the lone candidate. */
	if len(indices) == 1 {
		index := indices[0]
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return 0, vm.runtimeError(instruction, "method index out of range")
		}
		function := &vm.curMod.Chunk.Functions[index]
		min, max, variadic := bytecodeFunctionArityRange(function, paramOffset)
		if len(args) < min || (!variadic && len(args) > max) {
			return 0, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadLabel(name, indices))
		}
		if !vm.runtimeArgumentsMatchWith(function, args, paramOffset, nil) {
			if msg := vm.argumentMismatchMessage(function, args, paramOffset, nil); msg != "" {
				return 0, vm.typedFault(instruction, "TypeError", msg)
			}
			return 0, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadLabel(name, indices))
		}
		return index, nil
	}
	matches := []int64{}
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return 0, vm.runtimeError(instruction, "method index out of range")
		}
		function := &vm.curMod.Chunk.Functions[index]
		min, max, variadic := bytecodeFunctionArityRange(function, paramOffset)
		if len(args) < min || (!variadic && len(args) > max) {
			continue
		}
		if !vm.runtimeArgumentsFit(function, args, paramOffset, nil, false) {
			continue
		}
		matches = append(matches, index)
	}
	// An overload taking the int as-is wins; widening to decimal or float is the fallback.
	if len(matches) == 0 {
		for _, index := range indices {
			function := &vm.curMod.Chunk.Functions[index]
			min, max, variadic := bytecodeFunctionArityRange(function, paramOffset)
			if len(args) >= min && (variadic || len(args) <= max) && vm.runtimeArgumentsMatchWith(function, args, paramOffset, nil) {
				matches = append(matches, index)
			}
		}
	}
	if len(matches) > 1 && len(inherited) > 0 {
		kept := matches[:0]
		for _, index := range matches {
			if vm.runtimeArgumentsMatchWith(&vm.curMod.Chunk.Functions[index], args, paramOffset, inherited) {
				kept = append(kept, index)
			}
		}
		if len(kept) > 0 {
			matches = kept
		}
	}
	if len(matches) == 0 {
		return 0, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadLabel(name, indices))
	}
	if len(matches) > 1 && len(written) > 0 && len(written[0]) > 0 {
		matches = vm.keepWrittenFits(slices.Clone(matches), func(int) []runtime.Value { return args }, paramOffset, written...)
	}
	if len(matches) > 1 {
		matches = vm.preferredOverloads(matches, vm.returnSiteOf(instruction))
	}
	if len(matches) > 1 {
		return 0, vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadLabel(name, indices))
	}
	return matches[0], nil
}

// selectSpreadOverload picks the overload that binds after dropping the fewest undeclared dict-spread keys; a tie is ambiguous.
func (vm *VM) selectSpreadOverload(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, names []string, fromSpread []bool, paramOffset int, written ...[]string) (int64, []runtime.Value, error) {
	var matches []int64
	var ordered [][]runtime.Value
	var dropped []int
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return 0, nil, vm.runtimeError(instruction, "method index out of range")
		}
		function := &vm.curMod.Chunk.Functions[index]
		paramNames := function.ParamNames
		if paramOffset <= len(paramNames) {
			paramNames = paramNames[paramOffset:]
		}
		fa, fnames := dropUnknownSpreadNames(args, names, fromSpread, paramNames)
		bound, ok := vm.bindSpreadArguments(function, fa, fnames, paramOffset)
		if !ok {
			continue
		}
		if !vm.runtimeArgumentsMatchWith(function, bound, paramOffset, nil) {
			if len(indices) == 1 {
				if message := vm.argumentMismatchMessage(function, bound, paramOffset, nil); message != "" {
					return 0, nil, vm.typedFault(instruction, "TypeError", message)
				}
			}
			continue
		}
		matches = append(matches, index)
		ordered = append(ordered, bound)
		dropped = append(dropped, len(args)-len(fa))
	}
	if len(matches) == 0 {
		return 0, nil, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadLabel(name, indices))
	}
	matches, ordered, dropped = vm.keepExactOverloads(matches, ordered, dropped, paramOffset)
	if kept := vm.keepWrittenFits(matches, func(i int) []runtime.Value { return ordered[i] }, paramOffset, written...); len(kept) < len(matches) {
		for i := len(matches) - 1; i >= 0; i-- {
			if !slices.Contains(kept, matches[i]) {
				matches, ordered, dropped = slices.Delete(matches, i, i+1), slices.Delete(ordered, i, i+1), slices.Delete(dropped, i, i+1)
			}
		}
	}
	best := slices.Min(dropped)
	var tied []int64
	for i := range matches {
		if dropped[i] == best {
			tied = append(tied, matches[i])
		}
	}
	if tied = vm.preferredOverloads(tied, vm.returnSiteOf(instruction)); len(tied) > 1 {
		return 0, nil, vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadLabel(name, indices))
	}
	pick := slices.Index(matches, tied[0])
	return matches[pick], ordered[pick], vm.writtenTypesFault(instruction, matches[pick], ordered[pick], paramOffset, written...)
}

// bindSpreadArguments puts args in the order of function's parameters; ok is false when their names or count do not suit it.
func (vm *VM) bindSpreadArguments(function *FunctionInfo, args []runtime.Value, names []string, paramOffset int) (bound []runtime.Value, ok bool) {
	if slices.ContainsFunc(names, func(name string) bool { return name != "" }) {
		var err error
		if args, err = vm.orderRuntimeArguments(Instruction{}, function, args, names, paramOffset); err != nil {
			return nil, false
		}
	}
	least, most, variadic := bytecodeFunctionArityRange(function, paramOffset)
	return args, len(args) >= least && (variadic || len(args) <= most)
}

// CallOverloadedSpread selects among this chunk's overloads indices for a spread call and runs the winner.
func (vm *VM) CallOverloadedSpread(indices []int64, name string, args []runtime.Value, names []string, fromSpread []bool) (runtime.Value, error) {
	index, ordered, err := vm.selectSpreadOverload(Instruction{}, plainOverload(name), indices, args, names, fromSpread, 0)
	if err != nil {
		return nil, err
	}
	function := &vm.curMod.Chunk.Functions[index]
	return vm.callCallable(runtime.BytecodeFunction{Module: vm.moduleName, Index: index, Async: function.Async}, ordered)
}

// callOverloadedSpread runs a spread call on an overload set, in this chunk or the set's home module.
func (vm *VM) callOverloadedSpread(set runtime.OverloadedFunction, args []runtime.Value, names []string, fromSpread []bool) (runtime.Value, error) {
	if set.Module != vm.moduleName && vm.moduleLoader != nil {
		return vm.moduleLoader.CallModuleOverloadedSpread(set.Module, set.Indices, set.Name, args, names, fromSpread, vm)
	}
	return vm.CallOverloadedSpread(set.Indices, set.Name, args, names, fromSpread)
}

func (vm *VM) selectRuntimeNamedFunction(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, names []string, paramOffset int, written ...[]string) (int64, []runtime.Value, error) {
	var matches []int64
	var orderedMatches [][]runtime.Value
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return 0, nil, vm.runtimeError(instruction, "method index out of range")
		}
		ordered, err := vm.orderRuntimeArguments(instruction, &vm.curMod.Chunk.Functions[index], args, names, paramOffset)
		if err != nil {
			continue
		}
		function := &vm.curMod.Chunk.Functions[index]
		if !vm.runtimeArgumentsMatchWith(function, ordered, paramOffset, nil) {
			if len(indices) == 1 {
				if msg := vm.argumentMismatchMessage(function, ordered, paramOffset, nil); msg != "" {
					return 0, nil, vm.typedFault(instruction, "TypeError", msg)
				}
			}
			continue
		}
		if len(indices) == 1 {
			return index, ordered, vm.writtenTypesFault(instruction, index, ordered, paramOffset, written...)
		}
		matches = append(matches, index)
		orderedMatches = append(orderedMatches, ordered)
	}
	if len(matches) == 0 {
		return 0, nil, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadLabel(name, indices))
	}
	matches, orderedMatches, _ = vm.keepExactOverloads(matches, orderedMatches, nil, paramOffset)
	kept := vm.keepWrittenFits(matches, func(i int) []runtime.Value { return orderedMatches[i] }, paramOffset, written...)
	if kept = vm.preferredOverloads(kept, vm.returnSiteOf(instruction)); len(kept) > 1 {
		return 0, nil, vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadLabel(name, indices))
	}
	pick := slices.Index(matches, kept[0])
	return matches[pick], orderedMatches[pick], vm.writtenTypesFault(instruction, matches[pick], orderedMatches[pick], paramOffset, written...)
}

func (vm *VM) runtimeArgumentsMatch(function *FunctionInfo, args []runtime.Value, paramOffset int) bool {
	return vm.runtimeArgumentsMatchWith(function, args, paramOffset, nil)
}

func (vm *VM) runtimeArgumentsMatchWith(function *FunctionInfo, args []runtime.Value, paramOffset int, inherited map[string]string) bool {
	return vm.runtimeArgumentsFit(function, args, paramOffset, inherited, true)
}

func (vm *VM) runtimeArgumentsFit(function *FunctionInfo, args []runtime.Value, paramOffset int, inherited map[string]string, widen bool) bool {
	if len(function.ParamTypes) == 0 {
		return true
	}
	typeParams := function.matchTypeParams
	var spec *vmTypeSpec
	for i, arg := range args {
		if isPendingDefault(arg) {
			continue
		}
		paramIndex := i + paramOffset
		if paramIndex >= len(function.ParamTypes) {
			if !function.Variadic || len(function.ParamTypes) == 0 {
				return false
			}
			// Extra variadic args match the variadic param's element type.
			paramIndex = len(function.ParamTypes) - 1
		}
		if paramIndex < len(function.paramTypeSpecs) && function.paramTypeSpecs[paramIndex].raw != "" {
			spec = &function.paramTypeSpecs[paramIndex]
		} else {
			parsed := vm.typeSpec(function.ParamTypes[paramIndex])
			spec = &parsed
		}
		if len(inherited) == 0 {
			if spec.kind == vmTypeAny {
				continue
			}
			if _, isInt := arg.(runtime.SmallInt); isInt && spec.kind == vmTypeInt {
				continue
			}
		}
		if !vm.matchValueToTypeSpecWith(typeParams, inherited, arg, *spec) && !(widen && intArgWidens(function, paramIndex, arg)) {
			return false
		}
	}
	return true
}

// descriptiveRuntimeTypeName returns a type name that includes element type info where detectable,
// e.g. "list<string>" instead of "list". For reified user-defined generic
// class instances it also unspools the recorded TypeBindings -
// "Container<Sub>" rather than the bare "Container" - so error messages
// about invariant-parameter mismatches surface the caller's actual
// binding rather than just the class name.
func (vm *VM) descriptiveRuntimeTypeName(value runtime.Value) string {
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
	return runtime.CallableTypeName(value, vm.callableShapes)
}

// parseTypeStr splits a generic type string like "list<dict<string,int>>" into
// base="list" and inner="dict<string,int>". Returns (s, "", false) for non-generic types.
func parseTypeStr(s string) (base, inner string, hasInner bool) {
	lt := strings.IndexByte(s, '<')
	if lt < 0 || runtime.IsSignatureTypeString(s) {
		return s, "", false
	}
	depth := 0
	for i := lt; i < len(s); i++ {
		switch s[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				return s[:lt], s[lt+1 : i], true
			}
		}
	}
	return s, "", false
}

// splitTopLevelTypeOp scans for the supplied operator byte ('|' or
// '&') at depth zero in a type-string and splits on every
// occurrence. Returns ok=true and the trimmed branch list when the
// operator was found at the top level; ok=false leaves the input
// untouched. Generic argument lists (`<...>`) are skipped so that
// `dict<int, string>` doesn't tokenise its inner comma or any
// nested generic operators.
func splitTopLevelTypeOp(s string, op byte) ([]string, bool) {
	parts := runtime.SplitTypeString(s, op)
	if len(parts) < 2 {
		return nil, false
	}
	return parts, true
}

// splitTypeArgs splits a comma-separated type argument list respecting nested angle brackets.
// e.g. "string,dict<string,int>" -> ["string", "dict<string,int>"]
func splitTypeArgs(s string) []string {
	return runtime.SplitTypeString(s, ',')
}

// matchValueToTypeStrWith reports whether value fits typ; inherited binds type parameters of the caller's generic frame, and both maps may be nil.
func (vm *VM) matchValueToTypeStrWith(typeParams map[string]bool, inherited map[string]string, value runtime.Value, typ string) bool {
	spec := vm.typeSpec(typ)
	return vm.matchValueToTypeSpecWith(typeParams, inherited, value, spec)
}

func (vm *VM) matchValueToTypeSpecWith(typeParams map[string]bool, inherited map[string]string, value runtime.Value, spec vmTypeSpec) bool {
	if _, isNull := value.(runtime.Null); isNull && spec.nullable {
		return true
	}
	// Concrete bindings win over the bare-type-param accept, matching the
	// evaluator: an explicit call-site binding (Box<string>(...)) constrains
	// the function's own T rather than leaving it inference-open.
	if len(inherited) > 0 {
		if bound, ok := inherited[spec.base]; ok && bound != "" {
			return vm.matchBoundType(typeParams, value, bound)
		}
		if bound, ok := inherited[spec.baseLower]; ok && bound != "" {
			return vm.matchBoundType(typeParams, value, bound)
		}
		if len(spec.args) > 0 {
			if matched, substituted := vm.matchNestedBindingSpec(typeParams, inherited, value, spec); substituted {
				return matched
			}
		}
	}
	if typeParams[spec.baseLower] {
		return true
	}
	return vm.matchValueToTypeSpec(typeParams, value, spec)
}

func (vm *VM) matchNestedBindingSpec(typeParams map[string]bool, inherited map[string]string, value runtime.Value, spec vmTypeSpec) (bool, bool) {
	substituted := vm.boundNestedRef(spec.raw, inherited)
	if substituted == nil {
		return false, false
	}
	return vm.matchCanonical(func() bool {
		return runtime.MatchesCheckedCast(value, substituted, func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(typeParams, value, vm.typeSpec(typ.String()))
		})
	}), true
}

type boundRefKey struct {
	typeAliasKey
	canonical bool
}

type boundRef struct {
	bindings map[string]string
	ref      *ast.TypeRef
}

// boundNestedRef is the declared type raw with the type parameters nested in it bound; nil when it has none.
func (vm *VM) boundNestedRef(raw string, bindings map[string]string) *ast.TypeRef {
	if len(bindings) == 0 {
		return nil
	}
	key := boundRefKey{typeAliasKey: typeAliasKey{mod: vm.curMod, name: raw}, canonical: vm.canonicalNames}
	if last, ok := vm.boundNestedRefs[key]; ok && maps.Equal(last.bindings, bindings) {
		return last.ref
	}
	bound := boundRef{bindings: maps.Clone(bindings)}
	if _, ok := runtime.SubstituteNestedTypeBindings(vm.signatureTypeRef(raw), bindings, vm.castTypeRef); ok {
		// Spell the declared names canonically too, so one reading covers the declared and the bound parts.
		canonical := vm.castTypeRef(vm.canonicalUnboundName(vm.expandTypeAliases(raw), bindings))
		bound.ref, _ = runtime.SubstituteNestedTypeBindings(canonical, bindings, vm.castTypeRef)
	}
	if vm.boundNestedRefs == nil {
		vm.boundNestedRefs = map[boundRefKey]boundRef{}
	}
	vm.boundNestedRefs[key] = bound
	return bound.ref
}

type signatureRefKey struct{ module, raw string }

// signatureTypeRef parses a declared type, recording each import-aliased name's canonical module for module-exact checks.
func (vm *VM) signatureTypeRef(raw string) *ast.TypeRef {
	key := signatureRefKey{module: vm.moduleName, raw: raw}
	if ref, ok := vm.signatureTypeRefs[key]; ok {
		return ref
	}
	ref := vm.castTypeRef(raw)
	if ref != nil {
		aliases := vm.importScopeFor(vm.moduleName).moduleAliases
		if canonical := canonicalizeAliasedNames(ref, aliases); canonical != nil {
			ref = canonical
		}
	}
	if vm.signatureTypeRefs == nil {
		vm.signatureTypeRefs = map[signatureRefKey]*ast.TypeRef{}
	}
	vm.signatureTypeRefs[key] = ref
	return ref
}

// canonicalizeAliasedNames returns a copy of ref with CanonicalName set on aliased names, or nil when none is aliased.
func canonicalizeAliasedNames(ref *ast.TypeRef, aliases map[string]string) *ast.TypeRef {
	if ref == nil || len(aliases) == 0 {
		return nil
	}
	changed := false
	out := *ref
	if dot := strings.LastIndexByte(ref.Name, '.'); dot > 0 && ref.CanonicalName == "" {
		if canonical, ok := aliases[ref.Name[:dot]]; ok && canonical != ref.Name[:dot] {
			out.CanonicalName = canonical + "." + ref.Name[dot+1:]
			changed = true
		}
	}
	if left := canonicalizeAliasedNames(ref.Left, aliases); left != nil {
		out.Left, changed = left, true
	}
	if right := canonicalizeAliasedNames(ref.Right, aliases); right != nil {
		out.Right, changed = right, true
	}
	argsCopied := false
	for i, arg := range ref.Arguments {
		if canonical := canonicalizeAliasedNames(arg, aliases); canonical != nil {
			if !argsCopied {
				out.Arguments = append([]*ast.TypeRef(nil), ref.Arguments...)
				argsCopied = true
			}
			out.Arguments[i] = canonical
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return &out
}

// matchBoundType checks value against a stored binding, which spells its types module-canonically.
func (vm *VM) matchBoundType(typeParams map[string]bool, value runtime.Value, bound string) bool {
	if runtime.IsBuiltinTypeName(bound) {
		return vm.matchValueToTypeSpec(typeParams, value, vm.typeSpec(bound))
	}
	return vm.matchCanonical(func() bool {
		if !strings.Contains(bound, ".") {
			return vm.matchValueToTypeSpec(typeParams, value, vm.typeSpec(bound))
		}
		ref := vm.castTypeRef(bound)
		if ref == nil {
			return vm.matchValueToTypeSpec(typeParams, value, vm.typeSpec(bound))
		}
		return runtime.MatchesCheckedCast(value, ref, func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(typeParams, value, vm.typeSpec(typ.String()))
		})
	})
}

func (vm *VM) castTypeRef(name string) *ast.TypeRef {
	if ref, ok := vm.castTypeRefs[name]; ok {
		return ref
	}
	ref, _ := parser.ParseTypeRef(name)
	if vm.castTypeRefs == nil {
		vm.castTypeRefs = map[string]*ast.TypeRef{}
		vm.castUnqualified = map[*ast.TypeRef]bool{}
	}
	vm.castTypeRefs[name] = ref
	if ref != nil && !runtime.CastHasQualifiedType(ref) {
		vm.castUnqualified[ref] = true
	}
	return ref
}

// maxTypeRefSpecs bounds the pointer-keyed cache: checked casts copy element refs, which would otherwise grow it.
const maxTypeRefSpecs = 4096

func (vm *VM) typeRefSpec(ref *ast.TypeRef) vmTypeSpec {
	if spec, ok := vm.typeRefSpecs[ref]; ok {
		return spec
	}
	spec := vm.typeSpec(ref.String())
	if vm.typeRefSpecs == nil {
		vm.typeRefSpecs = map[*ast.TypeRef]vmTypeSpec{}
	}
	if len(vm.typeRefSpecs) < maxTypeRefSpecs {
		vm.typeRefSpecs[ref] = spec
	}
	return spec
}

func (vm *VM) typeSpec(typ string) vmTypeSpec {
	typ = strings.TrimSpace(typ)
	if vm.typeSpecCache == nil {
		vm.typeSpecCache = map[string]vmTypeSpec{}
	}
	if spec, ok := vm.typeSpecCache[typ]; ok {
		return spec
	}
	spec := parseVMTypeSpec(typ)
	vm.typeSpecCache[typ] = spec
	return spec
}

func parseVMTypeSpec(typ string) vmTypeSpec {
	spec := parseVMTypeSpecShape(typ)
	if specHasCollection(spec) && collectionSpecUsesBuiltins(spec) {
		spec.ref = builtinCollectionRef(typ)
	}
	return spec
}

const maxBuiltinCollectionRefs = 4096

var (
	builtinCollectionRefs     sync.Map
	builtinCollectionRefCount atomic.Int64
)

// builtinCollectionRef shares one immutable ref per type across VMs and spellings, so a type published by one VM or spelling matches another's by identity.
func builtinCollectionRef(typ string) *ast.TypeRef {
	if ref, ok := builtinCollectionRefs.Load(typ); ok {
		return ref.(*ast.TypeRef)
	}
	ref, _ := parser.ParseTypeRef(typ)
	if ref == nil || builtinCollectionRefCount.Load() >= maxBuiltinCollectionRefs {
		return ref
	}
	canonical := ref.String()
	actual, loaded := builtinCollectionRefs.LoadOrStore(canonical, ref)
	if !loaded {
		builtinCollectionRefCount.Add(1)
	}
	if canonical != typ {
		if _, loaded := builtinCollectionRefs.LoadOrStore(typ, actual); !loaded {
			builtinCollectionRefCount.Add(1)
		}
	}
	return actual.(*ast.TypeRef)
}

func parseVMTypeSpecShape(typ string) vmTypeSpec {
	raw := strings.TrimSpace(typ)
	if inner, ok := runtime.TypeGroupInner(raw); ok {
		spec := parseVMTypeSpecShape(inner)
		spec.raw = raw
		return spec
	}
	if sig := runtime.ParseSignatureTypeString(raw); sig != nil {
		return vmTypeSpec{raw: raw, base: "func", baseLower: "func", nullable: sig.Nullable, kind: vmTypeCallable, ref: sig}
	}
	// Top-level `|` or `&` (outside angle brackets) builds a
	// union / intersection spec whose args are the branches.
	if branches, op := splitTopLevelTypeOp(raw, '|'); op {
		spec := vmTypeSpec{raw: raw, kind: vmTypeUnion}
		for _, b := range branches {
			spec.args = append(spec.args, parseVMTypeSpec(b))
		}
		// A union is "nullable" when any branch is the explicit
		// null type or a ?T sigil. This lets the early-return
		// for VMKindNull in matchValueToTypeSpec stay accurate.
		for _, arg := range spec.args {
			if arg.nullable || arg.base == "null" {
				spec.nullable = true
				break
			}
		}
		return spec
	}
	if branches, op := splitTopLevelTypeOp(raw, '&'); op {
		spec := vmTypeSpec{raw: raw, kind: vmTypeIntersection}
		for _, b := range branches {
			spec.args = append(spec.args, parseVMTypeSpec(b))
		}
		return spec
	}
	if elem, ok := strings.CutSuffix(raw, "[]"); ok && !strings.ContainsAny(elem, "<|&") {
		// The `?` in `?T[]` marks the list nullable, not the element.
		spec := vmTypeSpec{raw: raw, base: "list", baseLower: "list", nullable: strings.HasPrefix(elem, "?"), kind: vmTypeList}
		spec.args = []vmTypeSpec{parseVMTypeSpec(strings.TrimPrefix(elem, "?"))}
		return spec
	}
	if expanded := runtime.ExpandListAliasTypeName(raw); expanded != raw {
		spec := parseVMTypeSpecShape(expanded)
		spec.raw = raw
		return spec
	}
	baseTyp, innerTyp, hasInner := parseTypeStr(raw)
	base := strings.TrimSpace(baseTyp)
	nullable := strings.HasPrefix(base, "?")
	/* Strip the leading `?` from `base` so callers comparing it to a
	 * value's TypeName / class name don't have to handle the nullable
	 * sigil themselves. The `nullable` flag carries that bit. */
	base = strings.TrimPrefix(base, "?")
	baseLower := strings.ToLower(base)
	spec := vmTypeSpec{
		raw:       raw,
		base:      base,
		baseLower: baseLower,
		nullable:  nullable,
		kind:      vmTypeKindForBase(baseLower),
	}
	if base != baseLower && ast.IsBuiltinTypeName(base) {
		spec.kind = vmTypeOther
	}
	if hasInner {
		for _, arg := range splitTypeArgs(innerTyp) {
			if arg != "" {
				spec.args = append(spec.args, parseVMTypeSpec(arg))
			}
		}
	}
	return spec
}

func vmTypeKindForBase(baseLower string) vmTypeKind {
	switch normalizeCallableTypeName(baseLower) {
	case "", "any":
		return vmTypeAny
	case "int":
		return vmTypeInt
	case "string":
		return vmTypeString
	case "bool":
		return vmTypeBool
	case "float":
		return vmTypeFloat
	case "decimal":
		return vmTypeDecimal
	case "list":
		return vmTypeList
	case "set":
		return vmTypeSet
	case "dict":
		return vmTypeDict
	case "func":
		return vmTypeCallable
	case "generator":
		return vmTypeGenerator
	case "iterable":
		return vmTypeIterable
	default:
		return vmTypeOther
	}
}

// forInAccepts reports whether a for-in loop could iterate value, without calling any user code.
func (vm *VM) forInAccepts(value runtime.Value) bool {
	switch v := value.(type) {
	case *runtime.List, *runtime.Generator, runtime.Range, runtime.Dict, runtime.Set, runtime.String:
		return true
	case *runtime.Instance:
		if v.Class == nil {
			return false
		}
		hasIter, hasNext := vm.instanceIteratorHooks(v)
		return hasIter || hasNext
	}
	return false
}

func (vm *VM) matchValueToTypeSpec(typeParams map[string]bool, value runtime.Value, spec vmTypeSpec) bool {
	if ref := spec.collectionType(); ref != nil && len(typeParams) == 0 {
		if declared := runtime.CollectionDeclaredType(value); declared != nil && runtime.CollectionTypeAccepts(declared, ref) {
			return true
		}
	}
	if typeParams[spec.baseLower] {
		return true
	}
	// Checked here so built-in kinds skip copying the spec into the alias lookup.
	if spec.kind == vmTypeOther {
		if aliased, ok := vm.aliasedTypeSpec(spec); ok {
			spec = aliased
		}
	}
	if spec.kind == vmTypeAny {
		return true
	}
	if spec.kind == vmTypeUnion {
		if _, isNull := value.(runtime.Null); isNull && spec.nullable {
			return true
		}
		for _, branch := range spec.args {
			if vm.matchValueToTypeSpec(typeParams, value, branch) {
				return true
			}
		}
		return false
	}
	if spec.kind == vmTypeIntersection {
		for _, branch := range spec.args {
			if !vm.matchValueToTypeSpec(typeParams, value, branch) {
				return false
			}
		}
		return true
	}
	// Null is assignable to any nullable type, regardless of element
	// parameterisation. The element walk below would otherwise type-assert
	// the null as a List/Set/Dict and panic.
	if _, isNull := value.(runtime.Null); isNull {
		return spec.nullable
	}
	if sig := spec.signatureType(); sig != nil {
		return vm.valueFitsSignature(typeParams, value, sig)
	}
	if !vm.runtimeValueMatchesTypeSpec(value, spec) {
		return false
	}
	nominal := spec.base != spec.baseLower && spec.kind == vmTypeOther
	if len(spec.args) > 0 && !nominal && !specMentionsTypeParam(spec, typeParams) {
		if matched, handled := runtime.MatchCollectionType(value, vm.collectionTypeRef(spec.raw), func(value runtime.Value, ref *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(typeParams, value, vm.typeRefSpec(ref))
		}); handled {
			return matched
		}
	}
	if len(spec.args) == 0 {
		return true
	}
	elementKind := spec.baseLower
	if nominal {
		elementKind = ""
	}
	switch elementKind {
	case "iterable":
		elemSpec := spec.args[0]
		if elemSpec.kind == vmTypeAny || typeParams[elemSpec.baseLower] {
			break
		}
		for _, elem := range runtime.IterableElementsToCheck(value) {
			if !vm.matchValueToTypeSpec(typeParams, elem, elemSpec) {
				return false
			}
		}
	case "list":
		elemSpec := spec.args[0]
		if elemSpec.kind == vmTypeAny || typeParams[elemSpec.baseLower] {
			break
		}
		lst := value.(*runtime.List)
		for _, elem := range lst.Items() {
			if !vm.matchValueToTypeSpec(typeParams, elem, elemSpec) {
				return false
			}
		}
	case "set":
		elemSpec := spec.args[0]
		if elemSpec.kind == vmTypeAny || typeParams[elemSpec.baseLower] {
			break
		}
		s := value.(runtime.Set)
		for _, entry := range s.All() {
			if !vm.matchValueToTypeSpec(typeParams, entry.Value, elemSpec) {
				return false
			}
		}
	case "dict":
		if len(spec.args) == 2 {
			keySpec := spec.args[0]
			valSpec := spec.args[1]
			d := value.(runtime.Dict)
			if keySpec.kind == vmTypeString && !keySpec.nullable && valSpec.kind == vmTypeAny {
				return d.HasOnlyStringKeys()
			}
			if (keySpec.kind == vmTypeAny || typeParams[keySpec.baseLower]) && (valSpec.kind == vmTypeAny || typeParams[valSpec.baseLower]) {
				return true
			}
			ok := true
			d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
				if !typeParams[keySpec.baseLower] && !vm.matchValueToTypeSpec(typeParams, entry.Key, keySpec) {
					ok = false
					return false
				}
				if !typeParams[valSpec.baseLower] && !vm.matchValueToTypeSpec(typeParams, entry.Value, valSpec) {
					ok = false
					return false
				}
				return true
			})
			if !ok {
				return false
			}
		}
	default:
		// Reified user-defined generic class instance: enforce invariance
		// on the bound type parameters. A typed parameter declared as
		// `Box<Base>` must NOT accept a `Box<Sub>` value, because
		// mutating methods on the parameter could otherwise insert a
		// sibling `Base` subtype that violates the original container's
		// declared element type (the same unsoundness that motivates
		// invariance in Kotlin/Java).
		if variant, ok := value.(runtime.EnumVariant); ok {
			return vm.interfaceTypeArgsMatch(typeParams, variant, spec)
		}
		if instance, ok := value.(*runtime.Instance); ok && instance.Class != nil {
			module, name := vm.genericBaseIdentity(spec.base)
			declaring := runtime.DeclaringAncestor(instance.Class, module, name)
			if declaring == nil {
				return vm.interfaceTypeArgsMatch(typeParams, instance, spec)
			}
			if !instance.HasTypeBindings() {
				break
			}
			bindings := runtime.DeclaringClassBindings(instance, declaring)
			for i, argSpec := range spec.args {
				if i >= len(declaring.TypeParameters) {
					break
				}
				if typeParams[argSpec.baseLower] || argSpec.raw == "" || argSpec.kind == vmTypeAny {
					continue
				}
				paramName := declaring.TypeParameters[i]
				bound, ok := bindings[paramName]
				if !ok || bound == "" || slices.ContainsFunc(declaring.TypeParameters, func(p string) bool { return strings.EqualFold(p, bound) }) {
					continue
				}
				if specMentionsTypeParam(argSpec, typeParams) {
					if !runtime.BindingMatchesTypeArgPattern(bound, vm.castTypeRef(argSpec.raw), typeParams, vm.typeArgLeafEqual) {
						return false
					}
				} else if !typeArgNamesEqual(bound, vm.canonicalTypeName(argSpec.raw)) {
					return false
				}
			}
		}
	}
	return true
}

// collectionMismatchSuffixStr returns a detail string like " (element at index 1 is string)"
// describing the first element that violates the type constraint, or "" when there is no mismatch.
func (vm *VM) collectionMismatchSuffixStr(value runtime.Value, typ string) string {
	spec := vm.typeSpec(typ)
	if len(spec.args) == 0 || spec.kind == vmTypeUnion || spec.kind == vmTypeIntersection {
		return ""
	}
	switch v := value.(type) {
	case *runtime.List:
		elemSpec := spec.args[0]
		for i, elem := range v.Items() {
			if !vm.matchValueToTypeSpec(nil, elem, elemSpec) {
				return fmt.Sprintf(" (element at index %d is %s)", i, runtime.CallableTypeName(elem, vm.callableShapes))
			}
		}
	case runtime.Set:
		elemSpec := spec.args[0]
		for _, entry := range v.All() {
			if !vm.matchValueToTypeSpec(nil, entry.Value, elemSpec) {
				return fmt.Sprintf(" (element %s is %s)", entry.Value.Inspect(), runtime.CallableTypeName(entry.Value, vm.callableShapes))
			}
		}
	case runtime.Dict:
		if len(spec.args) == 2 {
			valSpec := spec.args[1]
			msg := ""
			v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
				if !vm.matchValueToTypeSpec(nil, entry.Value, valSpec) {
					msg = fmt.Sprintf(" (value for key %s is %s)", entry.Key.Inspect(), runtime.CallableTypeName(entry.Value, vm.callableShapes))
					return false
				}
				return true
			})
			if msg != "" {
				return msg
			}
		}
	}
	return ""
}

func (vm *VM) runtimeValueMatchesTypeSpec(value runtime.Value, spec vmTypeSpec) bool {
	if spec.kind == vmTypeAny {
		return true
	}
	if _, ok := value.(runtime.Null); ok {
		return spec.nullable
	}
	switch spec.kind {
	case vmTypeInt:
		switch value.(type) {
		case runtime.SmallInt, runtime.Int:
			return true
		}
		return false
	case vmTypeString:
		_, ok := value.(runtime.String)
		return ok
	case vmTypeBool:
		_, ok := value.(runtime.Bool)
		return ok
	case vmTypeFloat:
		_, ok := value.(runtime.Float)
		return ok
	case vmTypeDecimal:
		_, ok := value.(runtime.Decimal)
		return ok
	case vmTypeList:
		_, ok := value.(*runtime.List)
		return ok
	case vmTypeSet:
		_, ok := value.(runtime.Set)
		return ok
	case vmTypeDict:
		_, ok := value.(runtime.Dict)
		return ok
	case vmTypeCallable:
		if sig := spec.signatureType(); sig != nil {
			return vm.valueFitsSignature(nil, value, sig)
		}
		return vm.isCallableValue(value)
	case vmTypeGenerator:
		_, ok := value.(*runtime.Generator)
		return ok
	case vmTypeIterable:
		return vm.forInAccepts(value)
	}
	switch value.(type) {
	case *runtime.Instance, runtime.EnumVariant, runtime.Error:
		if module, name, ok := vm.nominalIdentity(spec.base); ok {
			return runtime.ValueIsNominalType(value, module, name)
		}
	default:
		if module, _, ok := vm.nominalIdentity(spec.base); ok && !native.IsNativeModule(module) {
			return false
		}
	}
	if value.TypeName() == spec.base || vm.qualifiedValueTypeMatches(value.TypeName(), spec.base) {
		return true
	}
	stripped := stripModulePrefix(spec.base)
	if object, ok := value.(runtime.NativeObject); ok {
		return strings.EqualFold(object.Kind, stripped)
	}
	if errValue, ok := value.(runtime.Error); ok {
		return runtime.ErrorIsNamed(errValue, stripped)
	}
	if ev, ok := value.(runtime.EnumVariant); ok {
		if strings.EqualFold(ev.Enum.Name, stripped) && vm.qualifierNamesModule(spec.base, ev.Enum.Module) {
			return true
		}
		return runtime.EnumImplements(ev.Enum, stripped)
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return false
	}
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
		if vm.classMatches(classInfo, stripped) || vm.classImplements(classInfo, stripped) {
			return true
		}
	}
	// Fall back to the cross-chunk runtime.Class chain (set up at
	// instance construction) so parameters typed with an imported
	// class still match.
	return runtimeClassMatches(instance.Class, stripped)
}

// resolveModuleAliasQualifier respells an import-aliased qualifier of a simple type name with the module it imports.
func (vm *VM) resolveModuleAliasQualifier(name string) string {
	bare := strings.TrimPrefix(strings.TrimSpace(name), "?")
	dot := strings.LastIndexByte(bare, '.')
	if dot <= 0 || strings.ContainsAny(bare, "<>|&[ ") {
		return name
	}
	canonical, ok := vm.importScopeFor(vm.moduleName).moduleAliases[bare[:dot]]
	if !ok || canonical == bare[:dot] {
		return name
	}
	return strings.TrimSuffix(name, bare) + canonical + bare[dot:]
}

// qualifiedValueTypeMatches matches a module-qualified built-in type name against want written with any import alias of that module.
func (vm *VM) qualifiedValueTypeMatches(have, want string) bool {
	haveDot, wantDot := strings.LastIndexByte(have, '.'), strings.LastIndexByte(want, '.')
	if haveDot <= 0 || wantDot <= 0 || !strings.EqualFold(have[haveDot+1:], want[wantDot+1:]) {
		return false
	}
	module, qualifier := have[:haveDot], want[:wantDot]
	if strings.EqualFold(module, qualifier) {
		return true
	}
	canonical, ok := vm.importScopeFor(vm.moduleName).moduleAliases[qualifier]
	return ok && strings.EqualFold(canonical, module)
}

// castDunderName returns the dunder method name a class can define
// to control its `as TARGET` conversion. Empty string means no
// dunder is recognised for that target.
func castDunderName(target string) string {
	switch strings.TrimPrefix(target, "?") {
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

// checkCastDunderReturn validates that a cast dunder produced a
// value compatible with the target type.
func checkCastDunderReturn(target string, value runtime.Value) error {
	want := strings.TrimPrefix(target, "?")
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

// Primitive conversions need no checked-cast post-pass: castValue yields exactly the target type.
var primitiveCastTargets = map[string]bool{"string": true, "int": true, "decimal": true, "float": true, "bool": true}

// castMayDispatch reports values whose cast can run user code (cast dunders) or match by class.
func castMayDispatch(slot runtime.VMValue) bool {
	if slot.Kind != runtime.VMKindBoxed {
		return false
	}
	switch slot.Boxed.(type) {
	case *runtime.Instance, runtime.Error, runtime.EnumVariant:
		return true
	}
	return false
}

// OpCast's second operand: zero means a general cast, otherwise the plain primitive target.
const (
	castCodeInt int64 = iota + 1
	castCodeBool
	castCodeFloat
	castCodeString
)

// castCodeKinds maps a cast code to the unboxed kind that already has that type; strings are boxed and take the general path.
var castCodeKinds = [...]runtime.VMKind{0xff, runtime.VMKindSmallInt, runtime.VMKindBool, runtime.VMKindFloat}

func vmValueHasPrimitiveType(v runtime.VMValue, target string) bool {
	switch target {
	case "int":
		return v.Kind == runtime.VMKindSmallInt
	case "bool":
		return v.Kind == runtime.VMKindBool
	case "float":
		return v.Kind == runtime.VMKindFloat
	case "string":
		if v.Kind == runtime.VMKindBoxed {
			_, ok := v.Boxed.(runtime.String)
			return ok
		}
	}
	return false
}

func castValue(value runtime.Value, target string) (runtime.Value, error) {
	// A native value's TypeName is unqualified, so a module-qualified target (streams.IOStream) matches on its stripped name, mirroring the evaluator.
	if value.TypeName() == target || value.TypeName() == stripModulePrefix(target) {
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
	case "any":
		// Widening to the top type is a no-op; the value keeps its dynamic
		// type. The evaluator's valueMatchesType allows this at the top of cast.
		return value, nil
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
		case runtime.SmallInt:
			return v, nil
		case runtime.Int:
			return v, nil
		case runtime.String:
			value, err := runtime.ParseIntText(v.Value)
			if err != nil {
				return nil, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
			}
			if value.Value.IsInt64() {
				return runtime.SmallInt{Value: value.Value.Int64()}, nil
			}
			return value, nil
		case runtime.Decimal:
			/* Truncate toward zero: big.Int.Quo handles arbitrary
			 * precision correctly. */
			num := new(big.Int).Set(v.Value.Num())
			den := v.Value.Denom()
			q := new(big.Int).Quo(num, den)
			if q.IsInt64() {
				return runtime.SmallInt{Value: q.Int64()}, nil
			}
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
			return native.IntToDecimal(v), nil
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
		 * (`bytes as string`) is handled in the "string" case above. */
		if v, ok := value.(runtime.String); ok {
			b := make([]byte, len(v.Value))
			copy(b, v.Value)
			return runtime.Bytes{Value: b}, nil
		}
	case "list":
		/* `set as list` materializes; the underlying map's range order
		 * means the resulting list ordering is unspecified (sets are
		 * unordered by design). */
		if v, ok := value.(runtime.Set); ok {
			out := make([]runtime.Value, 0, v.Len())
			for _, entry := range v.All() {
				out = append(out, entry.Value)
			}
			return &runtime.List{Elements: out}, nil
		}
	case "set":
		/* `list as set` de-duplicates. First occurrence wins. */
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

// qualifierNamesModule reports whether a `mod.Name` type's qualifier (resolved through import aliases) is module.
func (vm *VM) qualifierNamesModule(qualified, module string) bool {
	dot := strings.LastIndexByte(qualified, '.')
	if dot < 0 || module == "" {
		return true
	}
	prefix := qualified[:dot]
	if canonical, ok := vm.importScopeChunk().ModuleAliases[prefix]; ok {
		prefix = canonical
	}
	return strings.EqualFold(prefix, module)
}

// selectRuntimeFunctionLiterals types int-literal args by float/decimal params of the chosen or fewest-conversion overload.
func (vm *VM) selectRuntimeFunctionLiterals(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, paramOffset int, literals []bool, types typeLookup, written ...[]string) (int64, error) {
	index, err := vm.pickRuntimeFunction(instruction, name, indices, args, paramOffset, nil, written...)
	if literals == nil {
		if err != nil {
			return index, err
		}
		return index, vm.writtenTypesFault(instruction, index, args, paramOffset, written...)
	}
	if err == nil && !tiedLiterals(literals, len(args)) {
		function := &vm.curMod.Chunk.Functions[index]
		vm.typeLiteralArgs(function, args, paramOffset, literals, vm.lookUpTypes(types, function))
		return index, vm.writtenTypesFault(instruction, index, args, paramOffset, written...)
	}
	best, bestCount, tied := int64(-1), -1, false
	var bestArgs []runtime.Value
	var tiedSet []int64
	tiedArgs := map[int64][]runtime.Value{}
	for _, candidate := range indices {
		if candidate < 0 || int(candidate) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		function := &vm.curMod.Chunk.Functions[candidate]
		min, max, variadic := bytecodeFunctionArityRange(function, paramOffset)
		if len(args) < min || (!variadic && len(args) > max) {
			continue
		}
		converted := append([]runtime.Value(nil), args...)
		count := vm.typeLiteralArgs(function, converted, paramOffset, literals, vm.lookUpTypes(types, function))
		if count == 0 || !vm.runtimeArgumentsMatchWith(function, converted, paramOffset, vm.writtenBindings(function, slices.Concat(written...))) {
			continue
		}
		switch {
		case bestCount < 0 || count < bestCount:
			best, bestCount, bestArgs, tied = candidate, count, converted, false
			tiedSet = []int64{candidate}
		case count == bestCount:
			tied = true
			tiedSet = append(tiedSet, candidate)
		}
		tiedArgs[candidate] = converted
	}
	if tied {
		if preferred := vm.preferredOverloads(tiedSet, vm.returnSiteOf(instruction)); len(preferred) == 1 {
			best, bestArgs, tied = preferred[0], tiedArgs[preferred[0]], false
		}
	}
	if best < 0 || tied {
		if err == nil {
			err = vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadLabel(name, indices))
		}
		return index, err
	}
	copy(args, bestArgs)
	return best, nil
}

// smallIntLiteralMasks interns the masks for literal positions below eight; a planted mask is never written.
var smallIntLiteralMasks = func() (masks [256][]bool) {
	for bits := range masks {
		var positions []int64
		for position := int64(0); position < 8; position++ {
			if bits&(1<<position) != 0 {
				positions = append(positions, position)
			}
		}
		mask := buildIntLiteralMask(positions)
		masks[bits] = mask[:len(mask):len(mask)]
	}
	return masks
}()

func buildIntLiteralMask(positions []int64) []bool {
	mask := []bool{}
	for _, position := range positions {
		for int64(len(mask)) <= position {
			mask = append(mask, false)
		}
		mask[position] = true
	}
	return mask
}

func intLiteralMask(positions []int64) []bool {
	bits := 0
	for _, position := range positions {
		if position < 0 || position >= 8 {
			return buildIntLiteralMask(positions)
		}
		bits |= 1 << position
	}
	return smallIntLiteralMasks[bits]
}

func (vm *VM) branchLiteralMask(operands []int64) []bool {
	count := int(operands[0])
	positions := append([]int64(nil), operands[1:1+count]...)
	for j := 1 + count; j+1 < len(operands); j += 2 {
		if mark, err := vm.getLocalVM(operands[j+1]); err == nil {
			if taken, ok := mark.AsBool(); ok && taken {
				positions = append(positions, operands[j])
			}
		}
	}
	if len(positions) == 0 {
		return nil
	}
	return intLiteralMask(positions)
}

// intLiteralNeverWidens reports an unbound plain type name other than float or decimal, which IntegerLiteralTarget never widens to.
func intLiteralNeverWidens(target string, bindings map[string]string) bool {
	for i := 0; i < len(target); i++ {
		c := target[i]
		if !(c == '_' || c == '.' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
			return false
		}
	}
	if _, bound := bindings[target]; bound {
		return false
	}
	return !strings.EqualFold(target, "float") && !strings.EqualFold(target, "decimal")
}

func (vm *VM) typeLiteralArgs(function *FunctionInfo, args []runtime.Value, paramOffset int, literals []bool, bindings map[string]string) int {
	count := 0
	for i := range args {
		position := i + paramOffset
		if i >= len(literals) || !literals[i] || position >= len(function.ParamTypes) {
			continue
		}
		target := strings.TrimPrefix(vm.expandTypeAliases(function.ParamTypes[position]), "?")
		if bound, ok := bindings[target]; ok && bound != "" && !shadowsClassTypeParameter(function.TypeParameters, target) {
			target = strings.TrimPrefix(vm.expandTypeAliases(bound), "?")
		}
		if intLiteralNeverWidens(target, bindings) {
			continue
		}
		ref, _ := runtime.SubstituteTypeBindings(parsedBindingRef(target), withoutShadowedTypeParams(bindings, function.TypeParameters), parsedBindingRef)
		target = ast.IntegerLiteralTarget(ref)
		if target != "float" && target != "decimal" {
			continue
		}
		switch args[i].(type) {
		case runtime.SmallInt, runtime.Int:
			if target == "float" && !runtime.IntFitsFloat(args[i]) {
				continue
			}
			if converted, err := castValue(args[i], target); err == nil {
				args[i] = converted
				count++
			}
		}
	}
	return count
}

// typeNamedLiteralArgs types the int literals of a call of a local function value by its float/decimal parameters.
func (vm *VM) typeNamedLiteralArgs(receiver runtime.Value, method string, args []runtime.Value, names []string, literals []bool) {
	switch r := receiver.(type) {
	case runtime.BytecodeClosure:
		if method == "__invoke" && r.Module == vm.moduleName {
			vm.typeNamedLiterals([]int64{r.FunctionIndex}, len(r.Upvalues), args, names, literals, nil)
		}
	case runtime.BytecodeFunction:
		if method == "__invoke" && r.Module == vm.moduleName {
			vm.typeValueCallLiterals(r, args, names, literals)
		}
	case runtime.Function:
		if method == "__invoke" && r.NativeTyped == nil {
			vm.typeValueCallLiterals(r, args, names, literals)
		}
	}
}

// typeNamedLiterals types int-literal args (in call-site order) whose float/decimal parameter every candidate overload agrees on.
func (vm *VM) typeNamedLiterals(indices []int64, paramOffset int, args []runtime.Value, names []string, literals []bool, types typeLookup) {
	if len(indices) == 0 {
		return
	}
	functions := make([]*FunctionInfo, len(indices))
	for i, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return
		}
		functions[i] = &vm.curMod.Chunk.Functions[index]
	}
	vm.typeNamedLiteralInfos(functions, paramOffset, args, names, literals, types)
}

func (vm *VM) typeNamedLiteralInfos(functions []*FunctionInfo, paramOffset int, args []runtime.Value, names []string, literals []bool, types typeLookup) int {
	count := 0
	for i := range args {
		if i >= len(literals) || !literals[i] || i >= len(names) {
			continue
		}
		agreed := ""
		for _, function := range functions {
			typ := namedArgParamTypeAt(*function, names, i, paramOffset)
			if typ != "" {
				ref := parsedBindingRef(vm.expandTypeAliases(typ))
				if bindings := vm.lookUpTypes(types, function); bindings != nil {
					ref, _ = runtime.SubstituteTypeBindings(ref, withoutShadowedTypeParams(bindings, function.TypeParameters), parsedBindingRef)
				}
				typ = ast.IntegerLiteralTarget(ref)
			}
			if (typ != "float" && typ != "decimal") || (agreed != "" && agreed != typ) {
				agreed = ""
				break
			}
			agreed = typ
		}
		if agreed == "" {
			continue
		}
		switch args[i].(type) {
		case runtime.SmallInt, runtime.Int:
			if agreed == "float" && !runtime.IntFitsFloat(args[i]) {
				continue
			}
			if converted, err := castValue(args[i], agreed); err == nil {
				args[i] = converted
				count++
			}
		}
	}
	return count
}

// takeNamedLiterals applies an adopted int-literal mask to a named call against this chunk's candidates.
func (vm *VM) takeNamedLiterals(indices []int64, paramOffset int, args []runtime.Value, names []string, types typeLookup) {
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if literals != nil {
		vm.typeNamedLiterals(indices, paramOffset, args, names, literals, types)
	}
}

func namedArgParamTypeAt(function FunctionInfo, names []string, argIndex int, paramOffset int) string {
	if names[argIndex] != "" {
		for p := paramOffset; p < len(function.ParamNames) && p < len(function.ParamTypes); p++ {
			if strings.EqualFold(function.ParamNames[p], names[argIndex]) {
				return function.ParamTypes[p]
			}
		}
		return ""
	}
	position := paramOffset
	for i := 0; i < argIndex; i++ {
		if names[i] == "" {
			position++
		}
	}
	if position < len(function.ParamTypes) {
		return function.ParamTypes[position]
	}
	return ""
}

// shadowsClassTypeParameter reports a method-level generic that reuses a class type parameter's name.
func shadowsClassTypeParameter(params []string, name string) bool {
	count := 0
	for _, param := range params {
		if strings.EqualFold(param, name) {
			count++
		}
	}
	return count > 1
}

// argumentMismatchMessage describes the first argument that does not fit function's declared parameter type.
func (vm *VM) argumentMismatchMessage(function *FunctionInfo, args []runtime.Value, paramOffset int, inherited map[string]string) string {
	for i, arg := range args {
		position := i + paramOffset
		if function.Variadic && len(function.ParamTypes) > 0 && position >= len(function.ParamTypes)-1 {
			position = len(function.ParamTypes) - 1
		} else if position >= len(function.ParamTypes) {
			return ""
		}
		if arg == nil || isPendingDefault(arg) || function.ParamTypes[position] == "" {
			continue
		}
		if msg, ok := vm.paramMismatchMessage(function, position, arg, function.matchTypeParams, inherited); !ok {
			return msg
		}
	}
	return ""
}

// overloadLabel names an overload set as Class.member (or Class for constructors), matching the evaluator.
func (vm *VM) overloadLabel(n overloadName, indices []int64) string {
	name := vm.overloadNameText(n, indices)
	if len(indices) == 0 || indices[0] < 0 || int(indices[0]) >= len(vm.curMod.Chunk.Functions) {
		return name
	}
	label := vm.curMod.Chunk.Functions[indices[0]].Name
	if compiledConstructorName(label) {
		return label[:strings.IndexByte(label, '.')]
	}
	if !strings.Contains(label, ".") || strings.Contains(name, ".") {
		return name
	}
	return label
}

// receiverOverloadLabel names an overload set by the class it was called on, with the method spelled as declared.
func (vm *VM) receiverOverloadLabel(className, method string, indices []int64) string {
	if len(indices) > 0 && indices[0] >= 0 && int(indices[0]) < len(vm.curMod.Chunk.Functions) {
		declared := vm.curMod.Chunk.Functions[indices[0]].Name
		if dot := strings.LastIndexByte(declared, '.'); dot >= 0 && strings.EqualFold(declared[dot+1:], method) {
			method = declared[dot+1:]
		}
	}
	return className + "." + method
}

// overloadName defers building a "Class.method" label until an error needs it.
type overloadName struct {
	class  string
	method string
	kind   uint8
}

const (
	overloadPlain uint8 = iota
	overloadReceiver
	overloadStatic
)

func plainOverload(name string) overloadName { return overloadName{method: name} }

// receiverOverload names an instance method by the receiver's class, which an inherited overload's own name does not.
func receiverOverload(instance *runtime.Instance, method string) overloadName {
	if instance == nil || instance.Class == nil {
		return overloadName{method: method}
	}
	return overloadName{class: instance.Class.Name, method: method, kind: overloadReceiver}
}

func staticOverload(className, method string) overloadName {
	return overloadName{class: className, method: method, kind: overloadStatic}
}

func (vm *VM) overloadNameText(n overloadName, indices []int64) string {
	switch n.kind {
	case overloadReceiver, overloadStatic:
		return vm.receiverOverloadLabel(n.class, n.method, indices)
	}
	return n.method
}

// paramMessageType spells a declared parameter type as written, with aliases resolved, for diagnostics.
func (vm *VM) paramMessageType(function FunctionInfo, position int, fallback string) string {
	if position < len(function.ParamDisplayTypes) && function.ParamDisplayTypes[position] != "" {
		return vm.expandTypeAliases(function.ParamDisplayTypes[position])
	}
	return fallback
}
