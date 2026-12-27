package bytecode

import (
	"slices"

	"geblang/internal/runtime"
)

// typeLookup gives the type bindings that apply to one candidate of a call.
type typeLookup interface {
	bindingsFor(vm *VM, function *FunctionInfo) map[string]string
}

type boundNames map[string]string

func (names boundNames) bindingsFor(*VM, *FunctionInfo) map[string]string { return names }

// receiverTypes looks names up in the class that declares the candidate.
type receiverTypes struct{ instance *runtime.Instance }

func (types receiverTypes) bindingsFor(vm *VM, function *FunctionInfo) map[string]string {
	if !types.instance.HasTypeScopes() {
		return types.instance.TypeBindings
	}
	return vm.instanceBindingsFor(function, types.instance)
}

func (vm *VM) lookUpTypes(types typeLookup, function *FunctionInfo) map[string]string {
	if types == nil {
		return nil
	}
	return types.bindingsFor(vm, function)
}

// recordOwners notes the class that declares each method, constructor, destructor and computed field default.
func recordOwners(functions []FunctionInfo, classes []ClassInfo) {
	for i := range classes {
		class := &classes[i]
		own := func(indices ...int64) {
			for _, index := range indices {
				if index >= 0 && int(index) < len(functions) {
					functions[index].owner = int32(i + 1)
				}
			}
		}
		for _, indices := range class.Methods {
			own(indices...)
		}
		own(class.ConstructorIndices...)
		own(class.DestructorIndex)
		own(class.FieldDefaultFuncs...)
	}
}

// typeNamer reports the classes, interfaces, enums and imports of chunk and the type parameters of the methods of the class at owner.
func typeNamer(chunk Chunk, owner int64) func(string) bool {
	classes, interfaces, constants, imports, functions := chunk.Classes, chunk.Interfaces, chunk.Constants, chunk.FromImports, chunk.Functions
	return func(name string) bool {
		if _, imported := imports[name]; imported {
			return true
		}
		return slices.ContainsFunc(classes, func(class ClassInfo) bool { return class.Name == name }) ||
			slices.ContainsFunc(interfaces, func(iface InterfaceInfo) bool { return iface.Name == name }) ||
			slices.ContainsFunc(constants, func(value runtime.Value) bool {
				enum, ok := value.(*runtime.EnumDef)
				return ok && enum.Name == name
			}) ||
			slices.ContainsFunc(functions, func(function FunctionInfo) bool {
				return int64(function.owner) == owner+1 && slices.Contains(function.TypeParameters, name)
			})
	}
}
