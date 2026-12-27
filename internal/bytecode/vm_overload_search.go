package bytecode

import (
	"slices"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// overloadSearch is a call with a dict spread or written type arguments and the overloads, in any module, that it can reach.
type overloadSearch struct {
	name       string
	args       []runtime.Value
	names      []string
	fromSpread []bool
	types      []string
	caller     *VM
	receiver   *runtime.Instance
	site       returnSite
	overridden map[string]bool
	forms      []overloadForm
	label      string
	literals   []bool
	// function marks a call through a function value, which weighs return types as a function's overloads do.
	function bool
	// chosen is the overload to run as a callable value; nil leaves an ordinary call with the names that are left.
	chosen runtime.Value
	// settled is the overload that the search settled on; nil when it reported an error.
	settled *overloadRef
}

// overloadForm is the call as one overload sees it, without the spread names that the overload does not declare.
type overloadForm struct {
	args     []runtime.Value
	names    []string
	fits     bool
	exact    bool
	derived  int
	rank     runtime.ReturnRank
	value    func() runtime.Value
	declared overloadRef
	// converted is args with the integer literals that this overload takes as float or decimal; nil when that does not make the call fit.
	converted   []runtime.Value
	conversions int
	// typed is set when the arguments suit the written type arguments without widening.
	typed bool
	// refusal is why the written type arguments do not take the arguments.
	refusal string
}

func newOverloadSearch(name string, args []runtime.Value, names []string, fromSpread []bool, types []string) *overloadSearch {
	return &overloadSearch{name: name, args: args, names: names, fromSpread: fromSpread, types: types, overridden: map[string]bool{}}
}

// callWithWrittenTypes runs a call that has written type arguments; handled is false when only the ordinary dispatch knows the callee.
func (vm *VM) callWithWrittenTypes(instruction Instruction, ip int, receiver runtime.Value, name string, args []runtime.Value, names, types []string, literals []bool) (next int, err error, handled bool) {
	if len(types) == 0 {
		return 0, nil, false
	}
	switch receiver.(type) {
	case runtime.EnumVariant:
		return 0, nil, false
	case runtime.BytecodeClass:
		if name == "__invoke" {
			return 0, nil, false
		}
	}
	if vm.oneModuleOverloads(receiver, name) {
		return 0, nil, false
	}
	if names == nil {
		names = make([]string, len(args))
	}
	call := newOverloadSearch(name, args, names, nil, types)
	call.literals = literals
	if _, err := vm.searchOverloads(instruction, receiver, call); err != nil {
		return 0, err, true
	}
	return vm.runSearched(instruction, ip, call)
}

// memberKey names a class member for the cache of oneModuleOverloads.
type memberKey struct {
	module, class, name string
	static              bool
}

// oneModuleOverloads reports whether one module declares every overload that receiver.name can reach, so that the ordinary dispatch chooses there.
func (vm *VM) oneModuleOverloads(receiver runtime.Value, name string) bool {
	var key memberKey
	switch r := receiver.(type) {
	case *runtime.Instance:
		if r.Class == nil {
			return false
		}
		key = memberKey{module: r.Class.Module, class: r.Class.Name, name: name}
	case runtime.BytecodeClass:
		key = memberKey{module: r.Module, class: r.Name, name: name, static: true}
	case runtime.OverloadedFunction, *runtime.Module:
		return true
	default:
		return false
	}
	return vm.declaredInOneModule(key)
}

// parentOverloadsInOneModule is oneModuleOverloads for a parent.name() call written in classInfo.
func (vm *VM) parentOverloadsInOneModule(classInfo *ClassInfo, name string) bool {
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.declaredInOneModule(memberKey{module: vm.moduleName, class: vm.curMod.Chunk.Classes[classInfo.ParentIndex].Name, name: name})
	}
	module, class, ok := vm.crossModuleBoundary(classInfo)
	return ok && vm.declaredInOneModule(memberKey{module: module, class: class, name: name})
}

func (vm *VM) declaredInOneModule(key memberKey) bool {
	one, cached := vm.memberModules[key]
	if !cached {
		declared := 0
		vm.onModuleVM(key.module, func(home *VM) { declared = home.declaringModules(key.class, key.name, key.static) })
		one = declared == 1
		if vm.memberModules == nil {
			vm.memberModules = map[memberKey]bool{}
		}
		vm.memberModules[key] = one
	}
	return one
}

