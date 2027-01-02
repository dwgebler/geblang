package bytecode

import (
	"geblang/internal/runtime"
	"slices"
)

// compiledFamily is the VMs of the modules whose compiled code runs on one goroutine, one for each module. Root keeps its workers for its next run.
type compiledFamily struct {
	root    *VM
	members []familyMember
}

type familyMember struct {
	module string
	vm     *VM
	host   ModuleLeaseHost // nil for a VM that was running before
	active int
	ready  bool // false for a worker kept from an earlier run
}

// currentFamily returns the family of the calls that led to vm on this goroutine, or a new one.
func (vm *VM) currentFamily() *compiledFamily {
	native := vm.nativeState()
	if native.family != nil {
		return native.family
	}
	for c := callChainFrom(vm); c.at != nil; c.next() {
		if c.at.native != nil && c.at.native.family != nil {
			native.family = c.at.native.family
			break
		}
	}
	if native.family == nil {
		native.family, native.kept = native.kept, nil
	}
	if native.family == nil {
		native.family = &compiledFamily{root: vm, members: make([]familyMember, 0, 64)}
	}
	if family := native.family; family.find(vm.moduleName) == nil {
		family.add(familyMember{module: vm.moduleName, vm: vm, active: 1, ready: true})
	}
	return native.family
}

// add returns nil when the family is full. A module keeps its place, which call sites remember.
func (f *compiledFamily) add(member familyMember) *familyMember {
	for i := range f.members {
		if f.members[i].vm == nil && f.members[i].module == member.module {
			f.members[i] = member
			return &f.members[i]
		}
	}
	if len(f.members) == cap(f.members) {
		return nil
	}
	f.members = append(f.members, member)
	return &f.members[len(f.members)-1]
}

// release gives kept workers back to their modules.
func (f *compiledFamily) release() {
	for i := range f.members {
		if member := &f.members[i]; member.host != nil {
			member.host.ReleaseLease(member.vm, nil)
		}
	}
	f.members = nil
}

func (f *compiledFamily) keptWorker(module string) *familyMember {
	for i := range f.members {
		if member := &f.members[i]; !member.ready && member.vm != nil && member.module == module {
			return member
		}
	}
	return nil
}

func (f *compiledFamily) find(module string) *familyMember {
	for i := range f.members {
		if member := &f.members[i]; member.ready && member.module == module {
			return member
		}
	}
	return nil
}

// member returns this goroutine's VM for module, or nil when calls into it need the general path.
func (vm *VM) member(module string) *familyMember {
	family := vm.currentFamily()
	if member := family.find(module); member != nil {
		return member
	}
	return vm.newMember(family, module)
}

func (vm *VM) newMember(family *compiledFamily, module string) *familyMember {
	if vm.isolationScope != nil || runtime.MethodPatchesActive() {
		return nil
	}
	if holder, _, found := vm.moduleHolder(module); found {
		if holder == nil {
			return nil
		}
		if holder.nativeState().family == nil {
			holder.native.family = family
		}
		return family.add(familyMember{module: module, vm: holder, active: 1, ready: true})
	}
	if kept := family.keptWorker(module); kept != nil {
		if !kept.host.RenewLease(kept.vm, vm) {
			return nil
		}
		kept.ready = true
		vm.adoptWorker(family, kept.vm)
		return kept
	}
	if len(family.members) == cap(family.members) {
		return nil
	}
	leaser, ok := vm.moduleLoader.(moduleLeaser)
	if !ok {
		return nil
	}
	worker, host, ok := leaser.LeaseModuleWorker(module, vm)
	if !ok {
		return nil
	}
	vm.adoptWorker(family, worker)
	return family.add(familyMember{module: module, vm: worker, host: host, ready: true})
}

func (vm *VM) adoptWorker(family *compiledFamily, worker *VM) {
	native := worker.nativeState()
	native.family = family
	if native.kept != nil {
		native.kept.release()
		native.kept = nil
	}
	if vm.statefulNative != nil {
		worker.statefulNative = vm.statefulNative
	}
}

