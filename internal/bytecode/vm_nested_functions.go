package bytecode

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	argbinding "geblang/internal/binding"
	"geblang/internal/runtime"
)

func (vm *VM) bindNestedFunction(instruction Instruction) error {
	value, err := vm.pop()
	if err != nil {
		return err
	}
	index := instruction.Operands[1]
	info := vm.curMod.Chunk.Functions[index]
	signature := value
	if len(info.Decorators) > 0 {
		original := value
		if closure, ok := value.(runtime.BytecodeClosure); ok && info.Async {
			closure.AsyncInline = true
			original = closure
		}
		value, _, err = vm.applyFunctionDecorators(info, original)
		if err != nil {
			return err
		}
	}
	var previous runtime.Value
	if !vm.localIsPendingFunction(instruction.Operands[0]) {
		if previous, err = vm.getLocal(instruction.Operands[0]); err != nil {
			return err
		}
	}
	addition := vm.boundFunctionValue(index, value)
	if len(info.Decorators) > 0 {
		addition.Signatures = []runtime.Value{signature}
	} else {
		addition.Signatures = []runtime.Value{nil}
	}
	bound := addition
	if old, ok := previous.(runtime.OverloadedFunction); ok {
		bound = old
		bound.Overloads = append(append([]runtime.Function(nil), old.Overloads...), addition.Overloads...)
		bound.Callables = append(append([]runtime.Value(nil), old.Callables...), addition.Callables...)
		bound.Signatures = append(append([]runtime.Value(nil), old.Signatures...), addition.Signatures...)
		bound.Indices = append(append([]int64(nil), old.Indices...), index)
		bound.Defaults = append(append([][]runtime.Value(nil), old.Defaults...), addition.Defaults...)
	}

	return vm.setLocal(instruction.Operands[0], bound)
}

func (vm *VM) localIsPendingFunction(slot int64) bool {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		return false
	}
	boxed := vm.localsStack[idx].Boxed
	if cell, ok := boxed.(*runtime.BytecodeCell); ok {
		boxed = cell.Load()
	}
	_, pending := boxed.(runtime.PendingFunction)
	return pending
}

func (vm *VM) boundFunctionValue(index int64, value runtime.Value) runtime.OverloadedFunction {
	info := vm.curMod.Chunk.Functions[index]
	offset := int(info.UpvalueCount)
	if vm.methodReceiverFuncs[index] {
		offset++
	}
	metadata := runtime.Function{Name: info.Name, Parameters: overloadParams(&info)[offset:], TypeParameters: info.TypeParameters, Async: info.Async}
	if written := cmp.Or(info.ReturnCheckType, info.ReturnType); written != "" {
		metadata.ReturnType = parsedBindingRef(vm.canonicalNameBeside(vm.expandTypeAliases(written), info.matchTypeParams))
	}
	if len(info.OuterTypeParameters) > 0 && len(vm.frames) > 0 {
		metadata.TypeBindings = vm.frames[len(vm.frames)-1].typeBindings
	}
	for i := range metadata.Parameters {
		if metadata.Parameters[i].Type != nil {
			metadata.Parameters[i].Type = parsedBindingRef(vm.canonicalNameBeside(info.ParamTypes[offset+i], info.matchTypeParams))
		}
	}
	defaults := make([]runtime.Value, len(metadata.Parameters))
	for i := range defaults {
		if constant := info.DefaultConstants[offset+i]; constant >= 0 {
			defaults[i] = vm.constantValue(constant)
		}
	}
	return runtime.OverloadedFunction{Name: info.Name, Module: vm.moduleName, Overloads: []runtime.Function{metadata}, Callables: []runtime.Value{value}, Signatures: []runtime.Value{vm.bytecodeFunctionValue(index, true)}, Indices: []int64{index}, Defaults: [][]runtime.Value{defaults}}
}