// declaringModules counts the modules in which className or an ancestor declares name.
func (vm *VM) declaringModules(className, name string, static bool) int {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return 0
	}
	lookup, count := vm.lookupMethodShared, 0
	if static {
		lookup = vm.lookupStaticMethod
	}
	if _, found := lookup(classInfo, name); found {
		count = 1
	}
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { count += home.declaringModules(parent.Name, name, static) })
	return count
}

// runSearched calls the overload that a search chose.
func (vm *VM) runSearched(instruction Instruction, ip int, call *overloadSearch) (next int, err error, handled bool) {
	if call.chosen == nil {
		return 0, nil, false
	}
	if !native.HasNames(call.names) {
		vm.pendingLiteralArgs, vm.literalHandoff, vm.pendingCallTypeArgs = nil, nil, nil
		result, err := vm.callCallable(vm.bindCallableTypeArgs(call.chosen, call.types), call.args)
		if err != nil {
			next, err = vm.propagateModuleError(instruction, ip, err)
			return next, err, true
		}
		vm.push(result)
		return ip, nil, true
	}
	vm.pendingLiteralArgs, vm.literalHandoff, vm.pendingCallTypeArgs = nil, nil, call.types
	next, err = vm.dispatchNamedCall(instruction, ip, call.chosen, "__invoke", call.args, call.names)
	return next, err, true
}

// searchOverloads chooses the overload for a call and drops the spread names it does not declare; handled is false for a receiver whose overloads are not known here.
func (vm *VM) searchOverloads(instruction Instruction, receiver runtime.Value, call *overloadSearch) (handled bool, err error) {
	call.site = vm.returnSiteOf(instruction)
	label, known := vm.collectForms(receiver, call)
	if !known {
		return false, nil
	}
	return true, vm.settleSearch(instruction, label, call)
}

// collectForms adds the overloads that a call on receiver can reach; known is false when it has none, or a receiver whose overloads are not known here.
func (vm *VM) collectForms(receiver runtime.Value, call *overloadSearch) (label overloadName, known bool) {
	call.caller = vm
	label = overloadName{method: call.name, kind: overloadReceiver}
	switch r := receiver.(type) {
	case *runtime.Instance:
		if r.Class == nil {
			return label, false
		}
		label.class, call.receiver = r.Class.Name, r
		vm.onModuleVM(r.Class.Module, func(home *VM) { home.addMethodForms(r.Class.Name, call, 0) })
	case runtime.BytecodeClass:
		label.class = r.Name
		vm.onModuleVM(r.Module, func(home *VM) {
			if call.name == "__invoke" {
				call.types = nil
				label = plainOverload(r.Name)
				home.addConstructorForms(r.Name, call)
				return
			}
			home.addStaticForms(r.Name, call, 0)
		})
	case runtime.Function:
		if r.OverloadOwner == nil || call.name != "__invoke" {
			return label, false
		}
		call.name, call.function = r.Name, true
		return vm.collectForms(r.OverloadOwner, call)
	case runtime.OverloadedFunction:
		if len(r.Indices) == 0 || len(r.Callables) > 0 || r.DirectCall || call.name != "__invoke" {
			return label, false
		}
		if len(call.types) == 0 {
			call.types = r.TypeArguments
		}
		call.function, label = true, plainOverload(r.Name)
		vm.onModuleVM(r.Module, func(home *VM) {
			home.addForms(r.Indices, 0, call, 0, func(index int64) func() runtime.Value {
				function := &home.curMod.Chunk.Functions[index]
				value := runtime.BytecodeFunction{Module: r.Module, Index: index, Name: function.Name, TypeParameters: function.TypeParameters, Async: function.Async}
				return func() runtime.Value { return value }
			})
		})
	case *runtime.Module:
		exported, _ := r.ExportedValue(call.name)
		switch exported.(type) {
		case runtime.BytecodeClass, runtime.OverloadedFunction:
		default:
			return label, false
		}
		call.name = "__invoke"
		return vm.collectForms(exported, call)
	case runtime.EnumVariant:
		label.class, call.types = r.Enum.Name, nil
		if method, ok := vm.resolveEnumMethod(r.Enum, strings.ToLower(call.name)); ok {
			vm.onModuleVM(method.module, func(home *VM) {
				home.addForms(method.indices, 1, call, 0, func(index int64) func() runtime.Value {
					return func() runtime.Value {
						return vm.enumMethodValue(r, enumMethod{module: method.module, indices: []int64{index}, label: method.label}, call.name)
					}
				})
			})
		}
	}
	return label, len(call.forms) > 0
}

