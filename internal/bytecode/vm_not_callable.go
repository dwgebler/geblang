package bytecode

import "geblang/internal/runtime"

func notInvokable(value runtime.Value) bool {
	switch v := value.(type) {
	case runtime.SmallInt, runtime.Int, runtime.Float, runtime.Decimal, runtime.Bool, runtime.Null,
		runtime.String, *runtime.List, runtime.Dict, runtime.Set, runtime.Bytes, runtime.Type,
		runtime.Range, runtime.EnumVariant, runtime.Error, *runtime.Complex, *runtime.Interface:
		return true
	case *runtime.Instance:
		return !runtime.IsCallableValue(v)
	}
	return false
}

// calleeText is the source text the compiler recorded for the call at instruction, or "" when none was.
func (vm *VM) calleeText(instruction Instruction) string {
	return vm.curMod.Chunk.CalleeNames[CallSiteKey(instruction.Line, instruction.Column)]
}

func calleeOrValue(text string) string {
	if text == "" {
		return "value"
	}
	return text
}

func (vm *VM) notCallableError(instruction Instruction, ip int) (int, error) {
	return vm.throwTyped(instruction, ip, "RuntimeError", calleeOrValue(vm.calleeText(instruction))+" is not callable")
}

func (vm *VM) checkInvokable(instruction Instruction, ip int) (int, error) {
	top := len(vm.stack) - 1
	if top < 0 {
		return ip, nil
	}
	callee := vm.stack[top].ToValue()
	if len(instruction.Operands) == 0 {
		if notInvokable(callee) {
			vm.truncateStack(top)
			return vm.notCallableError(instruction, ip)
		}
		return ip, nil
	}
	module, ok := callee.(*runtime.Module)
	if !ok {
		return ip, nil
	}
	name, _ := vm.constantValue(instruction.Operands[0]).(runtime.String)
	value, ok := vm.moduleExport(module, name.Value)
	if !ok {
		return ip, nil
	}
	switch value.(type) {
	case runtime.BytecodeFunction, runtime.OverloadedFunction, runtime.BytecodeClass:
		return ip, nil
	}
	if runtime.IsCallableValue(value) {
		return ip, nil
	}
	return 0, vm.runtimeError(instruction, "%s.%s is not callable", module.Name, name.Value)
}