func bindBoundArguments(set runtime.OverloadedFunction, pos int, args []runtime.Value, names []string) ([]runtime.Value, error) {
	fn := set.Overloads[pos]
	sig := argbinding.Signature{FuncName: set.Name, ParamNames: make([]string, len(fn.Parameters)), HasDefault: make([]bool, len(fn.Parameters))}
	for i, param := range fn.Parameters {
		sig.ParamNames[i] = param.Name.Value
		sig.HasDefault[i] = param.Default != nil
	}
	sig.Variadic = len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic
	if sig.Variadic {
		sig.HasDefault[len(sig.HasDefault)-1] = true
	}
	provided := make([]argbinding.Arg, len(args))
	for i := range args {
		if i < len(names) {
			provided[i].Name = names[i]
		}
	}
	result, err := argbinding.Order(sig, provided)
	if err != nil {
		return nil, err
	}
	ordered := make([]runtime.Value, len(result.Slots))
	for i, slot := range result.Slots {
		if slot != argbinding.DefaultSlot && args[slot] != nil {
			ordered[i] = args[slot]
		} else if i < len(set.Defaults[pos]) {
			ordered[i] = cloneContainerDefault(set.Defaults[pos][i])
		}
	}
	if sig.Variadic && len(ordered) > 0 && ordered[len(ordered)-1] == nil {
		ordered = ordered[:len(ordered)-1]
	}
	for _, arg := range result.TailArgs {
		ordered = append(ordered, args[arg])
	}
	return ordered, nil
}

// overloadMatchInfo gives form pos of set the shape the ordinary argument matcher reads, with the offset of its first parameter; canonical is set when the types are spelled for another module.
func (vm *VM) overloadMatchInfo(set runtime.OverloadedFunction, pos int) (info *FunctionInfo, offset int, canonical bool) {
	form := set.Overloads[pos]
	if functions := vm.curMod.Chunk.Functions; set.Module == vm.moduleName && pos < len(set.Indices) && int(set.Indices[pos]) < len(functions) {
		info = &functions[set.Indices[pos]]
		offset = int(info.UpvalueCount)
		if len(info.ParamNames)-offset > len(form.Parameters) {
			offset++
		}
		return info, offset, false
	}
	params := form.CallParameters()
	info = &FunctionInfo{ParamTypes: make([]string, len(params)), Variadic: len(params) > 0 && params[len(params)-1].Variadic}
	for i, param := range params {
		if param.Type != nil {
			info.ParamTypes[i] = param.Type.String()
		}
	}
	if len(form.TypeParameters)+len(form.TypeBindings) > 0 {
		info.matchTypeParams = map[string]bool{}
		for _, name := range form.TypeParameters {
			info.matchTypeParams[strings.ToLower(name)] = true
		}
		for name := range form.TypeBindings {
			info.matchTypeParams[strings.ToLower(name)] = true
		}
	}
	return info, 0, true
}

// selectOverloadForm picks the form of set whose arguments, bound[i] in form i's parameter order or nil when they do not bind, fit it; a form taking an int as-is wins over one that widens it.
func (vm *VM) selectOverloadForm(set runtime.OverloadedFunction, bound [][]runtime.Value) (int, error) {
	fit := func(widen, enclosing bool) []int {
		var fitting []int
		for pos, args := range bound {
			if args == nil {
				continue
			}
			if slices.Contains(args, nil) {
				// A default that is not a constant is worked out by the call itself.
				args = slices.Clone(args)
				for i, arg := range args {
					if arg == nil {
						args[i] = runtime.PendingDefault{}
					}
				}
			}
			info, offset, canonical := vm.overloadMatchInfo(set, pos)
			var bindings map[string]string
			if enclosing {
				bindings = set.Overloads[pos].TypeBindings
			}
			fits := func() bool { return vm.runtimeArgumentsFit(info, args, offset, bindings, widen) }
			if (canonical && vm.matchCanonical(fits)) || (!canonical && fits()) {
				fitting = append(fitting, pos)
			}
		}
		return fitting
	}
	returns := vm.formReturns(set)
	for _, pass := range runtime.OverloadPasses {
		if returns == nil && pass.Fit != runtime.ReturnExact {
			continue
		}
		widen := pass.Widen
		returning := func(fitting []int) []int {
			return slices.DeleteFunc(fitting, func(pos int) bool { return returns != nil && returns[pos] < pass.Fit })
		}
		fitting := returning(fit(widen, false))
		// The enclosing function's type arguments only settle a tie, so a lone form still reports its own mismatch.
		if len(fitting) > 1 {
			if settled := returning(fit(widen, true)); len(settled) > 0 {
				fitting = settled
			}
		}
		if len(fitting) == 1 {
			return fitting[0], nil
		}
		if len(fitting) > 1 {
			if pick := vm.closestForm(set, fitting); pick >= 0 {
				return pick, nil
			}
			return -1, fmt.Errorf("ambiguous overload for %s", argbinding.DisplayName(set.Name))
		}
	}
	return -1, fmt.Errorf("no matching overload for %s", argbinding.DisplayName(set.Name))
}