// searchParentOverloads is searchOverloads for a parent.method() call written in classInfo.
func (vm *VM) searchParentOverloads(instruction Instruction, classInfo *ClassInfo, instance *runtime.Instance, call *overloadSearch) (handled bool, err error) {
	call.caller, call.receiver = vm, instance
	call.site = vm.returnSiteOf(instruction)
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		vm.addMethodForms(vm.curMod.Chunk.Classes[classInfo.ParentIndex].Name, call, 0)
	} else {
		vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) { home.addMethodForms(parent.Name, call, 0) })
	}
	if len(call.forms) == 0 {
		return false, nil
	}
	return true, vm.settleSearch(instruction, overloadName{class: vm.parentLabel(classInfo), method: call.name, kind: overloadReceiver}, call)
}

// settleSearch prefers an overload that takes the arguments unwidened, then one the written type arguments suit, then one that drops fewest names, then the most derived, then the closest return type.
func (vm *VM) settleSearch(instruction Instruction, label overloadName, call *overloadSearch) error {
	forms := call.forms
	typed := len(call.types) > 0
	if len(forms) == 1 && typed && !forms[0].fits && forms[0].refusal != "" {
		return vm.typedFault(instruction, "TypeError", forms[0].refusal)
	}
	if len(forms) == 1 && !(typed && forms[0].fits) {
		call.args, call.names, call.settled = forms[0].args, forms[0].names, &forms[0].declared
		return nil
	}
	forms = bestFittingForms(forms, call.function)
	if typed && slices.ContainsFunc(forms, func(form overloadForm) bool { return form.typed }) {
		forms = slices.DeleteFunc(forms, func(form overloadForm) bool { return !form.typed })
	}
	chosen := closestForm(forms)
	if chosen == nil && !(call.function && len(forms) > 1) {
		chosen = closestForm(fewestLiterals(call.forms))
	}
	switch {
	case chosen == nil && len(forms) == 0:
		return vm.runtimeError(instruction, "no matching overload for %s", vm.overloadNameText(label, nil))
	case chosen == nil:
		return vm.runtimeError(instruction, "ambiguous overload for %s", vm.overloadNameText(label, nil))
	case typed && chosen.refusal != "":
		return vm.typedFault(instruction, "TypeError", chosen.refusal)
	}
	call.args, call.names, call.settled = chosen.args, chosen.names, &chosen.declared
	if chosen.value != nil {
		call.chosen = chosen.value()
	}
	return nil
}

// closestForm is the one of forms that drops fewest names, then is most derived, then has the closest return type; nil when they tie.
func closestForm(forms []overloadForm) *overloadForm {
	if len(forms) == 0 {
		return nil
	}
	forms = highestForms(forms, func(form overloadForm) int { return len(form.args) })
	forms = highestForms(forms, func(form overloadForm) int { return form.derived })
	if len(forms) == 1 {
		return &forms[0]
	}
	if pick := runtime.ClosestReturn(len(forms), func(i int) runtime.ReturnRank { return forms[i].rank }); pick >= 0 {
		return &forms[pick]
	}
	return nil
}

// fewestLiterals lists the forms that take the call with the fewest integer literals converted, with those converted.
func fewestLiterals(forms []overloadForm) []overloadForm {
	var fewest []overloadForm
	for _, form := range forms {
		if form.converted == nil || len(fewest) > 0 && form.conversions > fewest[0].conversions {
			continue
		}
		if len(fewest) > 0 && form.conversions < fewest[0].conversions {
			fewest = nil
		}
		form.args = form.converted
		fewest = append(fewest, form)
	}
	return fewest
}

// bestFittingForms keeps the forms of the first pass that takes any.
func bestFittingForms(forms []overloadForm, function bool) []overloadForm {
	for _, pass := range runtime.OverloadPasses {
		taken := slices.DeleteFunc(slices.Clone(forms), func(form overloadForm) bool {
			return !form.exact && !(pass.Widen && form.fits) || function && form.rank.Fit < pass.Fit
		})
		if len(taken) > 0 {
			return taken
		}
	}
	return nil
}

func highestForms(forms []overloadForm, rank func(overloadForm) int) []overloadForm {
	highest := rank(slices.MaxFunc(forms, func(a, b overloadForm) int { return rank(a) - rank(b) }))
	return slices.DeleteFunc(forms, func(form overloadForm) bool { return rank(form) != highest })
}

// onModuleVM runs a read-only query on this VM or on one of the module that declares the callee.
func (vm *VM) onModuleVM(module string, query func(home *VM)) {
	if module == vm.moduleName || vm.moduleLoader == nil {
		query(vm)
		return
	}
	if runner, ok := vm.moduleLoader.(moduleVMRunner); ok {
		runner.WithModuleVM(module, query)
	}
}

