package bytecode

import (
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/native"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

// maxModuleLeases bounds the workers one calling VM keeps checked out; further modules take the pooled path.
const maxModuleLeases = 8

// ModuleLeaseHost is the loader side of a worker leased to one calling VM.
type ModuleLeaseHost interface {
	// BeginLeasedCall brings the worker's module globals up to date before a call.
	BeginLeasedCall(worker *VM)
	// EndLeasedCall persists the worker's global writes after a call that returned normally.
	EndLeasedCall(worker *VM)
	// ReleaseLease hands the worker back; err is the error of the call that ended the lease, if any.
	ReleaseLease(worker *VM, err error)
	// KeepLease ends the worker's work for its caller but leaves it with the lease, for RenewLease; false when it cannot be used again.
	KeepLease(worker *VM) bool
	// RenewLease gets a kept worker ready for caller, or returns false when caller must not have one.
	RenewLease(worker, caller *VM) bool
}

type moduleLeaser interface {
	LeaseModuleWorker(module string, caller *VM) (*VM, ModuleLeaseHost, bool)
}

// moduleLease is a worker this VM keeps for module until its outermost run ends; only this VM's own dispatch touches it.
type moduleLease struct {
	module string
	worker *VM
	host   ModuleLeaseHost
	native StatefulNativeCaller
	tally  *leaseTally
	// fnIndex caches the last function entered on the worker; fnIndex < 0 means none.
	fnIndex       int64
	fnDirect      bool
	fnLiteralSafe bool
}

// leaseTally counts one module's leases, so a program that is still ending cannot change the count of another.
type leaseTally struct{ live, taken atomic.Int64 }

var leaseTallies sync.Map

func leaseTallyFor(module string) *leaseTally {
	if tally, ok := leaseTallies.Load(module); ok {
		return tally.(*leaseTally)
	}
	tally, _ := leaseTallies.LoadOrStore(module, new(leaseTally))
	return tally.(*leaseTally)
}

func leaseArgNeedsBridge(value runtime.VMValue) bool {
	if value.Kind != runtime.VMKindBoxed {
		return false
	}
	switch value.Boxed.(type) {
	case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction:
		return true
	}
	return false
}

// leasedModuleCall runs a plain imported function on the worker this VM leases for its module, with the arguments taken from the stack; handled is false when the pooled path must run.
func (vm *VM) leasedModuleCall(instruction Instruction, ip int, function *runtime.BytecodeFunction, base, argc int, literals []bool) (int, error, bool) {
	if function.Raw || function.ParameterOnly || function.Async || len(function.TypeBindings) > 0 || function.ReceiverClass != "" {
		return 0, nil, false
	}
	lease := vm.idleLease(function.Module, vm.stack[base+1:base+1+argc])
	if lease == nil {
		return 0, nil, false
	}
	worker := lease.worker
	if lease.fnIndex != function.Index {
		lease.fnIndex = function.Index
		lease.fnDirect, lease.fnLiteralSafe = worker.leasedEntryEligible(function.Index)
	}
	if !lease.fnDirect || (literals != nil && !lease.fnLiteralSafe) {
		return 0, nil, false
	}
	next, err := vm.runOnLease(lease, instruction, ip, &worker.curMod.Chunk.Functions[function.Index], base, base+1, "", "")
	return next, err, true
}

// idleLease returns this VM's idle lease for module when args need no bridge and no VM for module is on the call chain; nil means the pooled path must run.
func (vm *VM) idleLease(module string, args []runtime.VMValue) *moduleLease {
	if !vm.inDispatchLoop || module == "" || module == vm.moduleName || vm.isolationScope != nil || runtime.MethodPatchesActive() {
		return nil
	}
	for i := range args {
		if leaseArgNeedsBridge(args[i]) {
			return nil
		}
	}
	lease := vm.heldLease(module)
	if (lease == nil || vm.MayReach(lease.worker.moduleID)) && vm.OnCallChain(module) {
		return nil
	}
	if lease == nil {
		lease = vm.takeLease(module)
	}
	if lease == nil || lease.worker.reentryActive {
		return nil
	}
	return lease
}

// runOnLease enters function on lease's worker with this VM's stack values from `from` up as its parameters, drops the stack to base, and pushes the result.
func (vm *VM) runOnLease(lease *moduleLease, instruction Instruction, ip int, function *FunctionInfo, base, from int, frameName, label string) (int, error) {
	worker, host := lease.worker, lease.host
	vm.pendingLiteralArgs = nil
	worker.profileParent = vm
	worker.linkBorrowed(vm)
	worker.forwardThis, worker.forwardOwner = vm.forwardThis, vm.forwardOwner
	if vm.statefulNative != nil {
		worker.statefulNative = vm.statefulNative
	} else {
		worker.statefulNative = lease.native
	}
	worker.pendingClassLabel = vm.classLabelHandoff
	vm.classLabelHandoff = ""
	worker.reentryActive = true
	host.BeginLeasedCall(worker)
	var result runtime.VMValue
	var err error
	switch {
	case label != "":
		restore := worker.labelFunctionName(function.Name, label)
		result, err = worker.runLeasedFunction(function, vm, base, from, frameName)
		restore()
	case compiledPrograms != nil:
		result, err = worker.runLeasedCompiled(function, vm, base, from, frameName)
	default:
		result, err = worker.runLeasedFunction(function, vm, base, from, frameName)
	}
	if err != nil || !worker.Recyclable() || !worker.leaseIdle() {
		vm.dropLease(worker, err)
	} else {
		// Only a captured write-back target reads the activation, and capturing marks the bridge active.
		if worker.bridgeActive.Load() {
			worker.EndActivation()
			worker.bridgeActive.Store(false)
		}
		host.EndLeasedCall(worker)
		worker.finishLeasedCall()
	}
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	if result.Kind == runtime.VMKindBoxed {
		result = runtime.VMValueFromValue(vm.OwnBridgedValue(result.Boxed))
	}
	vm.pushVM(result)
	return ip, nil
}

// leasedEntryEligible reports whether index can be entered directly with stack arguments, and whether an int literal argument could never be widened by its parameters.
func (vm *VM) leasedEntryEligible(index int64) (direct, literalSafe bool) {
	if !vm.directEntryEligible(index) {
		return false, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if len(function.TypeParameters) > 0 || len(function.OuterTypeParameters) > 0 {
		return false, false
	}
	if function.Variadic {
		return true, false
	}
	for _, paramType := range function.ParamTypes {
		if !intLiteralNeverWidens(strings.TrimPrefix(vm.expandTypeAliases(paramType), "?"), nil) {
			return true, false
		}
	}
	return true, true
}

// runLeasedCompiled is runLeasedFunction for a program with compiled code.
func (vm *VM) runLeasedCompiled(function *FunctionInfo, caller *VM, base, from int, frameName string) (runtime.VMValue, error) {
	outcome := entryDeclined
	oldDepth := vm.adoptCallDepth(caller)
	var result runtime.VMValue
	if entry := vm.compiledEntry(function); entry != nil && frameName == "" && !profiling.Active.Load() {
		host, line, owned := vm.traceHost, vm.traceHostLine, vm.traceHostOwned
		vm.setTraceHost(caller)
		result, outcome = vm.runEntryForCaller(entry, vm.CompiledCallBudget(), caller.stack[from:])
		vm.restoreTraceHost(host, line, owned)
	}
	vm.restoreCallDepth(oldDepth)
	switch outcome {
	case entryReturned:
		caller.truncateStackRange(base)
		return result, nil
	case entryFailed:
		caller.truncateStackRange(base)
		return result, vm.native.takeError()
	}
	return vm.runLeasedFunction(function, caller, base, from, frameName)
}

// runLeasedFunction enters function with caller's stack values from `from` up, truncates caller's stack to base, then runs it to completion as executeFunctionDirect does; frameName renames the entered frame.
func (vm *VM) runLeasedFunction(function *FunctionInfo, caller *VM, base, from int, frameName string) (runtime.VMValue, error) {
	baseline := len(vm.frames)
	oldEntryIP, oldExitDepth, oldTraceBaseline := vm.runEntryIP, vm.runInlineExitDepth, vm.traceFrameBaseline
	oldTraceHost, oldTraceHostLine, oldTraceHostOwned := vm.traceHost, vm.traceHostLine, vm.traceHostOwned
	vm.traceHostOwned = false
	oldHandlerBaseline, oldDeferBaseline, oldSuppress := vm.runHandlerBaseline, vm.runDeferBaseline, vm.runSuppressCleanup
	entryHandlers, entryDefers := len(vm.exceptionHandlers), len(vm.defers)
	vm.runHandlerBaseline, vm.runDeferBaseline, vm.runSuppressCleanup = entryHandlers, entryDefers, true
	oldDepthBase := vm.adoptCallDepth(caller)
	oldInDispatch := vm.inDispatchLoop
	defer func() {
		vm.leaveDispatch(oldInDispatch)
		vm.restoreCallDepth(oldDepthBase)
		vm.runEntryIP, vm.runInlineExitDepth, vm.traceFrameBaseline = oldEntryIP, oldExitDepth, oldTraceBaseline
		vm.restoreTraceHost(oldTraceHost, oldTraceHostLine, oldTraceHostOwned)
		vm.runHandlerBaseline, vm.runDeferBaseline, vm.runSuppressCleanup = oldHandlerBaseline, oldDeferBaseline, oldSuppress
		vm.dropInlineRunFrames(baseline)
		if len(vm.exceptionHandlers) > entryHandlers {
			vm.exceptionHandlers = vm.exceptionHandlers[:entryHandlers]
		}
		if len(vm.defers) > entryDefers {
			vm.defers = vm.defers[:entryDefers]
		}
	}()
	var nextIP int
	var err error
	entered := false
	nextIP, entered = vm.enterLeanLeased(function, caller.stack[from:])
	if !entered {
		nextIP, err = vm.enterFunctionVMValue(Instruction{}, 0, function, caller.stack[from:], nil, false)
	}
	caller.truncateStackRange(base)
	if err != nil {
		return runtime.VMValueNull, err
	}
	if frameName != "" && len(vm.frames) > baseline {
		vm.frames[baseline].functionName = frameName
	}
	vm.runEntryIP = nextIP + 1
	vm.runInlineExitDepth = baseline
	vm.traceFrameBaseline = baseline
	vm.setTraceHost(caller)
	vm.enterRun()
	vm.inDispatchLoop = true
	if err := vm.runToEnd(); err != nil {
		return runtime.VMValueNull, err
	}
	return vm.popVM()
}

// leaseIdle reports that a leased worker's call left no per-run state behind, so the next call may reuse it as is.
func (vm *VM) leaseIdle() bool {
	return len(vm.stack) == 0 && len(vm.frames) == 0 && vm.pendingThrow == nil && vm.globalsOwner == nil && vm.writeBackChain == nil && vm.constantsExtra == nil && vm.isolationScope == nil && vm.reentryDepth == 0
}

// finishLeasedCall clears a leased worker's call state once its global writes are persisted, keeping its globals for the next call.
func (vm *VM) finishLeasedCall() {
	vm.clearDirtyGlobals()
	vm.typeArgHandoff = nil
	vm.pendingTypeBindings = nil
	vm.pendingCallTypeArgs = nil
	vm.pendingLiteralArgs = nil
	vm.pendingReturn = returnSite{}
	vm.forwardThis = nil
	vm.forwardOwner = receiverOwner{}
	vm.linkBorrowed(nil)
	vm.profileParent = nil
	vm.reentryActive = false
}

// heldLease returns the lease this VM already has for module, or nil.
func (vm *VM) heldLease(module string) *moduleLease {
	for i := range vm.leases {
		if vm.leases[i].module == module {
			return &vm.leases[i]
		}
	}
	return nil
}

// takeLease leases a worker for module while under the cap.
func (vm *VM) takeLease(module string) *moduleLease {
	if len(vm.leases) >= maxModuleLeases {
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
	tally := leaseTallyFor(module)
	tally.live.Add(1)
	tally.taken.Add(1)
	vm.leases = append(vm.leases, moduleLease{module: module, worker: worker, host: host, native: worker.statefulNative, tally: tally, fnIndex: -1})
	return &vm.leases[len(vm.leases)-1]
}

// dropLease ends the lease on worker after a call that cannot leave it reusable.
func (vm *VM) dropLease(worker *VM, err error) {
	for i := range vm.leases {
		if vm.leases[i].worker != worker {
			continue
		}
		host, tally := vm.leases[i].host, vm.leases[i].tally
		last := len(vm.leases) - 1
		copy(vm.leases[i:], vm.leases[i+1:])
		vm.leases[last] = moduleLease{}
		vm.leases = vm.leases[:last]
		tally.live.Add(-1)
		host.ReleaseLease(worker, err)
		return
	}
}

// releaseLeases hands every leased worker back when this VM's execution ends.
func (vm *VM) releaseLeases() {
	leases := vm.leases
	vm.leases = nil
	for i := range leases {
		leases[i].tally.live.Add(-1)
		// An active worker belongs to a call still on the stack (only after a panic); it is left to the collector.
		if !leases[i].worker.reentryActive {
			leases[i].host.ReleaseLease(leases[i].worker, nil)
		}
	}
	clear(leases)
	if vm.leases == nil {
		vm.leases = leases[:0]
	}
}

const importSiteCacheSize = 64

// importSite links one OpCallImported site to the exported function it calls on one module.
type importSite struct {
	module    *runtime.Module
	ip        int
	nameIndex int64
	argc      int
	function  runtime.BytecodeFunction
	linked    bool
}

// importSiteCache is per VM, so VMs running in parallel never share it.
type importSiteCache [importSiteCacheSize]importSite

// callImported runs OpCallImported: a linked site goes straight to the leased worker, anything else takes OpMethodCall's path.
func (vm *VM) callImported(instruction *Instruction, ip int) (int, error) {
	if vm.pendingCallTypeArgs == nil {
		if next, err, handled := vm.linkedImportCall(instruction, ip); handled {
			return next, err
		}
	}
	return vm.methodCall(Instruction{Op: OpMethodCall, Operands: instruction.Operands[:2:2], Line: instruction.Line, Column: instruction.Column}, ip)
}

func (vm *VM) linkedImportCall(instruction *Instruction, ip int) (int, error, bool) {
	nameIndex, argc := instruction.Operands[0], int(instruction.Operands[1])
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	module, ok := vm.stack[base].Boxed.(*runtime.Module)
	if !ok {
		return 0, nil, false
	}
	if vm.importSites == nil {
		vm.importSites = new(importSiteCache)
	}
	module = module.Program()
	site := &vm.importSites[ip&(importSiteCacheSize-1)]
	if site.ip != ip || site.module != module || site.nameIndex != nameIndex || site.argc != argc {
		*site = importSite{module: module, ip: ip, nameIndex: nameIndex, argc: argc}
		site.function, site.linked = vm.linkImportSite(module, nameIndex)
	}
	if !site.linked {
		return 0, nil, false
	}
	previousTypeArgs := vm.typeArgHandoff
	vm.typeArgHandoff = nil
	next, err, handled := vm.leasedModuleCall(*instruction, ip, &site.function, base, argc, vm.pendingLiteralArgs)
	vm.typeArgHandoff = previousTypeArgs
	return next, err, handled
}

// linkImportSite resolves a site to an exported function; an exported variable stays unlinked because its value may change.
func (vm *VM) linkImportSite(module *runtime.Module, nameIndex int64) (runtime.BytecodeFunction, bool) {
	if module.Env != nil || vm.moduleLoader == nil || nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return runtime.BytecodeFunction{}, false
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok || name.Value == "__invoke" {
		return runtime.BytecodeFunction{}, false
	}
	if _, isVar := module.Vars[name.Value]; isVar {
		return runtime.BytecodeFunction{}, false
	}
	exported, _ := module.ExportedValue(name.Value)
	function, ok := exported.(runtime.BytecodeFunction)
	if !ok || function.Async {
		return runtime.BytecodeFunction{}, false
	}
	return function, true
}

// importMemberSite links one OpGetImportedMember site to the exported class it reads on one module; value is nil when the site is not linked.
type importMemberSite struct {
	module    *runtime.Module
	ip        int
	nameIndex int64
	value     runtime.Value
}

// importMemberCache is per VM, so VMs running in parallel never share it.
type importMemberCache [importSiteCacheSize]importMemberSite

// getImportedMember runs OpGetImportedMember: a linked site replaces the module with its class, anything else takes OpGetField's path.
func (vm *VM) getImportedMember(instruction *Instruction, ip int) (int, error) {
	top := len(vm.stack) - 1
	if top >= 0 && vm.stack[top].Kind == runtime.VMKindBoxed {
		if module, ok := vm.stack[top].Boxed.(*runtime.Module); ok {
			module = module.Program()
			nameIndex := instruction.Operands[0]
			if vm.memberSites == nil {
				vm.memberSites = new(importMemberCache)
			}
			site := &vm.memberSites[ip&(importSiteCacheSize-1)]
			if site.ip != ip || site.module != module || site.nameIndex != nameIndex {
				*site = importMemberSite{module: module, ip: ip, nameIndex: nameIndex, value: vm.linkImportedClass(module, nameIndex)}
			}
			if site.value != nil {
				vm.stack[top] = runtime.VMValueFromValue(site.value)
				return ip, nil
			}
		}
	}
	return vm.getField(*instruction, ip)
}

// linkImportedClass resolves an exported class; variables stay unlinked because their value may change.
func (vm *VM) linkImportedClass(module *runtime.Module, nameIndex int64) runtime.Value {
	if module.Env != nil || nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return nil
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return nil
	}
	if _, isVar := module.Vars[name.Value]; isVar {
		return nil
	}
	value, _ := module.ExportedValue(name.Value)
	switch value.(type) {
	case runtime.BytecodeClass:
		return value
	}
	return nil
}

// callImportedStatic runs OpCallImportedStatic: a static of an imported class goes straight to the leased worker, anything else takes OpMethodCall's path.
func (vm *VM) callImportedStatic(instruction *Instruction, ip int) (int, error) {
	if vm.pendingCallTypeArgs == nil && vm.moduleLoader != nil && vm.inDispatchLoop {
		nameIndex, argc := instruction.Operands[0], int(instruction.Operands[1])
		if base := len(vm.stack) - 1 - argc; base >= 0 && vm.stack[base].Kind == runtime.VMKindBoxed && nameIndex >= 0 && int(nameIndex) < vm.constantsLen() {
			switch class := vm.stack[base].Boxed.(type) {
			case runtime.BytecodeClass:
				if name, ok := vm.constantValue(nameIndex).(runtime.String); ok {
					previousTypeArgs := vm.typeArgHandoff
					vm.typeArgHandoff = nil
					next, err, handled := vm.leasedStaticCall(*instruction, ip, &class, name.Value, nameIndex, base, argc, vm.pendingLiteralArgs)
					vm.typeArgHandoff = previousTypeArgs
					if handled {
						return next, err
					}
				}
			}
		}
	}
	return vm.methodCall(Instruction{Op: OpMethodCall, Operands: instruction.Operands[:2:2], Line: instruction.Line, Column: instruction.Column}, ip)
}

const leaseSiteCacheSize = 64

// leaseSite caches how one method call site reaches a leased worker for one receiver class.
type leaseSite struct {
	class     *runtime.Class
	ip        int
	nameIndex int64
	argc      int
	// module is "" when calls from this site never take a lease.
	module string
	// target is the class the worker resolves the method on: the receiver's own class or its imported ancestor.
	target string
	// nativeModule marks a module that also has a native implementation, whose wrapper call keeps the generic path.
	nativeModule bool
	worker       *VM
	index        int64
	literalSafe  bool
	// defaultFn is the interface default a local class's receiver reaches, and label the implementer its frames name; defaultFn < 0 means none.
	defaultFn int64
	label     string
	// closure and static mark sites resolved for a closure value or a static method; index is then the function entered and direct its eligibility.
	closure    bool
	static     bool
	direct     bool
	classIndex int64
}

// leaseSiteCache is per VM, so VMs running in parallel never share it.
type leaseSiteCache [leaseSiteCacheSize]leaseSite

// leasedMethodCall enters a plain method of an imported class, or one a local class inherits from an imported parent, on the leased worker with the receiver and arguments left on the stack; handled is false when the generic path must run.
func (vm *VM) leasedMethodCall(instruction Instruction, ip int, name string, nameIndex int64, argc int, literals []bool) (int, error, bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed || vm.moduleLoader == nil || !vm.inDispatchLoop {
		return 0, nil, false
	}
	switch class := vm.stack[base].Boxed.(type) {
	case runtime.BytecodeClass:
		return vm.leasedStaticCall(instruction, ip, &class, name, nameIndex, base, argc, literals)
	}
	instance, ok := vm.stack[base].Boxed.(*runtime.Instance)
	if !ok || instance.Class == nil || instance.HasTypeBindings() {
		return 0, nil, false
	}
	lease, function, label := vm.leasedMethodTarget(ip, instance, name, nameIndex, vm.stack[base+1:], literals != nil)
	if lease == nil {
		return 0, nil, false
	}
	next, err := vm.runOnLease(lease, instruction, ip, function, base, base, "", label)
	return next, err, true
}

// leasedMethodTarget finds the worker and the function for a method of an imported class; lease is nil when the generic path must run.
func (vm *VM) leasedMethodTarget(ip int, instance *runtime.Instance, name string, nameIndex int64, args []runtime.VMValue, literals bool) (lease *moduleLease, function *FunctionInfo, label string) {
	argc := len(args)
	if vm.leaseSites == nil {
		vm.leaseSites = new(leaseSiteCache)
	}
	site := &vm.leaseSites[ip&(leaseSiteCacheSize-1)]
	if site.ip != ip || site.class != instance.Class || site.nameIndex != nameIndex || site.argc != argc {
		*site = leaseSite{class: instance.Class, ip: ip, nameIndex: nameIndex, argc: argc, index: -1, defaultFn: -1}
		vm.leaseMethodTarget(site, instance.Class, name)
	}
	if site.module == "" || site.nativeModule && literals {
		return nil, nil, ""
	}
	lease = vm.idleLease(site.module, args)
	if lease == nil {
		return nil, nil, ""
	}
	worker := lease.worker
	if site.worker != worker {
		site.worker = worker
		if site.defaultFn >= 0 {
			site.index, site.literalSafe = worker.leasedDefaultIndex(site.defaultFn, argc)
		} else {
			site.index, site.literalSafe = worker.leasedMethodIndex(site.target, name, argc)
		}
	}
	if site.index < 0 || literals && !site.literalSafe {
		return nil, nil, ""
	}
	function = &worker.curMod.Chunk.Functions[site.index]
	if !worker.stackArgsMatch(function, args) {
		return nil, nil, ""
	}
	return lease, function, site.label
}

// leasedValueCall runs a function or closure value from another module on the leased worker with its arguments left on the stack; handled is false when the generic path must run.
func (vm *VM) leasedValueCall(instruction Instruction, ip int, argc int, literals []bool) (int, error, bool) {
	base := len(vm.stack) - 1 - argc
	// Inside a higher-order callback the generic path stitches the callback's frames onto an error.
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed || vm.moduleLoader == nil || vm.hofCallLine != 0 {
		return 0, nil, false
	}
	switch callee := vm.stack[base].Boxed.(type) {
	case runtime.BytecodeFunction:
		if callee.Module == vm.moduleName {
			return 0, nil, false
		}
		return vm.leasedModuleCall(instruction, ip, &callee, base, argc, literals)
	case runtime.BytecodeClosure:
		return vm.leasedClosureCall(instruction, ip, callee, base, argc, literals)
	}
	return 0, nil, false
}

// leasedClosureCall lays a foreign closure's upvalues and arguments out on the stack and enters it on the leased worker.
func (vm *VM) leasedClosureCall(instruction Instruction, ip int, closure runtime.BytecodeClosure, base, argc int, literals []bool) (int, error, bool) {
	if closure.Module == vm.moduleName || len(closure.TypeBindings) > 0 || closure.FunctionIndex < 0 {
		return 0, nil, false
	}
	lease := vm.idleLease(closure.Module, vm.stack[base+1:])
	if lease == nil {
		return 0, nil, false
	}
	worker := lease.worker
	if int(closure.FunctionIndex) >= len(worker.curMod.Chunk.Functions) {
		return 0, nil, false
	}
	if vm.leaseSites == nil {
		vm.leaseSites = new(leaseSiteCache)
	}
	site := &vm.leaseSites[ip&(leaseSiteCacheSize-1)]
	if site.ip != ip || !site.closure || site.worker != worker || site.index != closure.FunctionIndex || site.argc != argc || site.module != closure.Module {
		*site = leaseSite{ip: ip, argc: argc, module: closure.Module, worker: worker, index: closure.FunctionIndex, closure: true}
		site.direct, site.literalSafe = worker.closureSiteDirect(&worker.curMod.Chunk.Functions[closure.FunctionIndex], argc)
		site.direct = site.direct && worker.directEntryEligible(closure.FunctionIndex)
	}
	function := &worker.curMod.Chunk.Functions[closure.FunctionIndex]
	upvalues := closure.Upvalues
	if !site.direct || (literals != nil && !site.literalSafe) || len(upvalues) != int(function.UpvalueCount) {
		return 0, nil, false
	}
	from := base + 1
	if len(upvalues) > 0 {
		for i := 1; i < len(upvalues); i++ {
			vm.stack = append(vm.stack, runtime.VMValue{})
		}
		if len(vm.stack) > vm.stackHigh {
			vm.stackHigh = len(vm.stack)
		}
		copy(vm.stack[base+len(upvalues):], vm.stack[base+1:base+1+argc])
		for i, upvalue := range upvalues {
			vm.stack[base+i] = runtime.VMValueFromValue(upvalue)
		}
		from = base
	}
	frameName := ""
	if function.Name == "<closure>" && closure.Name != "<closure>" {
		frameName = closure.Name
	}
	next, err := vm.runOnLease(lease, instruction, ip, function, base, from, frameName, "")
	return next, err, true
}

// leasedStaticCall enters a lone plain static method of an imported class on the leased worker with its arguments left on the stack.
func (vm *VM) leasedStaticCall(instruction Instruction, ip int, class *runtime.BytecodeClass, name string, nameIndex int64, base, argc int, literals []bool) (int, error, bool) {
	if name == "__invoke" || class.Raw || class.Module == "" || class.Module == vm.moduleName {
		return 0, nil, false
	}
	lease := vm.idleLease(class.Module, vm.stack[base+1:])
	if lease == nil {
		return 0, nil, false
	}
	worker := lease.worker
	if vm.leaseSites == nil {
		vm.leaseSites = new(leaseSiteCache)
	}
	site := &vm.leaseSites[ip&(leaseSiteCacheSize-1)]
	if site.ip != ip || !site.static || site.worker != worker || site.classIndex != class.Index || site.module != class.Module || site.nameIndex != nameIndex || site.argc != argc {
		*site = leaseSite{ip: ip, nameIndex: nameIndex, argc: argc, module: class.Module, worker: worker, static: true, classIndex: class.Index, index: -1}
		site.index, site.literalSafe = worker.leasedStaticIndex(class, name, argc)
	}
	if site.index < 0 || (literals != nil && !site.literalSafe) {
		return 0, nil, false
	}
	function := &worker.curMod.Chunk.Functions[site.index]
	if !worker.stackArgsMatchFrom(function, vm.stack[base+1:], 0) {
		return 0, nil, false
	}
	next, err := vm.runOnLease(lease, instruction, ip, function, base, base+1, "", "")
	return next, err, true
}

// leasedStaticIndex resolves a static method of class to a lone plain overload this worker can enter directly with argc stack arguments; index < 0 means the generic path.
func (vm *VM) leasedStaticIndex(class *runtime.BytecodeClass, name string, argc int) (int64, bool) {
	classes := vm.curMod.Chunk.Classes
	if class.Index < 0 || int(class.Index) >= len(classes) || classes[class.Index].Name != class.Name {
		return -1, false
	}
	classInfo := &classes[class.Index]
	indices, ok := vm.lookupStaticMethod(classInfo, name)
	if !ok || len(indices) != 1 || vm.hasForeignAncestor(classInfo) {
		return -1, false
	}
	index := indices[0]
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) || !vm.directEntryEligible(index) {
		return -1, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if function.Variadic || function.SharesParentFrame || function.DefaultOwner != "" || len(function.TypeParameters) > 0 || len(function.OuterTypeParameters) > 0 || len(function.ParamSlots) != argc || (len(function.ParamNames) > 0 && function.ParamNames[0] == "this") || function.isCompiledConstructor() {
		return -1, false
	}
	for _, paramType := range function.ParamTypes {
		if !intLiteralNeverWidens(strings.TrimPrefix(vm.expandTypeAliases(paramType), "?"), nil) {
			return index, false
		}
	}
	return index, true
}

// leaseMethodTarget records on site which module's worker the generic path runs name on for a receiver of class, and how it calls it; site.module stays "" when no lease applies.
func (vm *VM) leaseMethodTarget(site *leaseSite, class *runtime.Class, name string) {
	if name == "__invoke" || vm.moduleLoader == nil {
		return
	}
	lowered := strings.ToLower(name)
	if class.Module != vm.moduleName {
		site.module, site.target = class.Module, class.Name
		if methods := class.Methods[lowered]; len(methods) > 0 && methods[0].Native != nil {
			site.nativeModule = native.IsNativeModule(class.Module)
		}
		return
	}
	// A local class reaches another module only through the generic path's last two fallbacks: an interface default, then an imported ancestor.
	classInfo, ok := vm.classInfo(class.Name)
	if !ok {
		return
	}
	if _, ok := vm.lookupMethodLower(classInfo, lowered); ok {
		return
	}
	if _, ok := vm.lookupMethodLower(classInfo, "__call"); ok {
		return
	}
	if isBuiltinTestMethod(name) && vm.hasTestAncestor(classInfo) {
		return
	}
	if fn, overloads, ok := vm.lookupInterfaceFallbackOverloads(class.Name, lowered); ok {
		// An overloaded default is selected on the generic path.
		if fn.Module != vm.moduleName && len(overloads) <= 1 {
			site.module, site.defaultFn, site.label = fn.Module, fn.Index, fn.ReceiverClass
		}
		return
	}
	if module, parent, ok := vm.crossModuleBoundary(classInfo); ok && module != vm.moduleName && !native.IsNativeModule(module) {
		site.module, site.target = module, parent
	}
}

// leasedDefaultIndex checks that the interface default at index can be entered directly with the receiver and argc arguments on the stack; index < 0 means the generic path.
func (vm *VM) leasedDefaultIndex(index int64, argc int) (int64, bool) {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) || !vm.directEntryEligible(index) {
		return -1, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if function.Variadic || function.SharesParentFrame || len(function.TypeParameters) > 0 || len(function.OuterTypeParameters) > 0 || len(function.DefaultTypeParams) > 0 || len(function.ParamSlots) != argc+1 {
		return -1, false
	}
	return index, vm.literalsNeverWiden(function, 1)
}

// leasedMethodIndex resolves name on className to a lone method this worker can enter directly with the receiver and argc arguments on the stack; index < 0 means the generic path.
func (vm *VM) leasedMethodIndex(className, name string, argc int) (int64, bool) {
	index, literalSafe := vm.resolveHostedMethod(className, name)
	if index < 0 {
		return -1, false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if !methodValueDirect(function, argc) || len(function.OuterTypeParameters) > 0 || !vm.directEntryEligible(index) {
		return -1, false
	}
	return index, literalSafe
}
