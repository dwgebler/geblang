package bytecode

import (
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

var bindingRefCache sync.Map

func parsedBindingRef(bound string) *ast.TypeRef {
	if cached, ok := bindingRefCache.Load(bound); ok {
		ref, _ := cached.(*ast.TypeRef)
		return ref
	}
	ref, err := parser.ParseTypeRef(bound)
	if err != nil {
		ref = nil
	}
	bindingRefCache.Store(bound, ref)
	return ref
}

// execRareOp runs opcodes kept out of the dispatch loop so they do not grow its hot path.
func (vm *VM) execRareOp(instruction Instruction) error {
	switch instruction.Op {
	case OpWrapperTail:
		return errWrapperEntry
	case OpCheckAssertBool:
		top, err := vm.peek()
		if err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		if _, ok := top.(runtime.Bool); !ok {
			return vm.typedFault(instruction, "TypeError", "assert condition must be bool, got "+top.TypeName())
		}
		return nil
	case OpMatchTypeKind:
		top, err := vm.peek()
		if err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		if len(instruction.Operands) > 0 && instruction.Operands[0] == 0 {
			_, isEnum := top.(*runtime.EnumDef)
			vm.push(runtime.Bool{Value: isEnum})
			return nil
		}
		vm.push(runtime.Bool{Value: runtime.CaseNameIsType(top)})
		return nil
	case OpMatchModuleMember:
		canonical, err := vm.constantStringAt(instruction, instruction.Operands[0], "module name must be string")
		if err != nil {
			return err
		}
		name, err := vm.constantStringAt(instruction, instruction.Operands[1], "member name must be string")
		if err != nil {
			return err
		}
		value, ok := vm.caseModuleMember(canonical, name)
		if !ok {
			vm.push(runtime.Null{})
			vm.push(runtime.Bool{Value: true})
			return nil
		}
		vm.push(value)
		vm.push(runtime.Bool{Value: runtime.CaseNameIsType(value)})
		return nil
	case OpDisplayString, OpPrint, OpPrintln:
		return vm.execDisplayOp(instruction)
	case OpLoadInterface:
		return vm.loadInterface(instruction)
	case OpLoadTypeParam:
		return vm.loadTypeParam(instruction)
	case OpLoadErrorClass:
		name, err := vm.constantString(instruction, "error class name must be string")
		if err != nil {
			return err
		}
		class, ok := runtime.BuiltinErrorClass(name)
		if !ok {
			return vm.fatalError(instruction, "unknown built-in error class %s", name)
		}
		vm.push(class)
		return nil
	}
	return vm.fatalError(instruction, "unknown opcode %d", instruction.Op)
}

func (vm *VM) loadTypeParam(instruction Instruction) error {
	if len(instruction.Operands) < 2 {
		return vm.fatalError(instruction, "type parameter load has invalid operands")
	}
	name, err := vm.constantStringAt(instruction, instruction.Operands[0], "type parameter name must be string")
	if err != nil {
		return err
	}
	owner, err := vm.constantStringAt(instruction, instruction.Operands[1], "type parameter owner must be string")
	if err != nil {
		return err
	}
	bound := ""
	if n := len(vm.frames); n > 0 {
		bound = vm.frames[n-1].typeBindings[name]
	}
	if bound == "" {
		return vm.callPropagate(instruction, runtime.TypeParamUnboundError(name, owner))
	}
	value, err := vm.typeParamBindingValue(name, bound)
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	if _, builtin := value.(runtime.Type); builtin && len(instruction.Operands) > 2 && instruction.Operands[2] == 1 {
		return vm.callPropagate(instruction, runtime.TypeParamNotConstructibleError(name, bound))
	}
	vm.push(value)
	return nil
}

func (vm *VM) typeParamBindingValue(name, bound string) (runtime.Value, error) {
	kind, className, args := runtime.ClassifyTypeParamBinding(parsedBindingRef(bound))
	switch kind {
	case runtime.TypeParamBindingBuiltin:
		return runtime.Type{Name: className}, nil
	case runtime.TypeParamBindingClass:
		class, ok := vm.classByBoundName(className)
		if !ok {
			return nil, runtime.TypeParamNotClassError(name, bound)
		}
		if len(args) == 0 {
			return class, nil
		}
		return runtime.BoundClass{Class: class, TypeArgs: args}, nil
	}
	return nil, runtime.TypeParamNotClassError(name, bound)
}

// classByBoundName resolves a binding's class name, which is spelled as at the binding call site and may belong to another module.
func (vm *VM) classByBoundName(name string) (runtime.Value, bool) {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix, member := name[:dot], name[dot+1:]
		if vm.moduleLoader != nil {
			if class, ok := vm.moduleLoader.ClassValueInModule(prefix, member); ok {
				return class, true
			}
		}
		name = member
	}
	class, ok := vm.resolveDeserializeClass(name)
	if !ok {
		return nil, false
	}
	if bc, isClass := class.(runtime.BytecodeClass); isClass && bc.Name != name {
		return nil, false
	}
	return class, true
}

func classTypeBindings(params []string, typeArgs []string) map[string]string {
	if len(typeArgs) == 0 {
		return nil
	}
	bindings := make(map[string]string, len(typeArgs))
	for i, param := range params {
		if i < len(typeArgs) {
			bindings[param] = typeArgs[i]
		}
	}
	return bindings
}

func (vm *VM) boundFieldTypeInfos(class runtime.BytecodeClass, typeArgs []string) []native.ClassFieldInfo {
	var target runtime.Value = class
	if len(typeArgs) > 0 {
		target = runtime.BoundClass{Class: class, TypeArgs: typeArgs}
	}
	fields, _ := vm.classFieldsForConversion(target)
	return fields
}

// caseModuleMember reads a module member without failing, a source export first as the evaluator does.
func (vm *VM) caseModuleMember(canonical, name string) (runtime.Value, bool) {
	if vm.moduleLoader != nil {
		if module, err := vm.moduleLoader.LoadModule(canonical, ""); err == nil && module != nil {
			if value, ok := vm.moduleExport(module, name); ok {
				return value, true
			}
		}
	}
	return vm.nativeMemberValue(canonical, name)
}
