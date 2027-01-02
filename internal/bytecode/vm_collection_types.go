package bytecode

import (
	"fmt"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

func (vm *VM) collectionTypeRef(name string) *ast.TypeRef {
	key := typeAliasKey{mod: vm.curMod, name: name}
	if vm.canonicalNames {
		key.mod = canonicalScopeKey
	}
	if ref, ok := vm.collectionTypeRefs[key]; ok {
		return ref
	}
	var ref *ast.TypeRef
	if expanded := vm.expandTypeAliases(name); expanded == name && vm.typeSpec(name).collectionType() != nil {
		ref = vm.typeSpec(name).collectionType()
	} else {
		ref, _ = parser.ParseTypeRef(expanded)
		vm.resolveCollectionNominals(ref)
	}
	if vm.collectionTypeRefs == nil {
		vm.collectionTypeRefs = map[typeAliasKey]*ast.TypeRef{}
	}
	vm.collectionTypeRefs[key] = ref
	return ref
}

// canonicalScopeKey keys caches filled while names are read canonically.
var canonicalScopeKey = &ModuleContext{}

func (vm *VM) collectionFieldType(name string, class *runtime.Class) string {
	name = vm.canonicalTypeQualifiers(name, class.Module)
	if class.Module == vm.moduleName || vm.moduleLoader == nil {
		return name
	}
	ref, err := parser.ParseTypeRef(name)
	if err != nil {
		return name
	}
	params := classTypeParamSet(class)
	return typealias.Expand(ref, func(leaf string) (string, bool) {
		if runtime.IsBuiltinTypeName(leaf) || params[strings.ToLower(leaf)] || strings.Contains(leaf, ".") {
			return "", false
		}
		if chunk, ok := vm.moduleLoader.ModuleChunk(class.Module); ok {
			if target, imported := chunk.FromImports[leaf]; imported {
				return target, true
			}
		}
		if _, ok := vm.moduleLoader.RuntimeClassFor(class.Module, leaf); ok {
			return runtime.QualifiedTypeName(class.Module, leaf), true
		}
		if _, ok := vm.moduleLoader.LookupModuleInterface(class.Module, leaf); ok {
			return runtime.QualifiedTypeName(class.Module, leaf), true
		}
		if vm.moduleDeclaresEnum(class.Module, leaf) {
			return runtime.QualifiedTypeName(class.Module, leaf), true
		}
		return "", false
	}).String()
}

func (vm *VM) moduleDeclaresEnum(module, name string) bool {
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok {
		return false
	}
	for _, constant := range chunk.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && strings.EqualFold(enum.Name, name) && (enum.Module == "" || enum.Module == module) {
			return true
		}
	}
	return false
}

func (vm *VM) resolveCollectionNominals(ref *ast.TypeRef) {
	if ref == nil {
		return
	}
	for _, arg := range ref.Arguments {
		vm.resolveCollectionNominals(arg)
	}
	vm.resolveCollectionNominals(ref.Left)
	vm.resolveCollectionNominals(ref.Right)
	for _, param := range ref.Params {
		vm.resolveCollectionNominals(param)
	}
	vm.resolveCollectionNominals(ref.Return)
	if ref.Operator != "" || runtime.IsBuiltinTypeName(ref.Name) {
		return
	}
	name := vm.canonicalNominalName(ref.Name)
	if module, bare, ok := vm.nominalIdentity(ref.Name); ok {
		name = runtime.QualifiedTypeName(module, bare)
	}
	ref.CanonicalName = name
	if value := vm.canonicalNominalValue(name); value != nil {
		ref.Supertypes = runtime.NominalSupertypes(value, ref.Arguments)
	}
}

// canonicalNominalValue finds the class, interface or enum with a canonical name; a bare one belongs to this module, or to the entry script while canonical names are read.
func (vm *VM) canonicalNominalValue(name string) runtime.Value {
	if class, ok := runtime.BuiltinErrorClass(name); ok {
		return class
	}
	module, bare := runtime.SplitCanonicalTypeName(name)
	qualified := module != ""
	if !qualified && vm.canonicalNames && vm.moduleName != "" {
		return nil
	}
	if !qualified || module == vm.moduleName {
		if index, ok := vm.curMod.classIndex[strings.ToLower(bare)]; ok {
			return vm.RuntimeClassValue(int64(index))
		}
		if _, ok := vm.lookupInterfaceInfo(bare); ok {
			return vm.buildRuntimeInterface(bare, map[string]bool{})
		}
		for _, value := range vm.importScopeChunk().Constants {
			if enum, ok := value.(*runtime.EnumDef); ok && strings.EqualFold(enum.Name, bare) {
				return enum
			}
		}
		return nil
	}
	if vm.moduleLoader == nil {
		return nil
	}
	if class, ok := vm.moduleLoader.RuntimeClassFor(module, bare); ok {
		return class
	}
	if module, err := vm.moduleLoader.LoadModule(module, module); err == nil {
		if enum, ok := module.Exports[bare].(*runtime.EnumDef); ok {
			return enum
		}
	}
	return vm.buildRuntimeInterface(name, map[string]bool{})
}

