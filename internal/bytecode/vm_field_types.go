package bytecode

import (
	"fmt"
	"regexp"
	"strings"

	"geblang/internal/runtime"
)

// setFieldIntLiteral marks an OpSetField whose value is an integer literal, typed by the target field.
const setFieldIntLiteral = 1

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
	spec       vmTypeSpec
	typeParams map[string]bool
	tags       []string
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
				cache.spec = vm.typeSpec(vm.collectionFieldType(declared, c))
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
	field := vm.resolveFieldType(instance.Class, name)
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
				return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{runtime.String{Value: name}, value}, nil)
			}
		}
		if remoteClass != "" && vm.moduleLoader != nil {
			if _, found, err := vm.moduleLoader.CallModuleStaticMethodByName(remoteModule, remoteClass, "__setStatic", []runtime.Value{runtime.String{Value: name}, value}); found {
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