// endFamilyStep leaves the family at the end of a generator's step, since another goroutine may take the next one.
func (vm *VM) endFamilyStep() {
	if vm.native != nil && vm.native.family != nil {
		vm.leaveFamily()
	}
}

// leaveFamily ends the family's work when the run that started it ends.
func (vm *VM) leaveFamily() {
	family := vm.native.family
	if family.root != vm {
		for i := range family.members {
			if family.members[i].vm == vm {
				if family.members[i].host != nil {
					return
				}
				family.members[i].vm, family.members[i].ready = nil, false
			}
		}
		vm.native.family = nil
		return
	}
	for i := range family.members {
		member := &family.members[i]
		if !member.ready {
			continue
		}
		member.vm.nativeState().family = nil
		member.ready = false
		// A worker still active was left by a panic.
		if member.host == nil || member.active != 0 || !member.host.KeepLease(member.vm) {
			*member = familyMember{module: member.module}
		}
	}
	vm.native.kept = family
}

// callMember runs entry on member's VM for this one.
func (vm *VM) callMember(member *familyMember, entry CompiledEntry, index int64, d int, args []runtime.VMValue) (runtime.VMValue, bool) {
	if d <= 0 {
		return runtime.VMValueNull, false
	}
	// Code reached through entry makes its arguments escape, so args itself would cost an allocation for each call.
	native := vm.nativeState()
	base := len(native.passed)
	native.passed = append(native.passed, args...)
	result, ok := vm.enterMember(member, entry, index, d, slices.Clip(native.passed[base:]))
	clear(native.passed[base:])
	native.passed = native.passed[:base]
	return result, ok
}

func (vm *VM) enterMember(member *familyMember, entry CompiledEntry, index int64, d int, args []runtime.VMValue) (runtime.VMValue, bool) {
	worker := member.vm
	if fn := &worker.curMod.Chunk.Functions[index]; len(args) < len(fn.ParamSlots) {
		var ok bool
		if args, ok = worker.withDefaults(fn, args); !ok {
			return runtime.VMValueNull, false
		}
	}
	if worker == vm {
		return entry(vm, d-1, args)
	}
	result, ok := vm.callWorker(member, entry, d, args)
	if !ok && vm.native.err != nil {
		vm.native.err = vm.joinCaller(vm.native.err)
	}
	return result, ok
}

// callWorker is callMember for another module's VM.
func (vm *VM) callWorker(member *familyMember, entry CompiledEntry, d int, args []runtime.VMValue) (runtime.VMValue, bool) {
	worker := member.vm
	nested, running := member.active > 0, worker.inDispatchLoop
	if nested {
		worker.IncReentryDepth(vm)
	} else {
		worker.linkBorrowed(vm)
		worker.setTraceHost(vm)
		worker.reentryActive = true
		member.host.BeginLeasedCall(worker)
	}
	member.active++
	worker.inDispatchLoop = true
	result, ok := entry(worker, d-1, args)
	worker.inDispatchLoop = running
	member.active--
	if !ok {
		from, to := worker.native, vm.native
		to.err, to.odd, to.oddValue = from.err, from.odd, from.oddValue
		from.err, from.odd, from.oddValue = nil, false, runtime.VMValueNull
	}
	if nested {
		worker.DecReentryDepth()
	} else {
		worker.restoreTraceHost(nil, 0, false)
		if worker.Recyclable() && worker.leaseIdle() {
			if worker.bridgeActive.Load() {
				worker.EndActivation()
				worker.bridgeActive.Store(false)
			}
			member.host.EndLeasedCall(worker)
			worker.finishLeasedCall()
		} else {
			// A callback that outlives the call keeps this worker.
			worker.native.family = nil
			member.host.ReleaseLease(worker, nil)
			*member = familyMember{module: member.module}
		}
	}
	if result.Kind == runtime.VMKindBoxed {
		switch result.Boxed.(type) {
		case runtime.Function:
			result = runtime.VMValueOfResult(vm.OwnBridgedValue(result.Boxed))
		}
	}
	return result, ok
}

