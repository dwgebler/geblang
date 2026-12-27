package bytecode

import (
	"errors"
	"slices"
	"strings"

	"geblang/internal/runtime"
)

// tiedLiterals reports a mask that literalTie marked; no other mask is longer than the arguments.
func tiedLiterals(literals []bool, argc int) bool {
	return len(literals) > argc
}

// literalTie marks literals when the overloads that take them as ints tie, so that selection converts them instead.
func (vm *VM) literalTie(classInfo *ClassInfo, indices []int64, call overloadCall) []bool {
	if tiedLiterals(call.literals, len(call.args)) || !slices.Contains(call.literals, true) {
		return call.literals
	}
	return vm.markLiteralTie(classInfo, indices, call)
}

// markLiteralTie is apart from literalTie because its closures move call to the heap, which a call without literals must not pay for.
func (vm *VM) markLiteralTie(classInfo *ClassInfo, indices []int64, call overloadCall) []bool {
	foreign := vm.moduleLoader != nil && vm.hasForeignAncestor(classInfo)
	if call.names == nil && !foreign {
		return call.literals
	}
	if call.names == nil {
		vm.typeAgreedLiterals(classInfo, indices, call)
	}
	tied, found := vm.overloadsTie(indices, call, false)
	// Without a literal to convert here, the module that declares the tied overloads settles it.
	if !found && foreign && vm.localLiteralCost(indices, call) >= 0 {
		vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { tied = home.classOverloadsTie(parent, call) })
	}
	if !tied {
		return call.literals
	}
	marked := make([]bool, len(call.args)+1)
	copy(marked, call.literals)
	return marked
}

// typeAgreedLiterals converts the integer literals of a positional call that every overload, imported ones included, takes as the same float or decimal type.
func (vm *VM) typeAgreedLiterals(classInfo *ClassInfo, indices []int64, call overloadCall) {
	for i := range call.args {
		if i >= len(call.literals) || !call.literals[i] {
			continue
		}
		agreed := ""
		if !vm.agreeOnParameter(indices, i+call.paramOffset(), &agreed) {
			continue
		}
		vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) {
			if !home.classAgreesOnParameter(parent, call, i, &agreed) {
				agreed = ""
			}
		})
		if agreed == "" || agreed == "float" && !runtime.IntFitsFloat(call.args[i]) {
			continue
		}
		if converted, err := castValue(call.args[i], agreed); err == nil {
			call.args[i] = converted
		}
	}
}

func (vm *VM) classAgreesOnParameter(classInfo *ClassInfo, call overloadCall, argument int, agreed *string) bool {
	if !vm.agreeOnParameter(vm.callIndices(classInfo, call), argument+call.paramOffset(), agreed) {
		return false
	}
	agree := true
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { agree = home.classAgreesOnParameter(parent, call, argument, agreed) })
	return agree
}

// agreeOnParameter reports whether every overload of indices types the parameter as agreed, or alike as float or decimal when that is still empty.
func (vm *VM) agreeOnParameter(indices []int64, position int, agreed *string) bool {
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return false
		}
		types := vm.curMod.Chunk.Functions[index].ParamTypes
		if position >= len(types) {
			return false
		}
		target := strings.ToLower(strings.TrimPrefix(vm.expandTypeAliases(types[position]), "?"))
		if target != "float" && target != "decimal" || *agreed != "" && *agreed != target {
			return false
		}
		*agreed = target
	}
	return true
}

// overloadsTie reports whether several overloads of indices take the arguments, after int widening if widen is set, and none is preferred; found is false when none takes them.
func (vm *VM) overloadsTie(indices []int64, call overloadCall, widen bool) (tied, found bool) {
	var matches []int64
	for _, index := range indices {
		if index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) && vm.callApplies(index, call, widen) {
			matches = append(matches, index)
		}
	}
	return len(matches) > 1 && len(vm.preferredOverloads(matches, call.site)) > 1, len(matches) > 0
}

func (vm *VM) classOverloadsTie(classInfo *ClassInfo, call overloadCall) bool {
	tied, found := vm.overloadsTie(vm.callIndices(classInfo, call), call, false)
	if !found {
		vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { tied = home.classOverloadsTie(parent, call) })
	}
	return tied
}

