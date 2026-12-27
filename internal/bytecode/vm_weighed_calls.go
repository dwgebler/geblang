package bytecode

import (
	"slices"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// overloadRef is one overload in the module that declares it.
type overloadRef struct {
	module string
	index  int64
	offset int
}

// weighedSite is what a call site that expects a type knows about the overloads of the callee it last saw.
type weighedSite struct {
	// seen is the class or index list of the last callee, which tells a repeated one without comparing callee and indices.
	seen    any
	method  string
	callee  memberKey
	indices []int64
	// lesser lists the overloads whose return type fits worse than the best one; the choice depends on it only when one of them takes the arguments.
	lesser []overloadRef
	misfit bool
	// settled is the class of the last object called here when return types cannot matter for it.
	settled *runtime.Class
}

// weighedCallee identifies a function value, an imported function or an object with __invoke, whose overloads are weighed by return type as those of a named function are.
func weighedCallee(receiver runtime.Value, name string) (key memberKey, indices []int64, ok bool) {
	switch r := receiver.(type) {
	case *runtime.Module:
		if native.IsNativeModule(r.Canonical) {
			return key, nil, false
		}
		exported, _ := r.ExportedValue(name)
		if set, isSet := exported.(runtime.OverloadedFunction); isSet {
			return weighedCallee(set, "__invoke")
		}
	case runtime.OverloadedFunction:
		if name == "__invoke" && !r.DirectCall && len(r.Indices) > 1 && len(r.Callables) == 0 {
			return memberKey{module: r.Module}, r.Indices, true
		}
	case runtime.Function:
		if name != "__invoke" || r.OverloadOwner == nil {
			return key, nil, false
		}
		switch owner := r.OverloadOwner.(type) {
		case *runtime.Instance:
			if owner.Class != nil {
				return memberKey{module: owner.Class.Module, class: owner.Class.Name, name: r.Name}, nil, true
			}
		case runtime.BytecodeClass:
			return memberKey{module: owner.Module, class: owner.Name, name: r.Name, static: true}, nil, true
		}
	case *runtime.Instance:
		if name == "__invoke" && r.Class != nil && !native.IsNativeModule(r.Class.Module) {
			return memberKey{module: r.Class.Module, class: r.Class.Name, name: name}, nil, true
		}
	case runtime.DecoratorTarget:
		if r.Callable != nil {
			return weighedCallee(r.Callable, name)
		}
	}
	return key, nil, false
}

// calleeIdentity is a pointer that two callees share only when they have the same overloads of method; nil when there is none.
func calleeIdentity(receiver runtime.Value, name string) (seen any, method string) {
	switch r := receiver.(type) {
	case *runtime.Instance:
		return r.Class, name
	case runtime.Function:
		if owner, ok := r.OverloadOwner.(*runtime.Instance); ok {
			return owner.Class, r.Name
		}
	case runtime.OverloadedFunction:
		if len(r.Indices) > 0 {
			return &r.Indices[0], name
		}
	}
	return nil, ""
}

// weighedSiteFor is what this call site knows about receiver's overloads; nil when their return types cannot matter.
func (vm *VM) weighedSiteFor(instruction Instruction, receiver runtime.Value, name string) *weighedSite {
	id := instruction.Operands[0]
	seen, method := calleeIdentity(receiver, name)
	if int(id) < len(vm.weighedSites) {
		if site := vm.weighedSites[id]; site != nil && seen != nil && site.seen == seen && site.method == method {
			return site.decisive()
		}
	}
	key, indices, ok := weighedCallee(receiver, name)
	if !ok {
		return nil
	}
	if vm.weighedSites == nil {
		vm.weighedSites = make([]*weighedSite, vm.constantsLen())
	}
	site := vm.weighedSites[id]
	if site == nil || site.callee != key || !slices.Equal(site.indices, indices) {
		site = vm.weighSite(instruction, receiver, name)
		site.callee, site.indices = key, indices
		vm.weighedSites[id] = site
	}
	site.seen, site.method = seen, method
	site.settled = nil
	if instance, isObject := receiver.(*runtime.Instance); isObject && site.decisive() == nil {
		site.settled = instance.Class
	}
	return site.decisive()
}

func (site *weighedSite) decisive() *weighedSite {
	if site.misfit || len(site.lesser) > 0 {
		return site
	}
	return nil
}

// returnDecides reports whether the return types can change which overload the arguments choose.
func (vm *VM) returnDecides(site *weighedSite, args []runtime.Value, names []string, fromSpread []bool) bool {
	if site.misfit {
		return true
	}
	for _, overload := range site.lesser {
		accepts := false
		if overload.module == vm.moduleName {
			accepts = vm.overloadAccepts(overload.index, overload.offset, args, names, fromSpread, nil, true)
		} else {
			accepts = vm.foreignAccepts(overload, args, names, fromSpread)
		}
		if accepts {
			return true
		}
	}
	return false
}

func (vm *VM) foreignAccepts(overload overloadRef, args []runtime.Value, names []string, fromSpread []bool) (accepts bool) {
	vm.onModuleVM(overload.module, func(home *VM) {
		accepts = home.overloadAccepts(overload.index, overload.offset, args, names, fromSpread, nil, true)
	})
	return accepts
}

func (vm *VM) weighSite(instruction Instruction, receiver runtime.Value, name string) *weighedSite {
	call := newOverloadSearch(name, nil, nil, nil, nil)
	call.site = vm.returnSiteOf(instruction)
	site := &weighedSite{}
	if target, ok := receiver.(runtime.DecoratorTarget); ok {
		receiver = target.Callable
	}
	if _, known := vm.collectForms(receiver, call); !known || len(call.forms) < 2 {
		return site
	}
	best := slices.MinFunc(call.forms, func(a, b overloadForm) int { return int(a.rank.Fit) - int(b.rank.Fit) }).rank.Fit
	site.misfit = best == runtime.ReturnMisfit
	for _, form := range call.forms {
		if form.rank.Fit != best {
			site.lesser = append(site.lesser, form.declared)
		}
	}
	return site
}

// callWeighingReturn runs a call that expects a type when the return types decide between the callee's overloads.
func (vm *VM) callWeighingReturn(instruction Instruction, ip int, receiver runtime.Value, name string, args []runtime.Value, names []string, fromSpread, literals []bool) (next int, err error, handled bool) {
	site := vm.weighedSiteFor(instruction, receiver, name)
	if site == nil || !vm.returnDecides(site, args, names, fromSpread) {
		return 0, nil, false
	}
	call := newOverloadSearch(name, args, names, fromSpread, vm.pendingCallTypeArgs)
	call.literals = literals
	return vm.runWeighed(instruction, ip, receiver, len(vm.stack), call)
}

// callPositionalWeighingReturn is callWeighingReturn for a call whose receiver and arguments are on the stack.
func (vm *VM) callPositionalWeighingReturn(instruction Instruction, ip int, name string, argc int, types []string, literals []bool) (next int, err error, handled bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	receiver := vm.stack[base].Boxed
	if instance, isObject := receiver.(*runtime.Instance); isObject {
		if name != "__invoke" {
			return 0, nil, false
		}
		if id := int(instruction.Operands[0]); id < len(vm.weighedSites) && vm.weighedSites[id] != nil && vm.weighedSites[id].settled == instance.Class {
			return 0, nil, false
		}
	} else if _, module := receiver.(*runtime.Module); !module && name != "__invoke" {
		return 0, nil, false
	}
	set, isSet := receiver.(runtime.OverloadedFunction)
	site := vm.weighedSiteFor(instruction, receiver, name)
	direct := isSet && set.Module == vm.moduleName && !set.DirectCall && len(set.Indices) > 1 && len(set.Callables) == 0 && len(set.TypeArguments)+len(types) == 0 && name == "__invoke"
	if site == nil && !direct {
		return 0, nil, false
	}
	args := make([]runtime.Value, argc)
	for i := range args {
		args[i] = vm.stack[base+1+i].ToValue()
	}
	if site != nil && vm.returnDecides(site, args, nil, nil) {
		call := newOverloadSearch(name, args, make([]string, argc), nil, types)
		call.literals = literals
		return vm.runWeighed(instruction, ip, receiver, base, call)
	}
	if !direct {
		return 0, nil, false
	}
	vm.truncateStack(base)
	vm.pendingReturn = vm.returnSiteOf(instruction)
	if literals != nil {
		vm.pendingLiteralArgs = literals
		vm.applyPendingLiterals(set.Name, set.Indices, args, 0, nil)
	}
	result, err := vm.CallOverloadedFast(set.Indices, set.Name, args, vm)
	vm.pendingReturn = returnSite{}
	if err != nil {
		next, err = vm.propagateModuleError(instruction, ip, err)
		return next, err, true
	}
	vm.push(result)
	return ip, nil, true
}

// runWeighed searches the overloads of receiver as those of a named function and runs the choice with the stack cut to base.
func (vm *VM) runWeighed(instruction Instruction, ip int, receiver runtime.Value, base int, call *overloadSearch) (next int, err error, handled bool) {
	if target, ok := receiver.(runtime.DecoratorTarget); ok {
		receiver = target.Callable
	}
	call.function = true
	if _, err := vm.searchOverloads(instruction, receiver, call); err != nil {
		return 0, err, true
	}
	if call.chosen == nil {
		return 0, nil, false
	}
	vm.truncateStack(base)
	return vm.runSearched(instruction, ip, call)
}
