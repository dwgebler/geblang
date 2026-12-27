package bytecode

import (
	"geblang/internal/runtime"
)

// parentTypeBindings is what the extends clauses below parent wrote for its type parameters; nil when it has none or instance leaves them open.
func (vm *VM) parentTypeBindings(parent *ClassInfo, instance *runtime.Instance) map[string]string {
	if len(parent.TypeParameters) == 0 || instance == nil || instance.Class == nil {
		return nil
	}
	for class := instance.Class.Parent; class != nil; class = class.Parent {
		if class.Name == parent.Name && class.Module == vm.moduleName {
			return runtime.DeclaringClassBindings(instance, class)
		}
	}
	return nil
}

func (vm *VM) selectParentConstructor(instruction Instruction, name string, candidates []int64, args []runtime.Value, literals []bool, written, all map[string]string) (int64, error) {
	if len(written) == 0 {
		return vm.selectRuntimeFunctionLiterals(instruction, plainOverload(name), candidates, args, 1, literals, boundNames(all))
	}
	index, err := vm.pickRuntimeFunction(instruction, plainOverload(name), candidates, args, 1, written)
	if literals == nil {
		return index, err
	}
	if err != nil {
		return vm.selectRuntimeFunctionLiterals(instruction, plainOverload(name), candidates, args, 1, literals, boundNames(written))
	}
	vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[index], args, 1, literals, written)
	return index, nil
}

// keepBoundFits keeps the constructors that take a named call's arguments under the written types of their class, or all when none does.
func (vm *VM) keepBoundFits(candidates []int64, args []runtime.Value, names []string, fromSpread []bool, written map[string]string) []int64 {
	if len(candidates) < 2 || len(written) == 0 {
		return candidates
	}
	var kept []int64
	for _, index := range candidates {
		function := &vm.curMod.Chunk.Functions[index]
		known, knownNames := dropUnknownSpreadNames(args, names, fromSpread, function.ParamNames[1:])
		if bound, ok := vm.bindSpreadArguments(function, known, knownNames, 1); ok && vm.runtimeArgumentsMatchWith(function, bound, 1, written) {
			kept = append(kept, index)
		}
	}
	if len(kept) == 0 {
		return candidates
	}
	return kept
}

// settleConstructorArgs checks args against a generic class's written types and converts the ints that become decimal or float.
func (vm *VM) settleConstructorArgs(index int64, args []runtime.Value, bindings map[string]string) (string, bool) {
	fn := &vm.curMod.Chunk.Functions[index]
	for i, arg := range args {
		position := i + 1
		if fn.Variadic && position >= len(fn.ParamTypes)-1 {
			position = len(fn.ParamTypes) - 1
		}
		if arg == nil || isPendingDefault(arg) || position >= len(fn.ParamTypes) || fn.ParamTypes[position] == "" {
			continue
		}
		if msg, ok := vm.paramMismatchMessage(fn, position, arg, fn.typeParamSet, bindings); !ok {
			return msg, false
		}
		if widened, ok := vm.widenBoundInt(arg, fn.ParamTypes[position], bindings); ok {
			args[i] = widened
		}
	}
	return "", true
}

// callConstructorBound runs a constructor of an existing instance from another module's call.
func (vm *VM) callConstructorBound(index int64, args []runtime.Value, bindings map[string]string) (runtime.Value, error) {
	if len(bindings) == 0 || !vm.directEntryEligible(index) {
		return vm.callFunctionLinked(index, args, vm.wrapperLink())
	}
	vm.pendingTypeBindings = bindings
	defer func() { vm.pendingTypeBindings = nil }()
	return vm.executeFunctionDirect(index, args)
}
