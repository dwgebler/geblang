package bytecode

import (
	"slices"

	"geblang/internal/runtime"
)

// overloadCallSet is the callee of one direct call to an overloaded function.
func (vm *VM) overloadCallSet(indices []int64) runtime.OverloadedFunction {
	return runtime.OverloadedFunction{Name: vm.curMod.Chunk.Functions[indices[0]].Name, Module: vm.moduleName, Indices: indices, DirectCall: true}
}

// selectFromSet chooses from set by the runtime arguments, which it returns in parameter order.
func (vm *VM) selectFromSet(instruction Instruction, set runtime.OverloadedFunction, args []runtime.Value, names, types []string, fromSpread, literals []bool) (int64, []runtime.Value, error) {
	fits := vm.returnFits(set.Indices, vm.returnSiteOf(instruction))
	indices := set.Indices
	// Overloads that fit alike leave the choice to the arguments, which the selection below tries unwidened first too.
	if !fits.alike || names != nil || fromSpread != nil || literals != nil || len(types) > 0 {
		indices = vm.firstAcceptingPass(set.Indices, args, names, fromSpread, fits)
		indices = vm.keepWrittenTypes(indices, args, names, types, fromSpread)
	}
	name := plainOverload(set.Name)
	switch {
	case fromSpread != nil:
		return vm.selectSpreadOverload(instruction, name, indices, args, names, fromSpread, 0)
	case names != nil:
		vm.typeNamedLiterals(indices, 0, args, names, literals, nil)
		return vm.selectRuntimeNamedFunction(instruction, name, indices, args, names, 0)
	}
	index, err := vm.selectRuntimeFunctionLiterals(instruction, name, indices, args, 0, literals, nil)
	return index, args, err
}

// callOverloadSet selects from set by the runtime arguments and runs the winner.
func (vm *VM) callOverloadSet(instruction Instruction, ip int, set runtime.OverloadedFunction, args []runtime.Value, names, types []string, fromSpread, literals []bool) (int, error) {
	index, args, err := vm.selectFromSet(instruction, set, args, names, types, fromSpread, literals)
	if err != nil {
		return 0, err
	}
	var bindings map[string]string
	if len(types) > 0 {
		bindings = vm.bindWrittenTypes(index, types).TypeBindings
	}
	var result runtime.Value
	if vm.overloadWinnerAsync(index, vm) {
		bound := vm.bindWrittenTypes(index, types)
		bound.Name, bound.Async = set.Name, true
		result = vm.startAsyncCallable(bound, args)
	} else if result, err = vm.CallFunctionBound(index, args, bindings, false); err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	vm.push(result)
	return ip, nil
}

func (vm *VM) bindWrittenTypes(index int64, types []string) runtime.BytecodeFunction {
	return vm.bindCallTypeArgs(runtime.BytecodeFunction{Module: vm.moduleName, Index: index, TypeParameters: vm.curMod.Chunk.Functions[index].TypeParameters}, types)
}

// keepWrittenTypes breaks a tie by the call's written type arguments, which otherwise only check the winner.
func (vm *VM) keepWrittenTypes(indices []int64, args []runtime.Value, names, types []string, fromSpread []bool) []int64 {
	if len(indices) < 2 || len(types) == 0 {
		return indices
	}
	var kept []int64
	for _, index := range indices {
		if vm.overloadAccepts(index, 0, args, names, fromSpread, vm.bindWrittenTypes(index, types).TypeBindings, true) {
			kept = append(kept, index)
		}
	}
	if len(kept) == 0 {
		return indices
	}
	return kept
}

// firstAcceptingPass narrows indices to the overloads of the first pass that accepts the arguments, or drops only those whose return type cannot fit.
func (vm *VM) firstAcceptingPass(indices []int64, args []runtime.Value, names []string, fromSpread []bool, fits returnFits) []int64 {
	for _, pass := range runtime.OverloadPasses {
		var accepted []int64
		for i, index := range indices {
			if fits.each[i] == pass.Fit && vm.overloadAccepts(index, 0, args, names, fromSpread, nil, pass.Widen) {
				accepted = append(accepted, index)
			}
		}
		if len(accepted) > 0 {
			return accepted
		}
	}
	return fits.fitting
}

// returnFits is how the return types of one overload set suit a call site; fitting leaves out the misfits.
type returnFits struct {
	each    []runtime.ReturnFit
	fitting []int64
	alike   bool
}

// returnFits works out the fits of a direct call once; the operands that list its overloads belong to that call alone.
func (vm *VM) returnFits(indices []int64, site returnSite) returnFits {
	if fits, ok := vm.returnFitsCache[&indices[0]]; ok {
		return fits
	}
	fits := returnFits{each: make([]runtime.ReturnFit, len(indices)), alike: true}
	expected := site.expected()
	for i, index := range indices {
		fits.each[i] = vm.returnFit(&vm.curMod.Chunk.Functions[index], site, expected)
		if fits.each[i] != runtime.ReturnMisfit {
			fits.fitting = append(fits.fitting, index)
		}
		fits.alike = fits.alike && fits.each[i] == fits.each[0]
	}
	fits.alike = fits.alike && len(fits.fitting) > 0
	if vm.returnFitsCache == nil {
		vm.returnFitsCache = map[*int64]returnFits{}
	}
	vm.returnFitsCache[&indices[0]] = fits
	return fits
}

func (vm *VM) overloadAccepts(index int64, offset int, args []runtime.Value, names []string, fromSpread []bool, bindings map[string]string, widen bool) bool {
	function := &vm.curMod.Chunk.Functions[index]
	if fromSpread != nil {
		args, names = dropUnknownSpreadNames(args, names, fromSpread, function.ParamNames[min(offset, len(function.ParamNames)):])
	}
	if slices.ContainsFunc(names, func(name string) bool { return name != "" }) {
		var err error
		if args, err = vm.orderRuntimeArguments(Instruction{}, function, args, names, offset); err != nil {
			return false
		}
	}
	least, most, variadic := bytecodeFunctionArityRange(function, offset)
	return len(args) >= least && (variadic || len(args) <= most) && vm.runtimeArgumentsFit(function, args, offset, bindings, widen)
}
