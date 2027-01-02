package bytecode

import (
	"fmt"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

type rowMapKey struct{ module, name string }

type rowMapMeta struct {
	name   string
	fields []native.RowMapField
}

// RowMapFieldsFor returns the row-mapping metadata of a VM class, computed once per class and shared immutably.
func (vm *VM) RowMapFieldsFor(classValue runtime.Value) (runtime.Value, string, []native.RowMapField, error) {
	target := classValue
	if bound, ok := classValue.(runtime.BoundClass); ok {
		target = bound.Class
	}
	if class, ok := target.(runtime.BytecodeClass); ok {
		if cached, hit := vm.rowMapCache.Load(rowMapKey{class.Module, class.Name}); hit {
			meta := cached.(*rowMapMeta)
			return classValue, meta.name, meta.fields, nil
		}
	}
	vm.rowMapMu.Lock()
	defer vm.rowMapMu.Unlock()
	class, ok := vm.rowMapClass(target)
	if !ok {
		return nil, "", nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("db row mapping expects a class, got %s", classValue.TypeName())}
	}
	key := rowMapKey{class.Module, class.Name}
	if cached, hit := vm.rowMapCache.Load(key); hit {
		meta := cached.(*rowMapMeta)
		return classValue, meta.name, meta.fields, nil
	}
	var fields []native.RowMapField
	var err error
	if vm.moduleLoader != nil {
		fields, err = vm.moduleLoader.RowMapFieldsForModuleClass(class)
	} else {
		fields, err = vm.RowMapFieldsForChunkClass(class)
	}
	if err != nil {
		return nil, "", nil, err
	}
	vm.rowMapCache.Store(key, &rowMapMeta{name: class.Name, fields: fields})
	return classValue, class.Name, fields, nil
}

// rowMapClass resolves a class value without running reflection on this VM when a loader can answer instead.
func (vm *VM) rowMapClass(target runtime.Value) (runtime.BytecodeClass, bool) {
	if vm.moduleLoader == nil {
		return vm.concreteClassValue(target)
	}
	switch v := target.(type) {
	case runtime.BytecodeClass:
		return v, true
	case runtime.DecoratorTarget:
		if v.Target == "class" && v.Class != nil {
			if found, ok := vm.moduleLoader.ClassValueInModule(vm.moduleName, v.Class.Name); ok {
				if class, isClass := found.(runtime.BytecodeClass); isClass {
					return class, true
				}
			}
		}
	}
	return vm.concreteClassValue(target)
}

// RowMapFieldsForChunkClass reads reflect.fields(class, inherited: true) plus constructor defaults for a class of this VM's chunk.
func (vm *VM) RowMapFieldsForChunkClass(class runtime.BytecodeClass) ([]native.RowMapField, error) {
	resolved, ok := vm.concreteClassValue(class)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("db row mapping expects a class, got %s", class.TypeName())}
	}
	list, err := vm.reflectInheritedFields(resolved)
	if err != nil {
		return nil, err
	}
	fields := native.RowMapFieldsFromReflect(list, vm.rowMapEnum)
	infos, err := vm.classFieldsForConversion(resolved)
	if err != nil {
		return nil, err
	}
	native.BindRowMapFields(fields, infos, vm.resolveConversionType)
	native.MarkConstructorDefaults(fields, vm.constructorParams(resolved))
	return fields, nil
}

// constructorParams maps the parameters of the constructor deserialization calls to whether each is required.
func (vm *VM) constructorParams(class runtime.BytecodeClass) map[string]bool {
	if class.Module != vm.moduleName || class.Index < 0 || int(class.Index) >= len(vm.chunk.Classes) {
		return nil
	}
	info := vm.chunk.Classes[class.Index]
	if len(info.ConstructorIndices) == 0 || info.ConstructorIndices[0] < 0 || int(info.ConstructorIndices[0]) >= len(vm.chunk.Functions) {
		return nil
	}
	ctor := vm.chunk.Functions[info.ConstructorIndices[0]]
	params := map[string]bool{}
	for i := ctor.receiverOffset(); i < len(ctor.ParamNames); i++ {
		variadic := ctor.Variadic && i == len(ctor.ParamNames)-1
		defaulted := i < len(ctor.DefaultConstants) && ctor.DefaultConstants[i] >= 0
		params[ctor.displayParamName(i)] = !variadic && !defaulted
	}
	return params
}

// rowMapEnum resolves an enum type name as written in the module that declares the field.
func (vm *VM) rowMapEnum(typeName string, declaring runtime.Value) *runtime.EnumDef {
	class, ok := declaring.(runtime.BytecodeClass)
	if !ok {
		return nil
	}
	scope := vm.importScopeFor(class.Module)
	if dot := strings.LastIndexByte(typeName, '.'); dot > 0 {
		prefix := typeName[:dot]
		if canonical, ok := scope.moduleAliases[prefix]; ok {
			prefix = canonical
		}
		return vm.exportedEnum(prefix, typeName[dot+1:])
	}
	var chunk *Chunk
	if class.Module == vm.moduleName {
		chunk = &vm.chunk
	} else if vm.moduleLoader != nil {
		if foreign, ok := vm.moduleLoader.ModuleChunk(class.Module); ok {
			chunk = foreign
		}
	}
	if chunk != nil {
		for _, constant := range chunk.Constants {
			if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == typeName {
				return enum
			}
		}
	}
	if target, ok := scope.fromImports[typeName]; ok {
		if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			return vm.exportedEnum(target[:dot], target[dot+1:])
		}
	}
	return nil
}

func (vm *VM) exportedEnum(module, name string) *runtime.EnumDef {
	if vm.moduleLoader == nil {
		return nil
	}
	loaded, err := vm.moduleLoader.LoadModule(module, module)
	if err != nil || loaded == nil {
		return nil
	}
	enum, _ := loaded.Exports[name].(*runtime.EnumDef)
	return enum
}
