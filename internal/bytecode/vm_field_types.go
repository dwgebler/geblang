package bytecode

import (
	"fmt"
	"regexp"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// setFieldIntLiteral marks an OpSetField whose value is an integer literal, typed by the target field.
const setFieldIntLiteral = 1

// setFieldProvenCodes mark an OpSetField whose value the compiler proved to be that primitive; the codes are part of the bytecode format.
var setFieldProvenCodes = map[string]int64{"int": 2, "string": 3, "bool": 4, "float": 5, "decimal": 6}

func setFieldProvenKind(code int64) (vmTypeKind, bool) {
	switch code {
	case 2:
		return vmTypeInt, true
	case 3:
		return vmTypeString, true
	case 4:
		return vmTypeBool, true
	case 5:
		return vmTypeFloat, true
	case 6:
		return vmTypeDecimal, true
	}
	return vmTypeOther, false
}

const fieldWriteSiteSize = 256

// fieldWriteSite is a same-module, decorator-free write that found its field on the class.
type fieldWriteSite struct {
	ip    int
	class *runtime.Class
	name  string
	field *fieldTypeCache
	shape *runtime.FieldShape
	slot  int
}

type fieldWriteSiteCache [fieldWriteSiteSize]fieldWriteSite

// setFieldAtSite replays a recorded write with one map store; handled is false when the full path must run.
func (vm *VM) setFieldAtSite(instruction Instruction, ip int) (next int, err error, handled bool) {
	n := len(vm.stack)
	sites := vm.fieldWriteSites
	if sites == nil || n < 2 || vm.stack[n-2].Kind != runtime.VMKindBoxed || len(instruction.Operands) == 0 {
		return 0, nil, false
	}
	site := &sites[ip&(fieldWriteSiteSize-1)]
	instance, ok := vm.stack[n-2].Boxed.(*runtime.Instance)
	if !ok || site.ip != ip || instance.Class != site.class || instance.Frozen || site.class.Module != vm.moduleName {
		return 0, nil, false
	}
	constants := vm.curMod.Chunk.Constants
	if uint64(instruction.Operands[0]) >= uint64(len(constants)) {
		return 0, nil, false
	}
	if name, ok := constants[instruction.Operands[0]].(runtime.String); !ok || name.Value != site.name || instance.LockedFields[site.name] {
		return 0, nil, false
	}
	var mode int64
	if len(instruction.Operands) > 1 {
		mode = instruction.Operands[1]
	}
	value := vm.stack[n-1].ToValue()
	result := vm.stack[n-1]
	if mode == setFieldIntLiteral {
		value = vm.literalFieldValue(instance, site.name, value)
		result = runtime.VMValueFromValue(value)
	}
	field := site.field
	if widened, ok := vm.widenFieldTo(instance, field, value); ok {
		value, result = widened, runtime.VMValueFromValue(widened)
	}
	if kind, proven := setFieldProvenKind(mode); field.declared != "" && !(proven && kind == field.spec.kind) && !primitiveFieldMatch(field.spec.kind, value) {
		if msg, ok := vm.fieldWriteMismatch(instance, site.name, value); !ok {
			vm.truncateStack(n - 2)
			next, err = vm.throwTyped(instruction, ip, "TypeError", msg)
			return next, err, true
		}
	}
	locked := vm.lockProgramWrite()
	if !instance.SetSlot(site.shape, site.slot, value) {
		instance.SetField(site.name, value)
	}
	runtime.UnlockProgramWrite(locked)
	vm.stack[n-2] = result
	vm.truncateStack(n - 1)
	return ip, nil, true
}

func (vm *VM) recordFieldWriteSite(ip int, instance *runtime.Instance, name string) {
	class := instance.Class
	if class == nil || class.Module != vm.moduleName {
		return
	}
	if free, cached := vm.fieldDecoratorFree[class.Name]; !cached || !free {
		return
	}
	if vm.fieldWriteSites == nil {
		vm.fieldWriteSites = new(fieldWriteSiteCache)
	}
	shape, slot := instance.SlotOf(name)
	vm.fieldWriteSites[ip&(fieldWriteSiteSize-1)] = fieldWriteSite{ip: ip, class: class, name: name, field: vm.resolveFieldType(class, name), shape: shape, slot: slot}
}

const fieldReadSiteSize = 256

type fieldReadSite struct {
	ip    int
	name  string
	shape *runtime.FieldShape
	slot  int
}

type fieldReadSiteCache [fieldReadSiteSize]fieldReadSite

// readFieldAtSite reads a field through the slot this site last resolved, falling back to a by-name read.
func (vm *VM) readFieldAtSite(instance *runtime.Instance, name string, ip int) (runtime.Value, bool) {
	sites := vm.fieldReadSites
	if sites != nil {
		if site := &sites[ip&(fieldReadSiteSize-1)]; site.ip == ip && site.name == name {
			if value, ok := instance.GetSlot(site.shape, site.slot); ok {
				return value, true
			}
		}
	}
	shape, slot := instance.SlotOf(name)
	if slot < 0 {
		return instance.GetField(name)
	}
	value, ok := instance.GetSlot(shape, slot)
	if !ok {
		return instance.GetField(name)
	}
	if sites == nil {
		sites = new(fieldReadSiteCache)
		vm.fieldReadSites = sites
	}
	sites[ip&(fieldReadSiteSize-1)] = fieldReadSite{ip: ip, name: name, shape: shape, slot: slot}
	return value, true
}

func (vm *VM) literalFieldValue(instance *runtime.Instance, name string, value runtime.Value) runtime.Value {
	switch value.(type) {
	case runtime.Int, runtime.SmallInt:
	default:
		return value
	}
	if _, ok := vm.fieldWriteMismatch(instance, name, value); ok {
		return value
	}
	for _, target := range []string{"float", "decimal"} {
		if converted, err := castValue(value, target); err == nil {
			if _, ok := vm.fieldWriteMismatch(instance, name, converted); ok {
				return converted
			}
		}
	}
	return value
}

// fieldTypeCache memoises the last field type resolved for a write, the common hot loop shape.
type fieldTypeKey struct {
	module string
	class  string
}

// fieldTypeList holds one class's resolved field types; classes have few fields, so a scan beats hashing.
type fieldTypeList struct {
	names   []string
	entries []*fieldTypeCache
}

// fieldTypeCache is the resolved declared type of one field; depth locates the declaring class in the instance's chain.
type fieldTypeCache struct {
	depth      int
	declared   string
	shown      string
	spec       vmTypeSpec
	typeParams map[string]bool
	tags       []string
	resolved   string
}

func (vm *VM) resolveFieldType(class *runtime.Class, name string) *fieldTypeCache {
	if vm.fieldTypesClass != class {
		classKey := fieldTypeKey{module: class.Module, class: class.Name}
		fields, ok := vm.fieldTypes[classKey]
		if !ok {
			fields = &fieldTypeList{}
			if vm.fieldTypes == nil {
				vm.fieldTypes = map[fieldTypeKey]*fieldTypeList{}
			}
			vm.fieldTypes[classKey] = fields
		}
		vm.fieldTypesClass = class
		vm.fieldTypesFields = fields
	}
	for i := range vm.fieldTypesFields.names {
		if vm.fieldTypesFields.names[i] == name {
			return vm.fieldTypesFields.entries[i]
		}
	}
	cache := &fieldTypeCache{}
	depth := 0
	for c := class; c != nil; c = c.Parent {
		if field, ok := declaredField(c, name); ok {
			declared := field.TypeName
			if declared == "" && field.Type != nil {
				declared = field.Type.String()
			}
			if declared != "" && declared != "any" {
				cache.depth = depth
				cache.declared = declared
				cache.shown = field.ShownType
				cache.resolved = vm.collectionFieldType(declared, c)
				cache.spec = vm.typeSpec(cache.resolved)
				if params := classTypeParamSet(c); typeMentionsParams(declared, params) {
					cache.typeParams = params
				}
				for _, arg := range cache.spec.args {
					cache.tags = append(cache.tags, elementSpecTag(arg))
				}
			}
			break
		}
		depth++
	}
	vm.fieldTypesFields.names = append(vm.fieldTypesFields.names, name)
	vm.fieldTypesFields.entries = append(vm.fieldTypesFields.entries, cache)
	return cache
}

func declaredField(class *runtime.Class, name string) (runtime.Field, bool) {
	for _, field := range class.Fields {
		if field.Name == name {
			return field, true
		}
	}
	return runtime.Field{}, false
}

func ancestorAt(class *runtime.Class, depth int) *runtime.Class {
	for ; depth > 0 && class != nil; depth-- {
		class = class.Parent
	}
	return class
}

// fieldWriteMismatch reports a TypeError message when value violates the field's declared type.
func (vm *VM) fieldWriteMismatch(instance *runtime.Instance, name string, value runtime.Value) (string, bool) {
	if instance == nil || instance.Class == nil {
		return "", true
	}
	return vm.fieldWriteMismatchFor(instance, vm.resolveFieldType(instance.Class, name), name, value)
}

func (vm *VM) fieldWriteMismatchFor(instance *runtime.Instance, field *fieldTypeCache, name string, value runtime.Value) (string, bool) {
	if field.declared == "" || primitiveFieldMatch(field.spec.kind, value) || (runtime.HasCollectionType(value) && collectionTagMatch(field.spec.kind, field.tags, value)) {
		return "", true
	}
	var bindings map[string]string
	if field.typeParams != nil {
		bindings = runtime.DeclaringClassBindings(instance, ancestorAt(instance.Class, field.depth))
	}
	if vm.matchValueToTypeSpecWith(field.typeParams, bindings, value, field.spec) && vm.bindCollection(value, field.spec, field.typeParams, bindings) {
		return "", true
	}
	owner := instance.Class.Module
	if declaring := ancestorAt(instance.Class, field.depth); declaring != nil {
		owner = declaring.Module
	}
	if len(bindings) > 0 {
		if bound, changed := runtime.SubstituteTypeBindings(vm.castTypeRef(vm.expandTypeAliases(field.declared)), bindings, vm.castTypeRef); changed && bound != nil {
			return vm.boundFieldMismatchMessage(value, field.declared, bound.String(), bindings, instance.Class.Name, name), false
		}
	}
	if field.shown != "" {
		return vm.interfaceFieldMismatchMessage(value, field, instance.Class.Name, name), false
	}
	return vm.fieldMismatchMessage(value, field.declared, owner, instance.Class.Name, name), false
}

func (vm *VM) boundFieldMismatchMessage(value runtime.Value, declared, bound string, bindings map[string]string, className, name string) string {
	var suffix string
	vm.matchCanonical(func() bool {
		suffix = vm.collectionMismatchSuffixStr(value, bound)
		return true
	})
	got := vm.descriptiveRuntimeTypeName(value)
	if suffix != "" {
		got = value.TypeName()
	}
	shown, texts := vm.qualifyBoundMismatch(runtime.BoundTypeDisplay(vm.expandTypeAliases(declared), bound), runtime.CanonicalBindingNames(bindings), value, got, suffix)
	return fmt.Sprintf("cannot assign %s to %s field %s.%s%s", texts[0], shown, className, name, texts[1])
}

func (vm *VM) fieldMismatchMessage(value runtime.Value, declared, owner, className, name string) string {
	declared = vm.expandTypeAliases(declared)
	resolved := declared
	if owner != vm.moduleName && vm.moduleLoader != nil {
		resolved = vm.collectionFieldType(declared, &runtime.Class{Module: owner})
	}
	suffix := vm.collectionMismatchSuffixStr(value, resolved)
	got := vm.descriptiveRuntimeTypeName(value)
	if suffix != "" {
		got = value.TypeName()
	}
	declared, texts := vm.qualifyMismatch(declared, owner, value, got, suffix)
	return fmt.Sprintf("cannot assign %s to %s field %s.%s%s", texts[0], declared, className, name, texts[1])
}

// interfaceFieldMismatchMessage names a type as the interface's own module does, unless the value's type looks the same.
func (vm *VM) interfaceFieldMismatchMessage(value runtime.Value, field *fieldTypeCache, className, name string) string {
	modules := map[string]string{}
	native.QualifyTypeNames(field.declared, func(qualified string) string {
		if module, bare := runtime.SplitCanonicalTypeName(qualified); module != "" {
			modules[strings.ToLower(bare)] = module
		}
		return qualified
	})
	suffix := vm.collectionMismatchSuffixStr(value, field.resolved)
	got := vm.descriptiveRuntimeTypeName(value)
	if suffix != "" {
		got = value.TypeName()
	}
	shown, texts := runtime.QualifyAmbiguousTypeNames(field.shown, func(written string) (string, bool) {
		module, ok := modules[strings.ToLower(written)]
		return module, ok
	}, value, []string{got, suffix})
	return fmt.Sprintf("cannot assign %s to %s field %s.%s%s", texts[0], shown, className, name, texts[1])
}

// primitiveFieldMatch accepts the plain primitive matches without the general matcher; false means "check fully".
func primitiveFieldMatch(kind vmTypeKind, value runtime.Value) bool {
	switch kind {
	case vmTypeInt:
		switch value.(type) {
		case runtime.SmallInt, runtime.Int:
			return true
		}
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
	}
	return false
}

// collectionTagMatch accepts a collection whose element-type tag already equals the declared one; tags are write-barrier enforced.
func collectionTagMatch(kind vmTypeKind, want []string, value runtime.Value) bool {
	if len(want) == 0 {
		return false
	}
	var tags []string
	switch v := value.(type) {
	case *runtime.List:
		if kind != vmTypeList {
			return false
		}
		tags = runtime.CollectionElementTypes(v)
	case runtime.Set:
		if kind != vmTypeSet {
			return false
		}
		tags = runtime.CollectionElementTypes(v)
	case runtime.Dict:
		if kind != vmTypeDict {
			return false
		}
		tags = runtime.CollectionElementTypes(v)
	default:
		return false
	}
	if len(tags) != len(want) {
		return false
	}
	for i := range want {
		if !strings.EqualFold(tags[i], want[i]) {
			return false
		}
	}
	return true
}

func typeMentionsParams(typ string, params map[string]bool) bool {
	if len(params) == 0 {
		return false
	}
	for _, name := range typeNameWords.FindAllString(typ, -1) {
		if params[strings.ToLower(name)] {
			return true
		}
	}
	return false
}

var typeNameWords = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

func classTypeParamSet(class *runtime.Class) map[string]bool {
	if len(class.TypeParameters) == 0 {
		return nil
	}
	names := make(map[string]bool, len(class.TypeParameters))
	for _, param := range class.TypeParameters {
		names[strings.ToLower(param)] = true
	}
	return names
}

type moduleStaticWriter interface {
	StaticSlotForModuleClass(module, className, name string) (string, string, bool)
	SetStaticValueForModuleClass(module, className, name string, value runtime.Value) bool
}

// setClassStatic writes a static through a class value, local or from another module, with the declared-type check.
func (vm *VM) setClassStatic(instruction Instruction, ip int, class runtime.BytecodeClass, name string, value runtime.Value, intLiteral bool) (int, error) {
	declared, owner, ownerModule, write := "", "", vm.moduleName, func() bool { return false }
	remoteModule, remoteClass := class.Module, class.Name
	if class.Module == vm.moduleName {
		remoteModule, remoteClass = "", ""
		if info, ok := vm.classInfo(class.Name); ok {
			for ci := info; ; {
				if idx, present := ci.StaticValues[name]; present && idx >= 0 && int(idx) < vm.constantsLen() {
					declared, owner = ci.StaticTypes[name], ci.Name
					if len(ci.StaticFieldDecorators[name]) > 0 {
						transformed, err := vm.applyFieldDecorators(instruction, &*ci, name, value)
						if err != nil {
							return vm.propagateModuleError(instruction, ip, err)
						}
						value = transformed
					}
					write = func() bool { vm.writeStaticValue(idx, value); return true }
					break
				}
				if ci.ParentIndex < 0 || int(ci.ParentIndex) >= len(vm.curMod.Chunk.Classes) {
					if module, parent, ok := splitQualifiedClassName(ci.ParentName); ok {
						remoteModule, remoteClass = module, parent
					}
					break
				}
				ci = &vm.curMod.Chunk.Classes[ci.ParentIndex]
			}
		}
	}
	if owner == "" && remoteClass != "" {
		if writer, ok := vm.moduleLoader.(moduleStaticWriter); ok {
			if typ, ownerName, found := writer.StaticSlotForModuleClass(remoteModule, remoteClass, name); found {
				transformed, err := vm.moduleLoader.ApplyModuleFieldDecorators(remoteModule, remoteClass, name, value, vm)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				value = transformed
				declared, owner, ownerModule = typ, ownerName, remoteModule
				write = func() bool { return vm.setModuleStaticValue(writer, remoteModule, remoteClass, name, value) }
			}
		}
	}
	if owner == "" {
		if info, ok := vm.classInfo(class.Name); ok && class.Module == vm.moduleName {
			if indices, ok := vm.lookupStaticMethod(info, "__setStatic"); ok {
				functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__setStatic"), indices, []runtime.Value{runtime.String{Value: name}, value}, 0)
				if err != nil {
					return 0, err
				}
				return vm.startResolved(instruction, ip, functionIndex, nil, []runtime.Value{runtime.String{Value: name}, value}, nil)
			}
		}
		if remoteClass != "" && vm.moduleLoader != nil {
			if _, found, err := vm.moduleLoader.CallModuleStaticMethodByName(remoteModule, remoteClass, "__setStatic", []runtime.Value{runtime.String{Value: name}, value}, vm); found {
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(value)
				return ip, nil
			}
		}
		return 0, vm.runtimeError(instruction, "unknown static member %s.%s", class.Name, name)
	}
	if declared != "" {
		if intLiteral {
			value = typedIntLiteralConstant(value, vm.expandTypeAliases(declared))
		} else if widened, ok := vm.widenIntTo(value, declared); ok {
			value = widened
		}
		spec := vm.typeSpec(vm.collectionFieldType(declared, &runtime.Class{Module: ownerModule}))
		if !vm.matchValueToTypeSpec(nil, value, spec) || !vm.bindCollection(value, spec, nil, nil) {
			return vm.throwTyped(instruction, ip, "TypeError", vm.fieldMismatchMessage(value, declared, ownerModule, owner, name))
		}
	}
	write()
	vm.push(value)
	return ip, nil
}

type moduleAliasSource interface {
	ModuleAliasesFor(module string) map[string]string
}

var qualifiedTypeName = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_]*)\.`)

// canonicalTypeQualifiers rewrites import-alias qualifiers in typ to canonical modules, as module declares them.
func (vm *VM) canonicalTypeQualifiers(typ, module string) string {
	if !strings.Contains(typ, ".") {
		return typ
	}
	var aliases map[string]string
	if module == vm.moduleName {
		aliases = vm.importScopeChunk().ModuleAliases
	} else if source, ok := vm.moduleLoader.(moduleAliasSource); ok {
		aliases = source.ModuleAliasesFor(module)
	}
	if len(aliases) == 0 {
		return typ
	}
	return qualifiedTypeName.ReplaceAllStringFunc(typ, func(match string) string {
		if canonical, ok := aliases[strings.TrimSuffix(match, ".")]; ok {
			return canonical + "."
		}
		return match
	})
}