func (vm *VM) bindCollection(value runtime.Value, spec vmTypeSpec, params map[string]bool, bindings map[string]string) bool {
	if !specHasCollection(spec) && !bindsCollection(spec, params, bindings) {
		return true
	}
	ref := vm.collectionTypeRef(spec.raw)
	if len(bindings) > 0 && runtime.TypeRefUsesTypeParameter(ref, params) {
		bound, ok := vm.boundCollectionText(spec.raw, params, bindings)
		if !ok {
			return true
		}
		return vm.matchCanonical(func() bool {
			return vm.checkCollection(value, vm.collectionTypeRef(bound), params)
		})
	}
	if runtime.TypeRefUsesTypeParameter(ref, params) {
		return true
	}
	return vm.checkCollection(value, ref, params)
}

func (vm *VM) checkCollection(value runtime.Value, ref *ast.TypeRef, params map[string]bool) bool {
	if runtime.DeclaredCollectionAccepted(value, ref) {
		return true
	}
	matched, handled := runtime.CheckCollectionType(value, ref, func(value runtime.Value, typ *ast.TypeRef) bool {
		return vm.matchValueToTypeSpec(params, value, vm.typeRefSpec(typ))
	})
	return !handled || matched
}

// boundCollectionText spells a declared collection type with its bindings substituted, every name module-canonical.
func (vm *VM) boundCollectionText(raw string, params map[string]bool, bindings map[string]string) (string, bool) {
	canonical := vm.castTypeRef(vm.canonicalUnboundName(vm.expandTypeAliases(raw), bindings))
	bound, _ := runtime.SubstituteTypeBindings(canonical, bindings, vm.castTypeRef)
	if bound == nil || runtime.TypeRefUsesTypeParameter(bound, params) {
		return "", false
	}
	return bound.String(), true
}

func (vm *VM) bindVMCollection(value runtime.VMValue, spec vmTypeSpec, params map[string]bool, bindings map[string]string) bool {
	if !specHasCollection(spec) {
		return true
	}
	boundary, canonical, ok := vm.collectionBoundary(value.ToValue(), spec, params, bindings)
	if !ok {
		return true
	}
	check := func() bool {
		matched, handled := runtime.CheckCollectionType(boundary.Value, boundary.Type, func(value runtime.Value, ref *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(ref))
		})
		return !handled || matched
	}
	if canonical {
		return vm.matchCanonical(check)
	}
	return check()
}

// bindsCollection reports a bare type parameter bound to a collection type, whose value takes the bound element types.
func bindsCollection(spec vmTypeSpec, params map[string]bool, bindings map[string]string) bool {
	if len(spec.args) > 0 || !params[spec.baseLower] {
		return false
	}
	for name, bound := range bindings {
		if strings.EqualFold(name, spec.base) {
			return strings.ContainsAny(bound, "<[")
		}
	}
	return false
}

func specHasCollection(spec vmTypeSpec) bool {
	switch spec.kind {
	case vmTypeList, vmTypeDict, vmTypeSet:
		return true
	case vmTypeUnion, vmTypeIntersection:
		for _, arg := range spec.args {
			if specHasCollection(arg) {
				return true
			}
		}
	}
	return false
}

// collectionBoundary reports canonical when the boundary's type was spelled from bindings and must be matched canonically.
func (vm *VM) collectionBoundary(value runtime.Value, spec vmTypeSpec, params map[string]bool, bindings map[string]string) (runtime.CollectionBoundary, bool, bool) {
	if !specHasCollection(spec) || runtime.HasCollectionType(value) {
		return runtime.CollectionBoundary{}, false, false
	}
	if !specMentionsTypeParam(spec, params) {
		return runtime.CollectionBoundary{Value: value, Type: vm.collectionTypeRef(spec.raw)}, false, true
	}
	bound, ok := vm.boundCollectionText(spec.raw, params, bindings)
	if !ok {
		return runtime.CollectionBoundary{}, false, false
	}
	var ref *ast.TypeRef
	matched := vm.matchCanonical(func() bool {
		ref = vm.collectionTypeRef(bound)
		matched, handled := runtime.MatchCollectionType(value, ref, func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(typ))
		})
		return !handled || matched
	})
	if !matched {
		return runtime.CollectionBoundary{}, false, false
	}
	return runtime.CollectionBoundary{Value: value, Type: ref}, true, true
}

