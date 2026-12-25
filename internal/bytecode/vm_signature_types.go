package bytecode

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// vmSignatureTypes judges nominal types in signature checks by resolving names in the current module's scope.
type vmSignatureTypes struct {
	vm         *VM
	typeParams map[string]bool
}

func (t vmSignatureTypes) Nominal(target, actual *ast.TypeRef) (bool, bool) {
	if t.typeParams[strings.ToLower(target.Name)] || t.typeParams[strings.ToLower(actual.Name)] {
		return true, true
	}
	targetBuiltin, actualBuiltin := runtime.IsBuiltinTypeName(target.Name), runtime.IsBuiltinTypeName(actual.Name)
	if targetBuiltin && actualBuiltin {
		return false, false
	}
	if targetBuiltin || actualBuiltin {
		return false, true
	}
	targetModule, targetName, targetOK := t.vm.nominalIdentity(target.Name)
	actualModule, actualName, actualOK := t.vm.nominalIdentity(actual.Name)
	// An unresolvable name, such as another scope's type parameter, is left to the static checker.
	if !targetOK || !actualOK {
		return true, true
	}
	if strings.EqualFold(targetName, actualName) && targetModule == actualModule {
		return true, true
	}
	if class, ok := t.vm.runtimeClassByIdentity(actualModule, actualName); ok {
		return runtime.InstanceClassMatchesExact(class, targetModule, targetName), true
	}
	return false, true
}

// InvokeShape matches the evaluator: a declared class type is accepted where a callable is expected; values are checked precisely.
func (vmSignatureTypes) InvokeShape(*ast.TypeRef) (runtime.CallableShape, bool) {
	return runtime.CallableShape{}, true
}

func (vm *VM) runtimeClassByIdentity(module, name string) (*runtime.Class, bool) {
	if module == vm.moduleName {
		if info, ok := vm.classInfo(name); ok {
			for i := range vm.curMod.Chunk.Classes {
				if &vm.curMod.Chunk.Classes[i] == info {
					return vm.RuntimeClassValue(int64(i)), true
				}
			}
		}
	}
	if module == runtime.BuiltinModule {
		return runtime.BuiltinErrorClass(name)
	}
	if vm.moduleLoader == nil {
		return nil, false
	}
	return vm.moduleLoader.RuntimeClassFor(module, name)
}

func (vm *VM) valueFitsSignature(typeParams map[string]bool, value runtime.Value, sig *ast.TypeRef) bool {
	return runtime.ValueFitsSignature(value, sig, vmSignatureTypes{vm: vm, typeParams: typeParams}, vm.callableShapes)
}

func (vm *VM) callableShapes(value runtime.Value) ([]runtime.CallableShape, bool) {
	switch v := value.(type) {
	case runtime.BytecodeFunction, runtime.BytecodeClosure:
		info, offset, _, ok := vm.valueCallSignature(value)
		if !ok {
			if fn, isFn := v.(runtime.BytecodeFunction); isFn && fn.Parameters != nil {
				params := fn.Parameters
				if len(params) > 0 && params[0].Name == "this" {
					params = params[1:]
				}
				return []runtime.CallableShape{runtime.ShapeFromMetadata(params, fn.ReturnType, fn.TypeParameters)}, true
			}
			return nil, false
		}
		return []runtime.CallableShape{functionInfoShape(info, offset)}, true
	case runtime.Function:
		if v.BridgeOrigin != nil {
			return vm.callableShapes(v.BridgeOrigin)
		}
		if t := v.MethodTarget; t != nil {
			if info, ok := vm.functionInfoIn(t.Module, t.Index); ok {
				return []runtime.CallableShape{functionInfoShape(info, 1)}, true
			}
		}
	case runtime.DecoratorTarget:
		if v.Callable != nil {
			return vm.callableShapes(v.Callable)
		}
	case *runtime.Instance:
		if v == nil || v.Class == nil {
			return nil, true
		}
		return vm.invokeShapes(v.Class), true
	}
	return nil, false
}

// invokeShapes walks the runtime class chain, which crosses modules, to the nearest class declaring __invoke.
func (vm *VM) invokeShapes(class *runtime.Class) []runtime.CallableShape {
	for c := class; c != nil; c = c.Parent {
		var infos []FunctionInfo
		if c.DeclaringModule() == vm.moduleName {
			infos = vm.curMod.Chunk.OwnMethodInfos(c.Name, "__invoke")
		} else if vm.moduleLoader != nil {
			infos, _ = vm.moduleLoader.ModuleOwnMethodInfos(c.DeclaringModule(), c.Name, "__invoke")
		}
		if len(infos) == 0 {
			continue
		}
		shapes := make([]runtime.CallableShape, len(infos))
		for i, info := range infos {
			shapes[i] = functionInfoShape(info, 1)
		}
		return shapes
	}
	return nil
}

func functionInfoShape(info FunctionInfo, offset int) runtime.CallableShape {
	params := make([]runtime.ParameterMetadata, 0, len(info.ParamTypes))
	for i := offset; i < len(info.ParamTypes); i++ {
		params = append(params, runtime.ParameterMetadata{
			Type:       info.ParamTypes[i],
			HasDefault: i < len(info.DefaultConstants) && info.DefaultConstants[i] >= 0,
			Variadic:   info.Variadic && i == len(info.ParamTypes)-1,
		})
	}
	return runtime.ShapeFromMetadata(params, info.ReturnCheckType, info.TypeParameters)
}

func (vm *VM) signatureCheck(value runtime.Value, sig *ast.TypeRef) bool {
	return vm.valueFitsSignature(nil, value, sig)
}