// inParentModule runs a read-only query on the class of another module that classInfo descends from, if any.
func (vm *VM) inParentModule(classInfo *ClassInfo, query func(home *VM, parent *ClassInfo)) {
	module, parent, boundary := vm.crossModuleBoundary(classInfo)
	runner, ok := vm.moduleLoader.(moduleVMRunner)
	if !boundary || !ok {
		return
	}
	runner.WithModuleVM(module, func(home *VM) {
		if parentInfo, ok := home.classInfo(parent); ok {
			query(home, parentInfo)
		}
	})
}

func (vm *VM) callIndices(classInfo *ClassInfo, call overloadCall) []int64 {
	lookup := vm.lookupMethodShared
	if call.static {
		lookup = vm.lookupStaticMethod
	}
	indices, _ := lookup(classInfo, call.name)
	return indices
}

func (call overloadCall) paramOffset() int {
	if call.static {
		return 0
	}
	return 1
}

// localLiteralCost is the fewest literal conversions with which an overload of indices takes the call; -1 when none does.
func (vm *VM) localLiteralCost(indices []int64, call overloadCall) int {
	if call.names == nil {
		return vm.localLiteralOverloadCost(indices, call.args, call.paramOffset(), call.literals, call.typeArgs)
	}
	_, _, cost := vm.closestNamedLiterals(indices, call.paramOffset(), call.args, call.names, call.literals, nil, call.typeArgs)
	return cost
}

func (vm *VM) classLiteralCost(classInfo *ClassInfo, call overloadCall) int {
	best := vm.localLiteralCost(vm.callIndices(classInfo, call), call)
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) {
		if cost := home.classLiteralCost(parent, call); cost >= 0 && (best < 0 || cost < best) {
			best = cost
		}
	})
	return best
}

// literalsBelongAbove reports whether an ancestor in another module takes the call with fewer literal conversions than indices do.
func (vm *VM) literalsBelongAbove(classInfo *ClassInfo, indices []int64, call overloadCall) bool {
	local, above := vm.localLiteralCost(indices, call), -1
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { above = home.classLiteralCost(parent, call) })
	return above >= 0 && (local < 0 || above < local)
}

// closestNamedLiterals lists the overloads that take a named call with the fewest literal conversions, each with its arguments in parameter order.
func (vm *VM) closestNamedLiterals(indices []int64, paramOffset int, args []runtime.Value, names []string, literals []bool, types typeLookup, typeArgs []string) (closest []int64, ordered [][]runtime.Value, cost int) {
	cost = -1
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		function := &vm.curMod.Chunk.Functions[index]
		converted := slices.Clone(args)
		count := vm.typeNamedLiteralInfos([]*FunctionInfo{function}, paramOffset, converted, names, literals, types)
		if count == 0 || cost >= 0 && count > cost {
			continue
		}
		bound, err := vm.orderRuntimeArguments(Instruction{}, function, converted, names, paramOffset)
		if err != nil || !vm.runtimeArgumentsMatchWith(function, bound, paramOffset, vm.writtenBindings(function, typeArgs)) {
			continue
		}
		if count != cost {
			closest, ordered, cost = nil, nil, count
		}
		closest, ordered = append(closest, index), append(ordered, bound)
	}
	return closest, ordered, cost
}

// selectNamedLiterals is selectRuntimeNamedFunction for a call with integer literals, which convert when that settles a tie.
func (vm *VM) selectNamedLiterals(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, names []string, literals []bool, paramOffset int, types typeLookup, written ...[]string) (int64, []runtime.Value, error) {
	tied := tiedLiterals(literals, len(args))
	if literals != nil && !tied {
		vm.typeNamedLiterals(indices, paramOffset, args, names, literals, types)
	}
	index, ordered, err := vm.selectRuntimeNamedFunction(instruction, name, indices, args, names, paramOffset, written...)
	if err != nil {
		var refused vmThrownError
		if errors.As(err, &refused) {
			return index, ordered, err
		}
	}
	if !tied && (err == nil || len(indices) < 2) || !slices.Contains(literals, true) {
		return index, ordered, err
	}
	closest, converted, _ := vm.closestNamedLiterals(indices, paramOffset, args, names, literals, types, slices.Concat(written...))
	if preferred := vm.preferredOverloads(closest, vm.returnSiteOf(instruction)); len(preferred) == 1 {
		return preferred[0], converted[slices.Index(closest, preferred[0])], nil
	}
	if err == nil {
		err = vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadLabel(name, indices))
	}
	return index, ordered, err
}