// canonicalCollectionRef spells a declared collection type module-canonically, to share a check with bound boundaries.
func (vm *VM) canonicalCollectionRef(raw string) *ast.TypeRef {
	text := vm.canonicalTypeName(vm.expandTypeAliases(raw))
	var ref *ast.TypeRef
	vm.matchCanonical(func() bool {
		ref = vm.collectionTypeRef(text)
		return true
	})
	return ref
}

func (vm *VM) bindCollectionParameters(instruction Instruction) error {
	if len(instruction.Operands) != 1 || len(vm.frames) == 0 {
		return fmt.Errorf("invalid collection parameter binding")
	}
	index := instruction.Operands[0]
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return fmt.Errorf("collection function index out of range")
	}
	function := &vm.curMod.Chunk.Functions[index]
	return vm.bindCollections(function, vm.frames[len(vm.frames)-1].typeBindings, func(param int) (runtime.Value, error) { return vm.getLocal(function.ParamSlots[param]) })
}

func (vm *VM) bindCollections(function *FunctionInfo, bindings map[string]string, argument func(param int) (runtime.Value, error)) error {
	var boundaries []runtime.CollectionBoundary
	var raws []string
	var canonicals []bool
	anyCanonical := false
	for i, spec := range function.paramTypeSpecs {
		if function.Variadic && i == len(function.ParamSlots)-1 && spec.raw != "" {
			spec = vm.typeSpec("list<" + spec.raw + ">")
		}
		if !specHasCollection(spec) {
			continue
		}
		value, err := argument(i)
		if err != nil {
			return err
		}
		if boundary, canonical, ok := vm.collectionBoundary(value, spec, function.matchTypeParams, bindings); ok {
			boundaries = append(boundaries, boundary)
			raws = append(raws, spec.raw)
			canonicals = append(canonicals, canonical)
			anyCanonical = anyCanonical || canonical
		}
	}
	if len(boundaries) == 0 {
		return nil
	}
	if anyCanonical {
		for i := range boundaries {
			if !canonicals[i] {
				boundaries[i].Type = vm.canonicalCollectionRef(raws[i])
			}
		}
	}
	check := func() bool {
		matched, _ := runtime.CheckCollectionBoundaries(boundaries, func(value runtime.Value, typ *ast.TypeRef) bool {
			return vm.matchValueToTypeSpec(nil, value, vm.typeRefSpec(typ))
		})
		return matched
	}
	matched := false
	if anyCanonical {
		matched = vm.matchCanonical(check)
	} else {
		matched = check()
	}
	if !matched {
		return fmt.Errorf("incompatible collection arguments")
	}
	return nil
}

func (vm *VM) bindClassStaticCollections(instruction Instruction, class *ClassInfo) error {
	var names []string
	for name := range class.StaticValues {
		spec := vm.typeSpec(class.StaticTypes[name])
		if len(spec.args) == 0 || (spec.kind != vmTypeList && spec.kind != vmTypeDict && spec.kind != vmTypeSet) {
			continue
		}
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool { return class.StaticValues[names[i]] < class.StaticValues[names[j]] })
	for _, name := range names {
		index := class.StaticValues[name]
		spec := vm.typeSpec(class.StaticTypes[name])
		value := vm.staticValueAt(index)
		if runtime.IsNull(value) || runtime.HasCollectionType(value) {
			continue
		}
		value = cloneContainerDefault(value)
		var params map[string]bool
		if len(class.TypeParameters) > 0 {
			params = map[string]bool{}
			for _, param := range class.TypeParameters {
				params[strings.ToLower(param)] = true
			}
		}
		if !vm.bindCollection(value, spec, params, nil) {
			return vm.typedFault(instruction, "TypeError", vm.fieldMismatchMessage(value, spec.raw, vm.moduleName, class.Name, name))
		}
		vm.writeStaticValue(index, value)
	}
	return nil
}

func (vm *VM) collectionWriteMatches(collection runtime.Value, argument int, value runtime.Value) bool {
	if runtime.HasCollectionType(collection) {
		return runtime.CollectionWriteMatches(collection, argument, value, vm.signatureFits)
	}
	tags := runtime.CollectionElementTypes(collection)
	return argument >= len(tags) || vmValueSatisfiesElementTag(value, tags[argument])
}