// withDefaults adds the literal defaults of the parameters that args leaves out.
func (vm *VM) withDefaults(fn *FunctionInfo, args []runtime.VMValue) ([]runtime.VMValue, bool) {
	all := append(make([]runtime.VMValue, 0, len(fn.ParamSlots)), args...)
	for i := len(args); i < len(fn.ParamSlots); i++ {
		if i >= len(fn.DefaultConstants) || fn.DefaultConstants[i] < 0 {
			return nil, false
		}
		all = append(all, runtime.VMValueOfResult(cloneContainerDefault(vm.constantValue(fn.DefaultConstants[i]))))
	}
	return all, true
}

// CompiledInvokableExport reports whether the export that the instruction at ip names can be called, or value is not a module.
func (vm *VM) CompiledInvokableExport(number, ip int, value runtime.VMValue) bool {
	module, ok := value.Boxed.(*runtime.Module)
	if !ok || value.Kind != runtime.VMKindBoxed {
		return true
	}
	site := vm.site(number)
	if known := site.last.Load(); known != nil && known.module == module && known.linked {
		return true
	}
	name := vm.constantValue(vm.curMod.Chunk.at(ip).Operands[0]).(runtime.String)
	export, ok := vm.moduleExport(module, name.Value)
	if ok {
		switch export.(type) {
		case runtime.BytecodeFunction, runtime.OverloadedFunction, runtime.BytecodeClass, *runtime.Class:
		default:
			return vm.isCallableValue(export)
		}
	}
	_, variable := module.Vars[name.Value]
	if !variable {
		site.keep(&linkedCall{module: module, linked: true})
	}
	return true
}

func plainFunctionValue(f *runtime.BytecodeFunction) bool {
	return !f.Raw && !f.ParameterOnly && !f.Async && len(f.TypeBindings) == 0 && f.ReceiverClass == ""
}

// CompiledImported calls a function of an imported module.
func (vm *VM) CompiledImported(number, ip, d int, literals bool, callee runtime.VMValue, args ...runtime.VMValue) (runtime.VMValue, bool) {
	if callee.Kind != runtime.VMKindBoxed {
		return runtime.VMValueNull, false
	}
	module, ok := callee.Boxed.(*runtime.Module)
	if !ok {
		return runtime.VMValueNull, false
	}
	module = module.Program()
	site := vm.site(number)
	known := site.last.Load()
	if known == nil || known.module != module {
		known = vm.linkImported(module, vm.curMod.Chunk.at(ip).Operands[0])
		site.keep(known)
	}
	if known.overloads != nil {
		return vm.callOverloaded(site, known.overloads, d, literals, args)
	}
	if !known.linked {
		return runtime.VMValueNull, false
	}
	return vm.callReached(site, known.owner, known.index, d, literals, args)
}

func (vm *VM) linkImported(module *runtime.Module, nameIndex int64) *linkedCall {
	known := &linkedCall{module: module}
	if function, ok := vm.linkImportSite(module, nameIndex); ok && plainFunctionValue(&function) {
		known.owner, known.index, known.linked = function.Module, function.Index, true
	} else {
		known.overloads = vm.overloadedExport(module, nameIndex)
	}
	return known
}

// CompiledForeign calls a method that the class of the first operand has from another module.
func (vm *VM) CompiledForeign(number, ip, d int, literals bool, operands ...runtime.VMValue) (runtime.VMValue, bool) {
	if operands[0].Kind != runtime.VMKindBoxed || vm.moduleLoader == nil {
		return runtime.VMValueNull, false
	}
	instance, ok := operands[0].Boxed.(*runtime.Instance)
	if !ok || instance.Class == nil || instance.HasTypeBindings() {
		return runtime.VMValueNull, false
	}
	site := vm.site(number)
	known := site.ofClass(instance.Class)
	if known == nil {
		if known = vm.linkForeign(instance.Class, ip, len(operands)-1); known == nil {
			return runtime.VMValueNull, false
		}
		site.keep(known)
	}
	if !known.linked || literals && !known.literalSafe {
		return runtime.VMValueNull, false
	}
	return vm.callReached(site, known.owner, known.index, d, false, operands)
}