// formReturns is how the return type of each form of set fits what the call expects; nil without an expected type.
func (vm *VM) formReturns(set runtime.OverloadedFunction) []runtime.ReturnFit {
	site := vm.pendingReturn
	expected := site.expected()
	if expected == nil {
		return nil
	}
	fits := make([]runtime.ReturnFit, len(set.Overloads))
	for pos, form := range set.Overloads {
		fits[pos] = runtime.FitCall(expected, form.ReturnType, functionTypeParams(form), form.Async, canonicalReturns{returnScopes{site: site.vm, home: vm}})
	}
	return fits
}

// closestForm is the one of the tied forms of set whose return type is closest to what the call expects, or -1.
func (vm *VM) closestForm(set runtime.OverloadedFunction, tied []int) int {
	site := vm.pendingReturn
	expected := site.expected()
	if expected == nil {
		return -1
	}
	pick := runtime.ClosestReturn(len(tied), func(i int) runtime.ReturnRank {
		form := set.Overloads[tied[i]]
		return runtime.RankReturn(expected, form.ReturnType, functionTypeParams(form), form.Async, canonicalReturns{returnScopes{site: site.vm, home: vm}})
	})
	if pick < 0 {
		return -1
	}
	return tied[pick]
}

func functionTypeParams(form runtime.Function) map[string]bool {
	params := map[string]bool{}
	for _, name := range form.TypeParameters {
		params[strings.ToLower(name)] = true
	}
	for name := range form.TypeBindings {
		params[strings.ToLower(name)] = true
	}
	return params
}

func bindEveryForm(set runtime.OverloadedFunction, args []runtime.Value, names []string) [][]runtime.Value {
	bound := make([][]runtime.Value, len(set.Overloads))
	for pos := range set.Overloads {
		if candidate, err := bindBoundArguments(set, pos, args, names); err == nil {
			if candidate == nil {
				candidate = []runtime.Value{}
			}
			bound[pos] = candidate
		}
	}
	return bound
}

func (vm *VM) selectBoundNamed(instruction Instruction, set runtime.OverloadedFunction, args []runtime.Value, names []string) (runtime.Value, []runtime.Value, error) {
	if len(set.Callables) == 1 {
		ordered, err := bindBoundArguments(set, 0, args, names)
		return set, ordered, err
	}
	bound := bindEveryForm(set, args, names)
	pos, err := vm.selectOverloadForm(set, bound)
	if err != nil {
		return nil, nil, err
	}
	var signatures []runtime.Value
	if pos < len(set.Signatures) {
		signatures = []runtime.Value{set.Signatures[pos]}
	}
	return runtime.OverloadedFunction{Signatures: signatures, Name: set.Name, Module: set.Module, Indices: []int64{set.Indices[pos]}, Overloads: []runtime.Function{set.Overloads[pos]}, Callables: []runtime.Value{set.Callables[pos]}, Defaults: [][]runtime.Value{set.Defaults[pos]}, TypeArguments: set.TypeArguments}, bound[pos], nil
}

// startsTaskAtHome reports whether calling form pos of set starts its task in the module that declares it, so this VM must not start one around it.
func (vm *VM) startsTaskAtHome(set runtime.OverloadedFunction, pos int) bool {
	closure, ok := set.Callables[pos].(runtime.BytecodeClosure)
	decorated := pos < len(set.Signatures) && set.Signatures[pos] != nil
	return ok && !decorated && closure.Module != vm.moduleName && vm.asyncIn(closure.Module, closure.FunctionIndex)
}

// boundMismatchMessage is argumentMismatchMessage for form pos of set, whose types another module reads by their full names.
func (vm *VM) boundMismatchMessage(set runtime.OverloadedFunction, pos int, info *FunctionInfo, args []runtime.Value, offset int) string {
	bindings := set.Overloads[pos].TypeBindings
	if set.Module == vm.moduleName {
		return vm.argumentMismatchMessage(info, args, offset, bindings)
	}
	params := set.Overloads[pos].Parameters
	info.ParamTypes, info.paramTypeSpecs = slices.Clone(info.ParamTypes), nil
	for i := range params {
		if params[i].Type != nil {
			info.ParamTypes[offset+i] = params[i].Type.String()
		}
	}
	message := ""
	vm.matchCanonical(func() bool {
		message = vm.argumentMismatchMessage(info, args, offset, bindings)
		return message == ""
	})
	return message
}