// addMethodForms adds the overloads className's method dispatches over; a module above ranks as less derived.
func (vm *VM) addMethodForms(className string, call *overloadSearch, derived int) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return
	}
	bind := func(module, label string) func(int64) func() runtime.Value {
		return func(index int64) func() runtime.Value {
			return func() runtime.Value {
				return call.caller.bindMethodValueAs(call.receiver, module, index, label, call.name)
			}
		}
	}
	if indices, found := vm.lookupMethodShared(classInfo, call.name); found {
		vm.addForms(indices, 1, call, derived, bind(vm.moduleName, ""))
	} else if fallback, overloads, ok := vm.lookupInterfaceFallbackOverloads(className, strings.ToLower(call.name)); ok {
		if len(overloads) == 0 {
			overloads = []int64{fallback.Index}
		}
		vm.onModuleVM(fallback.Module, func(home *VM) {
			call.label = fallback.ReceiverClass
			home.addForms(overloads, 1, call, derived, bind(fallback.Module, fallback.ReceiverClass))
		})
		return
	}
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) {
		home.addMethodForms(parent.Name, call, derived-len(home.curMod.Chunk.Classes)-1)
	})
}

func (vm *VM) addStaticForms(className string, call *overloadSearch, derived int) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return
	}
	if indices, found := vm.lookupStaticMethod(classInfo, call.name); found {
		vm.addForms(indices, 0, call, derived, func(index int64) func() runtime.Value {
			value := vm.staticMethodValue([]int64{index})
			return func() runtime.Value { return value }
		})
	}
	vm.inParentModule(classInfo, func(home *VM, parent *ClassInfo) {
		home.addStaticForms(parent.Name, call, derived-len(home.curMod.Chunk.Classes)-1)
	})
}

func (vm *VM) addConstructorForms(className string, call *overloadSearch) {
	if classInfo, ok := vm.classInfo(className); ok {
		vm.addForms(classInfo.ConstructorIndices, 1, call, 0, func(int64) func() runtime.Value { return nil })
	}
}

func (vm *VM) addForms(indices []int64, offset int, call *overloadSearch, derived int, value func(index int64) func() runtime.Value) {
	var added []string
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		key := overloadSignatureKey(vm.curMod.Chunk.Functions, index)
		if call.overridden[key] {
			continue
		}
		added = append(added, key)
		function := &vm.curMod.Chunk.Functions[index]
		depth, _ := vm.overloadDepth(index)
		form := overloadForm{declared: overloadRef{module: vm.moduleName, index: index, offset: offset}, derived: derived + depth, rank: vm.returnRank(function, call.site, call.site.expected()), value: value(index)}
		form.args, form.names = dropUnknownSpreadNames(call.args, call.names, call.fromSpread, function.ParamNames[min(offset, len(function.ParamNames)):])
		if ordered, ok := vm.bindSpreadArguments(function, form.args, form.names, offset); ok {
			form.fits = vm.runtimeArgumentsFit(function, ordered, offset, nil, true)
			form.exact = form.fits && vm.runtimeArgumentsFit(function, ordered, offset, nil, false)
			if len(call.types) > 0 {
				form.refusal = vm.writtenRefusal(index, ordered, offset, call.types, call.label)
				form.typed = vm.runtimeArgumentsFit(function, ordered, offset, vm.writtenBindings(function, call.types), false)
			}
		}
		if converted := slices.Clone(form.args); call.fromSpread == nil && slices.Contains(call.literals, true) {
			form.conversions = vm.typeNamedLiteralInfos([]*FunctionInfo{function}, offset, converted, form.names, call.literals, nil)
			if ordered, ok := vm.bindSpreadArguments(function, converted, form.names, offset); ok && form.conversions > 0 && vm.runtimeArgumentsMatchWith(function, ordered, offset, nil) {
				form.converted = converted
			}
		}
		call.forms = append(call.forms, form)
	}
	for _, key := range added {
		call.overridden[key] = true
	}
}

// writtenRefusal is the message for an argument that the parameters, or the written type arguments, refuse; empty when they take them all.
func (vm *VM) writtenRefusal(index int64, args []runtime.Value, offset int, types []string, label string) string {
	function := &vm.curMod.Chunk.Functions[index]
	if label != "" {
		defer vm.LabelFunction(index, label)()
	}
	for _, bindings := range []map[string]string{nil, vm.writtenBindings(function, types)} {
		if !vm.runtimeArgumentsMatchWith(function, args, offset, bindings) {
			return vm.argumentMismatchMessage(function, args, offset, bindings)
		}
	}
	return ""
}