// linkForeign returns nil when nothing can be said about the class for now.
func (vm *VM) linkForeign(class *runtime.Class, ip, argc int) *linkedCall {
	known := &linkedCall{class: class}
	name := vm.constantValue(vm.curMod.Chunk.at(ip).Operands[0]).(runtime.String).Value
	target := leaseSite{defaultFn: -1}
	vm.leaseMethodTarget(&target, class, name)
	if target.module == "" || target.nativeModule || target.label != "" {
		return known
	}
	member := vm.member(target.module)
	if member == nil {
		return nil
	}
	if target.defaultFn >= 0 {
		known.index, known.literalSafe = member.vm.leasedDefaultIndex(target.defaultFn, argc)
	} else {
		known.index, known.literalSafe = member.vm.leasedMethodIndex(target.target, name, argc)
	}
	known.owner, known.linked = target.module, known.index >= 0
	return known
}

// CompiledInvoke calls a function value; literals tells that some arguments are integer literals.
func (vm *VM) CompiledInvoke(number, ip, d int, literals bool, callee runtime.VMValue, args ...runtime.VMValue) (runtime.VMValue, bool) {
	if callee.Kind != runtime.VMKindBoxed {
		return runtime.VMValueNull, false
	}
	switch target := callee.Boxed.(type) {
	case runtime.BytecodeClosure:
		return vm.invokeClosure(number, d, literals, &target, args)
	case runtime.BytecodeFunction:
		return vm.invokeFunction(number, d, literals, &target, args)
	case runtime.Function:
		return vm.invokeBridge(number, ip, d, literals, callee.Boxed, args)
	}
	return runtime.VMValueNull, false
}

func (vm *VM) invokeFunction(number, d int, literals bool, target *runtime.BytecodeFunction, args []runtime.VMValue) (runtime.VMValue, bool) {
	if !plainFunctionValue(target) {
		return runtime.VMValueNull, false
	}
	return vm.callReached(vm.site(number), target.Module, target.Index, d, literals, args)
}

func (vm *VM) invokeClosure(number, d int, literals bool, target *runtime.BytecodeClosure, args []runtime.VMValue) (runtime.VMValue, bool) {
	if len(target.TypeBindings) > 0 || target.FunctionIndex < 0 {
		return runtime.VMValueNull, false
	}
	site := vm.site(number)
	member, entry, safe := vm.reach(site, target.Module, target.FunctionIndex)
	if entry == nil || literals && !safe {
		return runtime.VMValueNull, false
	}
	// A closure with a name of its own needs a frame that shows it.
	if fn := &member.vm.curMod.Chunk.Functions[target.FunctionIndex]; len(target.Upvalues) != int(fn.UpvalueCount) || target.Name != fn.Name {
		return runtime.VMValueNull, false
	}
	var few [8]runtime.VMValue
	all := few[:0]
	for _, upvalue := range target.Upvalues {
		all = append(all, runtime.VMValueOfResult(upvalue))
	}
	return vm.callMember(member, entry, target.FunctionIndex, d, append(all, args...))
}

func (vm *VM) invokeBridge(number, ip, d int, literals bool, callee runtime.Value, args []runtime.VMValue) (runtime.VMValue, bool) {
	function := callee.(runtime.Function)
	if origin := function.BridgeOrigin; origin != nil && !function.BridgeIsolated && !function.RequestOwned {
		switch target := origin.(type) {
		case runtime.BytecodeClosure:
			return vm.invokeClosure(number, d, literals, &target, args)
		case runtime.BytecodeFunction:
			return vm.invokeFunction(number, d, literals, &target, args)
		}
	}
	target := function.MethodTarget
	if target == nil || target.Instance == nil || target.Instance.HasTypeBindings() || target.Index < 0 || function.RequestOwned {
		return runtime.VMValueNull, false
	}
	return vm.callReached(vm.site(number), target.Module, target.Index, d, literals, append([]runtime.VMValue{runtime.VMValueOfResult(target.Instance)}, args...))
}