func (vm *VM) collectionExtendMatches(collection runtime.Value, values []runtime.Value) (bool, int) {
	if runtime.HasCollectionType(collection) {
		return runtime.CollectionExtendMatches(collection, values, vm.signatureFits)
	}
	for i, value := range values {
		if !vm.collectionWriteMatches(collection, 0, value) {
			return false, i
		}
	}
	return true, 0
}

func functionHasCollectionParameters(function FunctionInfo) bool {
	if len(function.Decorators) > 0 {
		return true
	}
	for i, spec := range function.paramTypeSpecs {
		if specHasCollection(spec) || (function.Variadic && i == len(function.paramTypeSpecs)-1 && spec.raw != "") {
			return true
		}
	}
	return false
}

func (vm *VM) prepareDecoratedCollectionArguments(signature runtime.Value, args []runtime.Value, host *VM) ([]runtime.Value, error) {
	var function runtime.BytecodeFunction
	var prefix []runtime.Value
	switch original := signature.(type) {
	case runtime.BytecodeFunction:
		function = original
	case runtime.BytecodeClosure:
		function = runtime.BytecodeFunction{Module: original.Module, Index: original.FunctionIndex, TypeBindings: original.TypeBindings}
		prefix = append(prefix, original.Upvalues...)
	default:
		return args, nil
	}
	info, ok := vm.functionInfoIn(function.Module, function.Index)
	if !ok || !functionHasCollectionParameters(info) {
		return args, nil
	}
	offset := int(info.UpvalueCount)
	receiverCount := 0
	if len(info.ParamNames) > offset && info.ParamNames[offset] == "this" {
		receiverCount = 1
	}
	if receiverCount > 0 {
		receiver := vm.forwardedReceiver(host, function)
		if receiver == nil {
			return nil, fmt.Errorf("method receiver is not available")
		}
		prefix = append(prefix, receiver)
	}
	function.ParameterOnly, function.Async = true, false
	prepared, err := vm.callCallableModeHostedSync(function, append(prefix, args...), true, host, true, false)
	if err != nil {
		return nil, err
	}
	return prepared.(*runtime.List).Elements[offset+receiverCount:], nil
}

// PrepareCollectionParameters runs the original parameter prologue before a decorator wrapper.
func (vm *VM) PrepareCollectionParameters(function runtime.BytecodeFunction, args []runtime.Value) (runtime.Value, error) {
	defer vm.resumeExpectation(vm.holdExpectation())
	if function.Index < 0 || int(function.Index) >= len(vm.curMod.Chunk.Functions) {
		return nil, fmt.Errorf("function index out of range")
	}
	info := vm.curMod.Chunk.Functions[function.Index]
	info.Entry, info.Async, info.IsGenerator = info.ParameterEntry, false, false
	if info.frameMeta != nil {
		meta := *info.frameMeta
		meta.returnSpec, meta.yieldSpec = nil, nil
		info.frameMeta = &meta
	}
	baseline := len(vm.frames)
	saved := vm.enterDirectRun()
	defer vm.exitDirectRun(&saved)
	nextIP, err := vm.startFunctionWithBindings(Instruction{}, 0, &info, args, nil, function.TypeBindings)
	if err != nil {
		return nil, err
	}
	vm.frames[len(vm.frames)-1].parameterOnly = true
	vm.runEntryIP, vm.runInlineExitDepth, vm.runSuppressCleanup = nextIP+1, baseline, true
	if err := vm.Run(); err != nil {
		return nil, err
	}
	result, err := vm.popVM()
	if err != nil {
		return nil, err
	}
	return result.ToValue(), nil
}

func collectionSpecUsesBuiltins(spec vmTypeSpec) bool {
	if spec.kind != vmTypeUnion && spec.kind != vmTypeIntersection && !runtime.IsBuiltinTypeName(spec.base) {
		return false
	}
	if sig := spec.signatureType(); sig != nil && !typeRefUsesBuiltins(sig) {
		return false
	}
	for _, arg := range spec.args {
		if !collectionSpecUsesBuiltins(arg) {
			return false
		}
	}
	return true
}

func typeRefUsesBuiltins(ref *ast.TypeRef) bool {
	if ref == nil {
		return true
	}
	if ref.Operator == "" && !runtime.IsBuiltinTypeName(ref.Name) {
		return false
	}
	for _, part := range append(append([]*ast.TypeRef{ref.Left, ref.Right, ref.Return}, ref.Params...), ref.Arguments...) {
		if !typeRefUsesBuiltins(part) {
			return false
		}
	}
	return true
}
