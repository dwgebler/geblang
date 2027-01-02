package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/ast"
	argbinding "geblang/internal/binding"
	"geblang/internal/native"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// tailCall replaces the top frame's function with a new one. Used by
// OpTailCall for `return f(args)` in tail position. The current
// frame's returnIP, returnOverride, and locals buffer are reused
// (or replaced if LocalCount differs). Defers and exception handlers
// in the caller MUST be empty - the compiler enforces this.
func (vm *VM) tailCall(instruction Instruction) (int, error) {
	if len(instruction.Operands) != 2 {
		return 0, vm.fatalError(instruction, "tail call instruction has invalid operands")
	}
	index := instruction.Operands[0]
	argc := instruction.Operands[1]
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return 0, vm.runtimeError(instruction, "tail call function index out of range")
	}
	function := vm.curMod.Chunk.Functions[index]
	if len(vm.frames) == 0 {
		return 0, vm.runtimeError(instruction, "tail call without an active frame")
	}
	paramCount := len(function.ParamSlots)
	if int(argc) != paramCount {
		return 0, vm.runtimeError(instruction, "tail call arity mismatch: %s expects %d, got %d", function.Name, paramCount, argc)
	}
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) && vm.callDepthReached() {
		return 0, vm.callDepthExceeded(instruction)
	}
	n := len(vm.stack)
	if int(argc) > n {
		return 0, vm.fatalError(instruction, "stack underflow")
	}
	stackArgs := vm.stack[n-int(argc) : n]
	if function.requiresParamValidation {
		typeParams := function.matchTypeParams
		inherited := vm.pendingTypeBindings
		specs := function.paramTypeSpecs
		for i := 0; i < paramCount; i++ {
			pt := function.ParamTypes[i]
			if pt == "" {
				continue
			}
			argKind := stackArgs[i].Kind
			if len(inherited) == 0 && i < len(specs) && specs[i].kind == vmTypeInt && argKind == runtime.VMKindSmallInt {
				continue
			}
			var spec vmTypeSpec
			if i < len(specs) && specs[i].raw != "" {
				spec = specs[i]
			} else {
				spec = vm.typeSpec(pt)
			}
			if !vm.matchVMValueToTypeSpecWith(typeParams, inherited, stackArgs[i], spec) {
				arg := stackArgs[i].ToValue()
				declared, got := vm.qualifyMismatch(pt, vm.moduleName, arg, arg.TypeName())
				return 0, vm.runtimeError(instruction, "%s: argument %d expected %s, got %s", function.Name, i+1, declared, got[0])
			}
		}
	}
	args := make([]runtime.VMValue, paramCount)
	copy(args, stackArgs)
	vm.truncateStack(n - int(argc))
	// Reuse the existing top frame: keep returnIP, returnOverride.
	// Replace functionName / callLine for stack traces. Reset other
	// fields to defaults for the new function.
	frame := &vm.frames[len(vm.frames)-1]
	frame.functionName = vm.displayFunctionName(function.Name)
	if profiling.Active.Load() {
		vm.profileSample(0, true)
	}
	frame.meta = function.frameMeta
	frame.collectionParamsBound = false
	frame.returnBindings = nil
	if function.frameMeta != nil && function.frameMeta.needsBindings && len(args) > 0 {
		frame.returnBindings = vm.returnBindingsFor(&function, args[0].ToValue())
	}
	// Keep frame.callLine at the original entry site; the tail-call site is the [xN] line.
	frame.tailRepeat++
	frame.tailTotal++
	frame.tailCallLine = int(instruction.Line)
	frame.negateReturn = false
	frame.isImmutableClass = false
	frame.immutableFieldsToLock = nil
	frame.lockInstance = nil
	frame.constraintInstance = nil
	frame.isDestructibleConstructor = false
	frame.typeBindings = nil
	frame.generator = nil
	vm.pendingTypeBindings = nil
	// Release the caller-function's own locals (the frame was reusing
	// them; the eventual OpReturn will use frame.locals, which still
	// points to the original caller's locals, to restore on pop). Then
	// allocate a fresh slice for the callee. function.SharesParentFrame
	frame.shared = false
	vm.popLocalsStackFrame(frame)
	vm.pushLocalsStackFrame(frame, int(function.LocalCount), function.SharesParentFrame)
	bp := frame.basePointer
	for i := 0; i < paramCount; i++ {
		vm.localsStack[bp+int(function.ParamSlots[i])] = args[i]
	}
	frameDepth := len(vm.frames)
	if frameDepth < cap(vm.defers) {
		vm.defers = vm.defers[:frameDepth+1]
		vm.defers[frameDepth] = vm.defers[frameDepth][:0]
	}
	return int(function.Entry) - 1, nil
}

// callDepth counts the active calls of this synchronous call chain, including tail calls that reused a frame.
func (vm *VM) callDepth() int {
	base := int(vm.depthBase.Load())
	depth := base + len(vm.frames)
	if depth > base {
		depth += vm.frames[len(vm.frames)-1].tailTotal
	}
	return depth
}

// callDepthExceeded raises the non-catchable FatalError the evaluator raises past the call depth limit.
func (vm *VM) callDepthExceeded(instruction Instruction) error {
	return vm.uncaughtThrowError(instruction, runtime.Error{Class: "FatalError", Message: fmt.Sprintf("maximum call depth exceeded (%d)", vm.maxCallDepth.Load()), Fatal: true})
}

// callDepthReached is the slow half of every depth check: calls inherited from a body that has ended do not count.
func (vm *VM) callDepthReached() bool {
	return vm.callDepth()-vm.callBody.Load().Ended() >= int(vm.maxCallDepth.Load())
}

type callDepthState struct {
	base int64
	body *runtime.CallBody
}

func (vm *VM) savedCallDepth() callDepthState {
	return callDepthState{base: vm.depthBase.Load(), body: vm.callBody.Load()}
}

// setCallDepth skips unchanged stores: an atomic store costs far more than the load on the leased-call path.
func (vm *VM) setCallDepth(state callDepthState) {
	if vm.depthBase.Load() != state.base {
		vm.depthBase.Store(state.base)
	}
	if vm.callBody.Load() != state.body {
		vm.callBody.Store(state.body)
	}
}

// continueCallDepth makes a run on this VM count on from host's active calls.
func (vm *VM) continueCallDepth(host *VM) {
	vm.setCallDepth(callDepthState{base: int64(host.callDepth() - len(vm.frames)), body: host.callBody.Load()})
	if limit := host.maxCallDepth.Load(); limit != vm.maxCallDepth.Load() {
		vm.maxCallDepth.Store(limit)
	}
}

// adoptCallDepth continues host's call depth in a nested run on this VM and returns what to pass to restoreCallDepth.
func (vm *VM) adoptCallDepth(host *VM) callDepthState {
	old := vm.savedCallDepth()
	if host != nil && host != vm {
		vm.continueCallDepth(host)
	}
	return old
}

func (vm *VM) restoreCallDepth(old callDepthState) { vm.setCallDepth(old) }

func (vm *VM) call(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 && len(instruction.Operands) != 3 {
		return 0, vm.fatalError(instruction, "call instruction has invalid operands")
	}
	index := instruction.Operands[0]
	argc := instruction.Operands[1]
	var proven uint64
	if len(instruction.Operands) == 3 {
		proven = uint64(instruction.Operands[2])
	}
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return 0, vm.runtimeError(instruction, "function index out of range")
	}
	function := &vm.curMod.Chunk.Functions[index]
	if !vm.requiresCallSitePolymorphism {
		n := len(vm.stack)
		if int(argc) > n {
			return 0, vm.fatalError(instruction, "stack underflow")
		}
		stackArgs := vm.stack[n-int(argc) : n]
		vm.stack = vm.stack[:n-int(argc)]
		return vm.enterStackArgsProven(instruction, ip, function, stackArgs, proven)
	}
	decorated, hasDecorated := vm.decoratedFunc(index)
	if instruction.Op == OpCallBody {
		decorated, hasDecorated = nil, false
	}
	if !hasDecorated {
		if !function.Async || vm.syncMode {
			if !function.IsGenerator || vm.generatorExecution {
				n := len(vm.stack)
				if int(argc) > n {
					return 0, vm.fatalError(instruction, "stack underflow")
				}
				stackArgs := vm.stack[n-int(argc) : n]
				vm.stack = vm.stack[:n-int(argc)]
				return vm.enterStackArgsProven(instruction, ip, function, stackArgs, proven)
			}
		}
	}
	args := make([]runtime.Value, argc)
	for i := int(argc) - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	return vm.callEscaping(instruction, ip, index, args, decorated)
}

// callEscaping enters function index as a call by name whose arguments outlive the call: through decorated when it is not nil, else as a task, a generator or a plain frame.
func (vm *VM) callEscaping(instruction Instruction, ip int, index int64, args []runtime.Value, decorated runtime.Value) (int, error) {
	function := &vm.curMod.Chunk.Functions[index]
	if decorated != nil {
		if variant, ok := vm.enumMethodCallReceiver(index, args); ok {
			result, _, err := vm.callDecoratedEnumMethod(index, variant, args[1:])
			if err != nil {
				return vm.propagateDecoratedCallbackError(instruction, ip, err, function.Name)
			}
			vm.push(result)
			return ip, nil
		}
		if function.Async && !vm.syncMode {
			task := vm.startDecoratedAsync(decorated, args, nil, index, function.Name)
			vm.push(task)
			return ip, nil
		}
		result, err := vm.callDecoratedInline(decorated, args, function.Async, function.Name)
		if err != nil {
			return vm.propagateDecoratedCallbackError(instruction, ip, err, function.Name)
		}
		vm.push(result)
		return ip, nil
	}
	if function.Async && !vm.syncMode {
		task := vm.startAsyncFunction(index, args)
		vm.push(task)
		return ip, nil
	}
	if function.IsGenerator && !vm.generatorExecution {
		vm.push(vm.lazyGenerator(index, args))
		return ip, nil
	}
	return vm.startFunction(instruction, ip, function, args, nil)
}

// startAsyncMethod starts an async method body on a worker and reports whether it did; callArgs[0] is the receiver.
func (vm *VM) startAsyncMethod(functionIndex int64, callArgs []runtime.Value) (*runtime.Task, bool) {
	if vm.syncMode || !vm.curMod.Chunk.Functions[functionIndex].Async {
		return nil, false
	}
	return vm.startAsyncFunction(functionIndex, callArgs), true
}

func (vm *VM) startAsyncFunction(index int64, args []runtime.Value) *runtime.Task {
	task := runtime.NewTask()
	bindings := vm.pendingTypeBindings
	vm.pendingTypeBindings = nil
	vm.shareModuleVars()
	// Snapshot parent VM state into a private worker before spawning the
	// goroutine; the worker touches no parent fields after this point.
	worker := vm.spawnAsyncWorker()
	worker.runTaskBody(vm, task, func() (runtime.Value, error) {
		return runtime.CallRecovering(func() (runtime.Value, error) { return worker.runUndecorated(index, args, bindings) })
	})
	return task
}

// runTaskBody completes task with body, run on worker in a new goroutine, or here when the call parent is making claims the body as its own.
func (worker *VM) runTaskBody(parent *VM, task *runtime.Task, body func() (runtime.Value, error)) {
	taskLifetime := worker.lifetime.ForTask()
	ownLifetime := taskLifetime != worker.lifetime
	worker.ShareLifetime(taskLifetime)
	started := false
	finish := func(result runtime.Value, err error) {
		if ownLifetime {
			worker.endLifetime()
		}
		worker.Retire()
		worker.EndActivation()
		worker.writeBackGlobals()
		worker.dropTargets()
		worker.callBody.Load().End()
		if started {
			runtime.ReturnTaskSlot()
		}
		task.Complete(result, bridgedError(runtime.AsyncExitError(leaveDetachedBody(err))))
	}
	if parent.claimTaskBody() {
		finish(body())
		return
	}
	if err := runtime.TakeTaskSlot(); err != nil {
		finish(nil, err)
		return
	}
	started = true
	runtime.AsyncEnter()
	go func() {
		defer runtime.AsyncLeave()
		finish(runtime.RunAsTask(task, body))
	}()
}

// spawnAsyncWorker constructs a worker VM holding snapshots of the parent's
// mutable state (globals, decorator maps, etc.). The caller must spawn its
// goroutine AFTER this returns so the snapshot copies are happen-before
// the worker's reads.
func (parent *VM) spawnAsyncWorker() *VM {
	worker := NewWorkerVMWithModuleLoader(parent.chunk, parent.stdout, parent.moduleLoader)
	worker.wrapperBase = parent.wrapperBase
	worker.detachedID = runtime.NextTraceBody()
	limit := parent.maxCallDepth.Load()
	worker.maxCallDepth.Store(limit)
	// Workers continue the spawning call's depth so await and yield recursion stays bounded.
	body := parent.callBody.Load().Spawn(parent.callDepth(), int(limit))
	worker.setCallDepth(callDepthState{base: int64(body.Base()), body: body})
	worker.restoreGlobalsVM(parent.globals)
	worker.SetModuleName(parent.moduleName)
	worker.SetModulePaths(parent.modulePaths)
	if parent.statefulNative != nil {
		worker.SetStatefulNativeCaller(parent.statefulNative)
	}
	worker.syncMode = true
	worker.forwardThis, worker.forwardOwner = parent.forwardThis, parent.forwardOwner
	worker.applyWriteBack(parent.ownTargets())
	worker.linkStart(parent.outerCallerTargets())
	worker.isolationScope = parent.isolationScope
	worker.loaderlessSharing = parent.loaderlessSharing
	worker.ShareLifetime(parent.lifetime)
	worker.decoratedFuncs = copyRuntimeValueMap(parent.decoratedFuncs)
	worker.decoratedClasses = copyRuntimeValueMap(parent.decoratedClasses)
	worker.decoratorsApplied = true
	worker.classDeclTracking = parent.classDeclTracking
	worker.decoratingClasses = snapshotDecoratingClasses(parent.decoratingClasses)
	if len(parent.pendingDecorations) > 0 {
		worker.pendingDecorations = copyBoolMap(parent.pendingDecorations)
	}
	worker.methodReceiverFuncs = copyBoolMap(parent.methodReceiverFuncs)
	parent.callMapsShared.Store(true)
	worker.callMapsShared.Store(true)
	worker.interfaceFallbacks, worker.interfaceExtraFields = parent.interfaceFallbacks, parent.interfaceExtraFields
	return worker
}

func (vm *VM) lazyGenerator(index int64, args []runtime.Value) *runtime.Generator {
	vm.noteEscape()
	bindings := vm.pendingTypeBindings
	vm.pendingTypeBindings = nil
	callVM := vm.spawnAsyncWorker()
	pipe := runtime.NewGeneratorPipe().ForBody(callVM.callBody.Load())
	return pipe.Generator(func() {
		callVM.startGenerator(pipe, func() (runtime.Value, error) { return callVM.runUndecorated(index, args, bindings) })
	}, bridgedError)
}

func (vm *VM) lazyClosureGenerator(closure runtime.BytecodeClosure, args []runtime.Value) *runtime.Generator {
	vm.noteEscape()
	callVM := vm.spawnAsyncWorker()
	pipe := runtime.NewGeneratorPipe().ForBody(callVM.callBody.Load())
	return pipe.Generator(func() {
		callVM.startGenerator(pipe, func() (runtime.Value, error) { return callVM.callCallable(closure, args) })
	}, bridgedError)
}

// startGenerator runs a generator body spawned when the generator was created; the creating VM may since have been reused, so it is never read here.
func (callVM *VM) startGenerator(pipe *runtime.GeneratorPipe, body func() (runtime.Value, error)) {
	callVM.generatorExecution = true
	callVM.generatorPipe = pipe
	callVM.generatorRoot = true
	callVM.beginStep()
	callVM.loadGeneratorGlobals(false)
	go func() {
		reserveBodyStack(0)
		_, err := pipe.Run(func() (runtime.Value, error) { return runtime.CallRecovering(body) })
		callVM.Retire()
		callVM.suspend(callVM.consumerTargets())
		callVM.storeGeneratorGlobals()
		callVM.endStep()
		pipe.Finish(leaveDetachedBody(err))
	}()
}

// reserveBodyStack grows a new goroutine's stack once, while it is empty; growing it inside the dispatch loop costs more than the rest of the start.
//
//go:noinline
func reserveBodyStack(i int) byte {
	var frame [10 << 10]byte
	return frame[i]
}

func (vm *VM) startAsyncCallable(fn runtime.Value, args []runtime.Value) *runtime.Task {
	return vm.startAsyncTask(fn, args, nil, receiverOwner{}, false, "", vm.isDecorated(fn))
}

// startDecoratedAsync runs an async function's decorator wrapper as the call's Task; receiver is the decorated method's instance (nil otherwise).
func (vm *VM) startDecoratedAsync(fn runtime.Value, args []runtime.Value, receiver *runtime.Instance, index int64, name string) *runtime.Task {
	return vm.startAsyncTask(fn, args, instanceReceiver(receiver), vm.ownerOf(index), true, name, true)
}

type forwardState struct {
	this  runtime.Value
	owner receiverOwner
	depth callDepthState
	// caller is the VM that made this entry.
	caller *VM
	trace  traceState
	// above is what the worker's chain could reach before this entry.
	above moduleSet
}

// traceState is where a run's stack trace starts, which suspended caller continues it and the call it is dispatching.
type traceState struct {
	baseline  int
	host      *VM
	pending   *VM
	hostLine  int
	hostOwned bool
	body      uint64
	hofLine   int
	decorated string
	callLine  int
}

// beginEntryTrace hides the suspended run from the entry about to start, as on a fresh worker; an entry vm makes itself keeps the line it is called from.
func (vm *VM) beginEntryTrace(caller *VM, saved *traceState) {
	*saved = traceState{baseline: vm.traceFrameBaseline, host: vm.traceHost, pending: vm.pendingTraceHost, hostLine: vm.traceHostLine, hostOwned: vm.traceHostOwned, body: vm.runBody, hofLine: vm.hofCallLine, callLine: vm.callSiteLine, decorated: vm.traceHostDecorated}
	vm.setDecoratedRun(caller.takeDecoratedCall())
	vm.traceFrameBaseline = len(vm.frames)
	vm.traceHost, vm.pendingTraceHost, vm.traceHostLine, vm.traceHostOwned, vm.runBody = nil, nil, 0, false, 0
	if caller != vm {
		vm.hofCallLine, vm.callSiteLine = 0, 0
	}
}

func (vm *VM) endEntryTrace(saved *traceState) {
	vm.inlineFault = nil
	vm.traceFrameBaseline = saved.baseline
	vm.traceHost, vm.pendingTraceHost, vm.traceHostLine, vm.traceHostOwned, vm.runBody = saved.host, saved.pending, saved.hostLine, saved.hostOwned, saved.body
	vm.hofCallLine, vm.callSiteLine = saved.hofLine, saved.callLine
	vm.setDecoratedRun(saved.decorated)
}

// receiverOwner names the decorated method whose original body a forwarded receiver belongs to.
type receiverOwner struct {
	module string
	index  int64
}

func (vm *VM) ownerOf(index int64) receiverOwner {
	return receiverOwner{module: vm.moduleName, index: index}
}

// receiverFor gives raw body f the forwarded receiver only when it belongs to f's own decorated call.
func receiverFor(source *VM, f runtime.BytecodeFunction) runtime.Value {
	if source == nil || source.forwardOwner != (receiverOwner{module: f.Module, index: f.Index}) {
		return nil
	}
	return source.forwardThis
}

// instanceReceiver keeps a nil instance from becoming a non-nil receiver value.
func instanceReceiver(instance *runtime.Instance) runtime.Value {
	if instance == nil {
		return nil
	}
	return instance
}

// startAsyncTask runs fn as a new task; mayStartBody marks a value whose body, if async, runs as that task rather than start another.
func (vm *VM) startAsyncTask(fn runtime.Value, args []runtime.Value, receiver runtime.Value, owner receiverOwner, decorated bool, decoratedName string, mayStartBody bool) *runtime.Task {
	if len(vm.pendingTypeBindings) > 0 {
		fn = bindCallableBindings(fn, vm.pendingTypeBindings)
		vm.pendingTypeBindings = nil
	}
	task := runtime.NewTask()
	vm.shareModuleVars()
	// Snapshot parent state into a private worker; the goroutine touches
	// only the worker, not the parent VM.
	worker := vm.spawnAsyncWorker()
	worker.hostsForeignBody = !vm.runsOwnBody(fn)
	if receiver != nil {
		worker.forwardThis, worker.forwardOwner = receiver, owner
	}
	worker.runTaskBody(vm, task, func() (runtime.Value, error) {
		ownBody := decorated
		result, err := runtime.CallRecovering(func() (runtime.Value, error) {
			if mayStartBody {
				expected := worker.expectBody()
				defer func() {
					worker.withdrawBody(expected)
					ownBody = ownBody || expected.claimed
				}()
			}
			return worker.callCallable(fn, args)
		})
		if ownBody {
			result, err = settleWrapperTask(result, err)
		}
		if err != nil && decoratedName != "" {
			err = worker.restampDecoratedError(err, decoratedName)
		}
		return result, err
	})
	return task
}

// settleWrapperTask gives an async function's value when its wrapper, run inside that function's own Task, returned a Task (an async wrapper).
func settleWrapperTask(result runtime.Value, err error) (runtime.Value, error) {
	inner, ok := result.(*runtime.Task)
	if !ok || err != nil {
		return result, err
	}
	awaited := runtime.AwaitTask(inner)
	if awaited.Value == nil {
		return runtime.Null{}, awaited.Err
	}
	return awaited.Value, awaited.Err
}

// callDecoratedInline calls a decorated function's wrapper; settle marks an async function already running as its Task's body.
func (vm *VM) callDecoratedInline(decorated runtime.Value, args []runtime.Value, settle bool, name string) (runtime.Value, error) {
	vm.decoratedCall = name
	result, err := vm.callCallable(decorated, args)
	vm.decoratedCall = ""
	if settle {
		return settleWrapperTask(result, err)
	}
	return result, err
}

func (vm *VM) callCallableWithForwardThis(fn runtime.Value, args []runtime.Value, receiver *runtime.Instance, index int64) (runtime.Value, error) {
	return vm.callCallableWithForwardReceiver(fn, args, instanceReceiver(receiver), index)
}

func (vm *VM) callCallableWithForwardReceiver(fn runtime.Value, args []runtime.Value, receiver runtime.Value, index int64) (runtime.Value, error) {
	previous, previousOwner := vm.forwardThis, vm.forwardOwner
	vm.forwardThis, vm.forwardOwner = receiver, vm.ownerOf(index)
	defer func() {
		vm.forwardThis, vm.forwardOwner = previous, previousOwner
	}()
	return vm.callCallable(fn, args)
}

func (vm *VM) startFunction(instruction Instruction, ip int, function *FunctionInfo, provided []runtime.Value, returnOverride runtime.Value) (int, error) {
	return vm.startFunctionWithValidation(instruction, ip, function, provided, returnOverride, true)
}

// startFunctionWithBindings enters a function body with an inherited
// type-binding map planted into the new call frame. Used by the
// closure call path so that a lambda or named-generic-function value
// can resolve type-parameter names from the call site of its
// enclosing generic function.
func (vm *VM) startFunctionWithBindings(instruction Instruction, ip int, function *FunctionInfo, provided []runtime.Value, returnOverride runtime.Value, inheritedBindings map[string]string) (int, error) {
	prev := vm.pendingTypeBindings
	vm.pendingTypeBindings = inheritedBindings
	nextIP, err := vm.startFunctionWithValidation(instruction, ip, function, provided, returnOverride, true)
	vm.pendingTypeBindings = prev
	return nextIP, err
}

// startFunctionVMValue is the fast-path call entry that operates on
// VMValue arguments directly. The caller passes a slice over the VM
// stack and the number of args (argc); the slice is consumed but not
// retained beyond this call. No []runtime.Value allocation or per-arg
// ToValue conversion happens on this path.
//
// The fast path covers the common case: no variadic, no defaults
// needed, no generics inference required, all arg types either `any`
// or match the parameter spec inline. Anything else falls back to the
// interface-form path by materialising args at the boundary, paying
// the allocation cost only on the slow path.
func (vm *VM) startFunctionVMValue(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, returnOverride runtime.Value) (int, error) {
	return vm.enterFunctionVMValue(instruction, ip, function, stackArgs, returnOverride, false)
}

// enterFunctionVMValue with prevalidated skips the parameter checks and binds collection params in the body, as startPrevalidatedFunction does.
func (vm *VM) enterFunctionVMValue(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, returnOverride runtime.Value, prevalidated bool) (int, error) {
	return vm.enterFunctionVMValueProven(instruction, ip, function, stackArgs, returnOverride, prevalidated, 0)
}

// enterFunctionVMValueProven skips the check of each non-null argument whose bit the compiler set in proven.
func (vm *VM) enterFunctionVMValueProven(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, returnOverride runtime.Value, prevalidated bool, proven uint64) (int, error) {
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) && vm.callDepthReached() {
		return 0, vm.callDepthExceeded(instruction)
	}
	argc := len(stackArgs)
	paramCount := len(function.ParamSlots)
	widenStackArgs(function, stackArgs)
	if argc > 0 && runtime.MethodPatchesActive() {
		if replacement, ok := vm.methodPatchFor(function, stackArgs[0].ToValue()); ok {
			args := make([]runtime.Value, argc)
			for i, a := range stackArgs {
				args[i] = a.ToValue()
			}
			return vm.enterMethodPatch(instruction, ip, replacement, args, returnOverride)
		}
	}

	// Fast path requirements: fixed arity, no variadic packing, no
	// default-arg fill, returnOverride nil. The arity check itself runs
	// inline so the fast path can stay branch-light.
	fastPath := !function.Variadic && argc == paramCount && returnOverride == nil
	if !fastPath {
		// Materialise the args as []runtime.Value and let the legacy
		// path handle defaults/variadic/etc. startFunctionWithValidation
		// copies into locals before returning so the args slice is
		// safe to recycle once it returns.
		args := vm.takeCallArgsBuffer(argc)
		for i, a := range stackArgs {
			args[i] = a.ToValue()
		}
		nextIP, err := vm.startFunctionWithValidation(instruction, ip, function, args, returnOverride, !prevalidated)
		vm.releaseCallArgsBuffer(args)
		return nextIP, err
	}

	// Type validation, inline against VMValues. Skips the spec lookup
	// when a typed-int param meets a SmallInt arg (the dominant case).
	collectionParamsBound := !prevalidated
	if function.requiresParamValidation && !prevalidated {
		typeParams := function.matchTypeParams
		inherited := vm.pendingTypeBindings
		receiver := function.thisReceiver
		if !function.simpleEntry {
			receiver = len(function.ParamNames) > 0 && function.ParamNames[0] == "this" && !function.isCompiledConstructor()
		}
		if receiver && paramCount > 0 && stackArgs[0].Kind == runtime.VMKindBoxed {
			if inst, ok := stackArgs[0].Boxed.(*runtime.Instance); ok {
				inherited = mergedTypeBindings(inherited, vm.instanceBindingsFor(function, inst))
			}
		}
		specs := function.paramTypeSpecs
		for i := 0; i < paramCount; i++ {
			pt := function.ParamTypes[i]
			if pt == "" {
				continue
			}
			argKind := stackArgs[i].Kind
			if proven&(1<<uint(i)) != 0 && len(inherited) == 0 && argKind != runtime.VMKindNull && argKind != runtime.VMKindUnset {
				continue
			}
			// Fast path: typed-int param, SmallInt arg.
			if len(inherited) == 0 && i < len(specs) && specs[i].kind == vmTypeInt && argKind == runtime.VMKindSmallInt {
				continue
			}
			var spec vmTypeSpec
			if i < len(specs) && specs[i].raw != "" {
				spec = specs[i]
			} else {
				spec = vm.typeSpec(pt)
			}
			if spec.ref != nil && len(typeParams) == 0 && len(inherited) == 0 && stackArgs[i].Kind == runtime.VMKindBoxed {
				if declared := runtime.CollectionDeclaredType(stackArgs[i].Boxed); declared != nil && runtime.CollectionTypeAccepts(declared, spec.ref) {
					continue
				}
			}
			collectionParamsBound = false
			if !vm.matchVMValueToTypeSpecWith(typeParams, inherited, stackArgs[i], spec) {
				// Fall back to the slow path so the existing error
				// reporting (which formats runtime.Value descriptions)
				// runs uniformly.
				args := vm.takeCallArgsBuffer(argc)
				for j, a := range stackArgs {
					args[j] = a.ToValue()
				}
				nextIP, err := vm.startFunctionWithValidation(instruction, ip, function, args, returnOverride, true)
				vm.releaseCallArgsBuffer(args)
				return nextIP, err
			}
		}
	}

	// Push the frame in place.
	if len(vm.frames) == cap(vm.frames) {
		grown := make([]callFrame, len(vm.frames), cap(vm.frames)*2)
		copy(grown, vm.frames)
		vm.frames = grown
	}
	vm.frames = vm.frames[:len(vm.frames)+1]
	if len(vm.frames) > vm.framesHigh {
		vm.framesHigh = len(vm.frames)
	}
	// syncMode only makes the entry call run inline; calls nested inside it start Tasks as usual.
	vm.syncMode = false
	frame := &vm.frames[len(vm.frames)-1]
	frame.returnIP = ip
	frame.returnOverride = nil
	frame.functionName = vm.displayFunctionName(function.Name)
	if profiling.Active.Load() {
		vm.profileSample(0, true)
	}
	simple := function.simpleEntry
	frame.meta = function.frameMeta
	frame.collectionParamsBound = collectionParamsBound
	frame.returnBindings = nil
	if !simple && function.frameMeta != nil && function.frameMeta.needsBindings {
		var receiver runtime.Value
		if paramCount > 0 {
			receiver = stackArgs[0].ToValue()
		}
		frame.returnBindings = vm.returnBindingsFor(function, receiver)
	}
	frame.callLine = int(instruction.Line)
	frame.tailRepeat = 0
	frame.tailCallLine = 0
	frame.tailTotal = 0
	if depth := len(vm.frames); depth > 1 {
		frame.tailTotal = vm.frames[depth-2].tailTotal
	}
	frame.negateReturn = false
	frame.ownBridgedReturn = false
	frame.isImmutableClass = false
	frame.immutableFieldsToLock = nil
	frame.lockInstance = nil
	frame.constraintInstance = nil
	frame.isDestructibleConstructor = false
	frame.shared = function.SharesParentFrame
	frame.generator = nil
	if !simple && function.IsGenerator && vm.generatorExecution {
		frame.generator = vm.generatorPipe
		// Only the entry call runs inline; generators the body calls must stay lazy.
		vm.generatorExecution = false
	}
	frame.typeBindings = nil
	frameDepth := len(vm.frames)
	if frameDepth < cap(vm.defers) {
		vm.defers = vm.defers[:frameDepth+1]
		vm.defers[frameDepth] = vm.defers[frameDepth][:0]
	} else {
		vm.growDefers(frameDepth)
	}
	if simple {
		bp := len(vm.localsStack)
		frame.basePointer = bp
		frame.localCount = int(function.LocalCount)
		vm.currentFrameBP = bp
		vm.ensureLocalsStackFrom(bp+frame.localCount, bp+paramCount)
		locals := vm.localsStack[bp : bp+paramCount]
		for i := range locals {
			locals[i] = stackArgs[i]
		}
		return vm.finishFrameEntry(function, collectionParamsBound)
	}
	// Save parent's locals slice handle (no copy) and either reuse it
	// (nested function statement) or allocate a fresh frame slice for
	// the callee. Fresh slice avoids the per-call snapshot copy that
	// previously dominated recursion overhead for small functions.
	// Params occupying the leading slots get overwritten by the copy
	// below, so skip zeroing them on frame reuse.
	skipLeading := paramCount
	for i := 0; i < paramCount; i++ {
		if int(function.ParamSlots[i]) != i {
			skipLeading = 0
			break
		}
	}
	vm.pushLocalsStackFrameSkip(frame, int(function.LocalCount), function.SharesParentFrame, skipLeading)
	bp := frame.basePointer
	for i := 0; i < paramCount; i++ {
		vm.localsStack[bp+int(function.ParamSlots[i])] = stackArgs[i]
	}
	if len(function.TypeParameters) > 0 && len(function.ParamTypes) > 0 {
		typeBindings := vm.inferTypeBindingsFromLocals(function)
		if err := vm.checkTypeParamConstraints(instruction, function, typeBindings); err != nil {
			return 0, err
		}
	}
	if len(function.TypeParameters) > 0 && paramCount > 0 && len(function.ParamNames) > 0 && function.ParamNames[0] == "this" {
		if instance, ok := stackArgs[0].ToValue().(*runtime.Instance); ok {
			vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
		}
	}
	return vm.finishFrameEntry(function, collectionParamsBound)
}

func (vm *VM) finishFrameEntry(function *FunctionInfo, collectionParamsBound bool) (int, error) {
	if forwarded, ok := vm.forwardThis.(*runtime.Instance); ok {
		vm.inheritForwardedBindings(forwarded)
	}
	if len(vm.pendingTypeBindings) > 0 {
		vm.mergePendingTypeBindings()
	}
	entry := int(function.Entry)
	if collectionParamsBound && entry < len(vm.curMod.Chunk.Instructions) && vm.curMod.Chunk.at(entry).Op == OpBindCollectionParams {
		entry++
	}
	return entry - 1, nil
}

// compiledConstructorName reports the Class.Class constructor name form;
// constructors validate at the construct site, not against the receiver.
func constructorFlagFor(name string) uint8 {
	if compiledConstructorName(name) {
		return 1
	}
	return 2
}

func functionEntryShape(f *FunctionInfo) (simple, thisReceiver bool) {
	if len(f.TypeParameters) > 0 || f.IsGenerator || f.SharesParentFrame || f.Variadic || (f.frameMeta != nil && f.frameMeta.needsBindings) {
		return false, false
	}
	for i, slot := range f.ParamSlots {
		if int(slot) != i {
			return false, false
		}
	}
	return true, len(f.ParamNames) > 0 && f.ParamNames[0] == "this" && !f.isCompiledConstructor()
}

func (f *FunctionInfo) isCompiledConstructor() bool {
	if f.constructorFlag != 0 {
		return f.constructorFlag == 1
	}
	return compiledConstructorName(f.Name)
}

func compiledConstructorName(name string) bool {
	dot := strings.IndexByte(name, '.')
	if dot <= 0 || dot+1 >= len(name) {
		return false
	}
	return name[:dot] == name[dot+1:]
}

// receiverTypeBindings returns the receiver's reified bindings when the
// function's slot 0 is the implicit `this` param; nil otherwise.
func (vm *VM) receiverTypeBindings(function *FunctionInfo, first runtime.Value) map[string]string {
	if len(function.ParamNames) == 0 || function.ParamNames[0] != "this" || first == nil {
		return nil
	}
	if inst, ok := first.(*runtime.Instance); ok {
		return withoutShadowedTypeParams(vm.instanceBindingsFor(function, inst), function.TypeParameters)
	}
	if variant, ok := first.(runtime.EnumVariant); ok && function.DefaultOwner != "" {
		return withoutShadowedTypeParams(runtime.InterfaceBindings(variant, vm.moduleName, function.DefaultOwner, function.DefaultTypeParams), function.TypeParameters)
	}
	return nil
}

// instanceBindingsFor is the receiver's bindings as function sees them: an interface default sees its interface's parameters.
func (vm *VM) instanceBindingsFor(function *FunctionInfo, inst *runtime.Instance) map[string]string {
	if function.DefaultOwner != "" {
		return runtime.InterfaceBindings(inst, vm.moduleName, function.DefaultOwner, function.DefaultTypeParams)
	}
	if inst.HasTypeScopes() {
		return vm.scopedBindingsFor(function, inst)
	}
	return inst.TypeBindings
}

func (vm *VM) scopedBindingsFor(function *FunctionInfo, inst *runtime.Instance) map[string]string {
	if function.owner == 0 {
		return inst.TypeBindings
	}
	return inst.BindingsInClass(vm.moduleName, vm.curMod.Chunk.Classes[function.owner-1].Name)
}

// withoutShadowedTypeParams drops class bindings that a method-level generic of the same name hides.
func withoutShadowedTypeParams(bindings map[string]string, params []string) map[string]string {
	if len(bindings) == 0 || len(params) < 2 {
		return bindings
	}
	var out map[string]string
	for _, param := range params {
		if !shadowsClassTypeParameter(params, param) {
			continue
		}
		for key := range bindings {
			if !strings.EqualFold(key, param) {
				continue
			}
			if out == nil {
				out = make(map[string]string, len(bindings))
				for k, v := range bindings {
					out[k] = v
				}
			}
			delete(out, key)
		}
	}
	if out == nil {
		return bindings
	}
	return out
}

// mergedTypeBindings overlays primary on secondary (primary wins).
// Either map may be returned unmodified; callers must not mutate.
func mergedTypeBindings(primary, secondary map[string]string) map[string]string {
	if len(secondary) == 0 {
		return primary
	}
	if len(primary) == 0 {
		return secondary
	}
	merged := make(map[string]string, len(primary)+len(secondary))
	for k, v := range secondary {
		merged[k] = v
	}
	for k, v := range primary {
		merged[k] = v
	}
	return merged
}

// matchVMValueToTypeSpecWith applies matchValueToTypeSpecWith's
// bindings-before-own-type-param precedence to VMValues.
func (vm *VM) matchVMValueToTypeSpecWith(typeParams map[string]bool, inherited map[string]string, value runtime.VMValue, spec vmTypeSpec) bool {
	if spec.nullable && (value.Kind == runtime.VMKindNull || value.Kind == runtime.VMKindUnset) {
		return true
	}
	if len(inherited) > 0 {
		if bound, ok := inherited[spec.base]; ok && bound != "" {
			if !runtime.IsBuiltinTypeName(bound) {
				return vm.matchBoundType(typeParams, value.ToValue(), bound)
			}
			return vm.matchVMValueToTypeSpec(typeParams, value, vm.typeSpec(bound))
		}
		if bound, ok := inherited[spec.baseLower]; ok && bound != "" {
			if !runtime.IsBuiltinTypeName(bound) {
				return vm.matchBoundType(typeParams, value.ToValue(), bound)
			}
			return vm.matchVMValueToTypeSpec(typeParams, value, vm.typeSpec(bound))
		}
		if len(spec.args) > 0 {
			if matched, substituted := vm.matchNestedBindingSpec(typeParams, inherited, value.ToValue(), spec); substituted {
				return matched
			}
		}
	}
	return vm.matchVMValueToTypeSpec(typeParams, value, spec)
}

// frameMeta is the per-function data a call frame needs for return checks and binding resolution.
type frameMeta struct {
	returnSpec    *vmTypeSpec
	returnWiden   string
	yieldSpec     *vmTypeSpec
	typeParams    map[string]bool
	ownTypeParams map[string]bool
	needsBindings bool
}

// Own parameters check against explicit or receiver bindings only; the frame contributes captured ones.
func (frame *callFrame) returnCheckBindings() map[string]string {
	if len(frame.typeBindings) == 0 {
		return frame.returnBindings
	}
	return frame.mergedReturnBindings()
}

func (frame *callFrame) mergedReturnBindings() map[string]string {
	captured := frame.typeBindings
	own := frame.meta.ownTypeParams
	if len(own) == 0 && len(frame.returnBindings) == 0 {
		return captured
	}
	var merged map[string]string
	for name, bound := range captured {
		if own[strings.ToLower(name)] {
			continue
		}
		if _, exists := frame.returnBindings[name]; exists {
			continue
		}
		if merged == nil {
			merged = make(map[string]string, len(frame.returnBindings)+len(captured))
			for k, v := range frame.returnBindings {
				merged[k] = v
			}
		}
		merged[name] = bound
	}
	if merged == nil {
		return frame.returnBindings
	}
	return merged
}

func specMentionsTypeParam(spec vmTypeSpec, params map[string]bool) bool {
	if len(params) == 0 {
		return false
	}
	if params[spec.baseLower] {
		return true
	}
	for _, arg := range spec.args {
		if specMentionsTypeParam(arg, params) {
			return true
		}
	}
	return false
}

func newFrameMeta(function FunctionInfo, spec func(string) vmTypeSpec) *frameMeta {
	returnSpec := checkedReturnSpecFor(function, spec)
	yieldSpec := checkedYieldSpecFor(function, spec)
	if returnSpec == nil && yieldSpec == nil && function.matchTypeParams == nil {
		return nil
	}
	meta := &frameMeta{returnSpec: returnSpec, yieldSpec: yieldSpec, typeParams: function.matchTypeParams, ownTypeParams: function.typeParamSet}
	if returnSpec != nil {
		meta.returnWiden = runtime.IntWidensToName(function.ReturnCheckType)
	}
	meta.needsBindings = (returnSpec != nil && specMentionsTypeParam(*returnSpec, function.matchTypeParams)) ||
		(yieldSpec != nil && specMentionsTypeParam(*yieldSpec, function.matchTypeParams))
	return meta
}

func checkedYieldSpecFor(function FunctionInfo, spec func(string) vmTypeSpec) *vmTypeSpec {
	if !function.IsGenerator || function.ReturnCheckType == "" {
		return nil
	}
	s := spec(function.ReturnCheckType)
	if len(s.args) != 1 || (s.base != "generator" && s.base != "iterable") {
		return nil
	}
	elem := s.args[0]
	if elem.base == "any" && elem.kind != vmTypeUnion && elem.kind != vmTypeIntersection {
		return nil
	}
	return &elem
}

func checkedReturnSpecFor(function FunctionInfo, spec func(string) vmTypeSpec) *vmTypeSpec {
	if function.IsGenerator || function.isCompiledConstructor() {
		return nil
	}
	switch function.ReturnCheckType {
	case "", "void", "any":
		return nil
	}
	s := spec(function.ReturnCheckType)
	return &s
}

func (vm *VM) returnBindingsFor(function *FunctionInfo, receiver runtime.Value) map[string]string {
	if len(function.ParamNames) > 0 && function.ParamNames[0] == "this" {
		if inst, ok := receiver.(*runtime.Instance); ok {
			return mergedTypeBindings(vm.pendingTypeBindings, vm.instanceBindingsFor(function, inst))
		}
	}
	return vm.pendingTypeBindings
}

// matchVMValueToTypeSpec is the VMValue-aware variant of
// matchValueToTypeSpec. It avoids the ToValue() round-trip for the
// common primitive cases.
func (vm *VM) matchVMValueToTypeSpec(typeParams map[string]bool, value runtime.VMValue, spec vmTypeSpec) bool {
	if typeParams[spec.baseLower] {
		return true
	}
	if spec.kind == vmTypeUnion || spec.kind == vmTypeIntersection {
		return vm.matchValueToTypeSpec(typeParams, value.ToValue(), spec)
	}
	if value.Kind == runtime.VMKindUnset || value.Kind == runtime.VMKindNull {
		return spec.nullable
	}
	switch spec.kind {
	case vmTypeAny:
		return true
	case vmTypeInt:
		if value.Kind == runtime.VMKindSmallInt {
			return true
		}
		if value.Kind == runtime.VMKindBoxed {
			if _, ok := value.Boxed.(runtime.Int); ok {
				return true
			}
		}
		return false
	case vmTypeBool:
		return value.Kind == runtime.VMKindBool
	case vmTypeFloat:
		return value.Kind == runtime.VMKindFloat
	}
	// Fall back to the interface-form check for less common types.
	return vm.matchValueToTypeSpec(typeParams, value.ToValue(), spec)
}

// inferTypeBindingsFromLocals replicates the binding-inference loop in
// startFunctionWithValidation but reads from vm.localsStack (already
// set up by startFunctionVMValue via the new frame's basePointer)
// rather than a []runtime.Value arg list. Returns the inferred
// bindings so the caller can run constraint checks.
func (vm *VM) inferTypeBindingsFromLocals(function *FunctionInfo) map[string]string {
	typeParamSet := function.typeParamSet
	typeBindings := map[string]string{}
	// Seed with any explicit `<TypeArgs>` planted by OpPlantCallTypeBindings
	// before the matching OpCall. Inference's "skip if already exists" checks
	// below then leave these alone, giving explicit args strict priority
	// over types inferred from argument values. The pending map is consumed
	// here so a subsequent call without explicit args doesn't inherit them.
	if len(vm.pendingTypeBindings) > 0 {
		for k, v := range vm.pendingTypeBindings {
			if typeParamSet[strings.ToLower(k)] {
				typeBindings[k] = v
			}
		}
		vm.pendingTypeBindings = nil
	}
	for i, paramType := range function.ParamTypes {
		if i >= len(function.ParamSlots) {
			break
		}
		var spec vmTypeSpec
		if i < len(function.paramTypeSpecs) && function.paramTypeSpecs[i].raw != "" {
			spec = function.paramTypeSpecs[i]
		} else {
			spec = vm.typeSpec(paramType)
		}
		if len(spec.args) > 0 {
			slot := function.ParamSlots[i]
			v, err := vm.getLocal(slot)
			if err != nil || v == nil || isPendingDefault(v) {
				continue
			}
			vm.inferGenericBindingsFromSpec(spec, v, typeParamSet, typeBindings)
			continue
		}
		if name := strings.TrimPrefix(paramType, "?"); typeParamSet[strings.ToLower(name)] {
			slot := function.ParamSlots[i]
			if v, err := vm.getLocal(slot); err == nil && v != nil && v.TypeName() != "null" && !isPendingDefault(v) {
				if _, exists := typeBindings[name]; !exists {
					typeBindings[name] = runtime.ReifiedTypeName(v)
				}
			}
		}
	}
	if len(typeBindings) > 0 {
		vm.frames[len(vm.frames)-1].typeBindings = typeBindings
	}
	return typeBindings
}

// inferGenericBindingsFromSpec walks a parameter's type-spec tree
// against the concrete arg value to discover bindings for any leaf
// type-parameter references. Recurses into nested container shapes so
// `list<dict<K, V>>` populates both K and V from a single arg, not
// just the immediate level. Direct type-param leaves (e.g. just `T`)
// fall through to the caller's same-level path; this helper only
// fires when the spec has args (a generic container shape). Caller
// already null-checked v.
func (vm *VM) inferGenericBindingsFromSpec(spec vmTypeSpec, v runtime.Value, typeParamSet map[string]bool, typeBindings map[string]string) {
	if len(spec.args) == 0 {
		return
	}
	switch spec.baseLower {
	case "list":
		list, ok := v.(*runtime.List)
		if !ok {
			return
		}
		first, ok := list.At(0)
		if !ok {
			return
		}
		vm.bindOrRecurse(spec.args[0], first, typeParamSet, typeBindings)
	case "set":
		set, ok := v.(runtime.Set)
		if !ok || set.Len() == 0 {
			return
		}
		for _, entry := range set.All() {
			vm.bindOrRecurse(spec.args[0], entry.Value, typeParamSet, typeBindings)
			break
		}
	case "dict":
		if len(spec.args) != 2 {
			return
		}
		d, ok := v.(runtime.Dict)
		if !ok || d.Len() == 0 {
			return
		}
		d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			vm.bindOrRecurse(spec.args[0], entry.Key, typeParamSet, typeBindings)
			vm.bindOrRecurse(spec.args[1], entry.Value, typeParamSet, typeBindings)
			return false
		})
	}
}

// bindOrRecurse is the leaf step of inferGenericBindingsFromSpec.
// When `spec` is a bare type-param reference, record the binding from
// the concrete value. Otherwise it is a nested container; recurse.
func (vm *VM) bindOrRecurse(spec vmTypeSpec, v runtime.Value, typeParamSet map[string]bool, typeBindings map[string]string) {
	if len(spec.args) == 0 {
		if !typeParamSet[strings.ToLower(spec.base)] {
			return
		}
		if _, isNull := v.(runtime.Null); v == nil || isNull {
			return
		}
		if _, exists := typeBindings[spec.base]; exists {
			return
		}
		typeBindings[spec.base] = runtime.ReifiedTypeName(v)
		return
	}
	vm.inferGenericBindingsFromSpec(spec, v, typeParamSet, typeBindings)
}

func (vm *VM) startPrevalidatedFunction(instruction Instruction, ip int, function *FunctionInfo, provided []runtime.Value, returnOverride runtime.Value) (int, error) {
	return vm.startFunctionWithValidation(instruction, ip, function, provided, returnOverride, false)
}

func (vm *VM) startFunctionWithValidation(instruction Instruction, ip int, function *FunctionInfo, provided []runtime.Value, returnOverride runtime.Value, validateTypes bool) (int, error) {
	if vm.callDepth() >= int(vm.maxCallDepth.Load()) && vm.callDepthReached() {
		return 0, vm.callDepthExceeded(instruction)
	}
	if len(provided) > 0 && runtime.MethodPatchesActive() {
		if replacement, ok := vm.methodPatchFor(function, provided[0]); ok {
			return vm.enterMethodPatch(instruction, ip, replacement, append([]runtime.Value(nil), provided...), returnOverride)
		}
	}
	argc := len(provided)
	if function.Variadic && len(function.ParamSlots) > 0 {
		variadicIndex := len(function.ParamSlots) - 1
		if argc >= variadicIndex {
			variadicElements := make([]runtime.Value, argc-variadicIndex)
			copy(variadicElements, provided[variadicIndex:])
			newProvided := make([]runtime.Value, variadicIndex+1)
			copy(newProvided, provided[:variadicIndex])
			newProvided[variadicIndex] = &runtime.List{Elements: variadicElements}
			provided = newProvided
			argc = len(provided)
		}
	} else if argc > len(function.ParamSlots) {
		offset := function.receiverOffset()
		return 0, vm.runtimeError(instruction, "%s expects at most %d arguments, got %d", vm.displayFunctionName(function.Name), len(function.ParamSlots)-offset, argc-offset)
	}
	if function.paramWiden != nil {
		widenArgs(function, provided, 0)
	}
	required := len(function.ParamSlots)
	if function.Variadic && required > 0 {
		required--
	}
	for required > 0 && required <= len(function.DefaultConstants) && function.DefaultConstants[required-1] >= 0 {
		required--
	}
	if argc < required {
		// Name the first unfilled parameter that has no default.
		for i := argc; i < len(function.ParamNames); i++ {
			if function.Variadic && i == len(function.ParamNames)-1 {
				break
			}
			if i >= len(function.DefaultConstants) || function.DefaultConstants[i] < 0 {
				return 0, vm.runtimeError(instruction, "%s missing argument %s", vm.displayFunctionName(function.Name), function.displayParamName(i))
			}
		}
		return 0, vm.runtimeError(instruction, "%s missing argument %d", vm.displayFunctionName(function.Name), argc+1)
	}
	args := provided
	if function.Variadic || argc != len(function.ParamSlots) {
		args = make([]runtime.Value, len(function.ParamSlots))
		copy(args, provided)
		if function.Variadic && len(function.ParamSlots) > 0 {
			variadicIndex := len(function.ParamSlots) - 1
			if args[variadicIndex] == nil {
				args[variadicIndex] = &runtime.List{Elements: nil}
			}
		}
		for i := argc; i < len(args); i++ {
			if args[i] != nil {
				// Variadic slot already holds its bundled (or empty) list.
				continue
			}
			if i >= len(function.DefaultConstants) || function.DefaultConstants[i] < 0 {
				if i < len(function.ParamNames) {
					return 0, vm.runtimeError(instruction, "%s missing argument %s", vm.displayFunctionName(function.Name), function.displayParamName(i))
				}
				return 0, vm.runtimeError(instruction, "%s missing argument %d", vm.displayFunctionName(function.Name), i+1)
			}
			defaultIndex := function.DefaultConstants[i]
			if defaultIndex < 0 || int(defaultIndex) >= vm.constantsLen() {
				return 0, vm.runtimeError(instruction, "default argument constant out of range")
			}
			args[i] = cloneContainerDefault(vm.constantValue(defaultIndex))
		}
	}
	receiverBindings := map[string]string(nil)
	if function.requiresParamValidation && len(args) > 0 && !function.isCompiledConstructor() {
		receiverBindings = vm.receiverTypeBindings(function, args[0])
	}
	if argc < len(args) && len(vm.pendingTypeBindings) > 0 {
		validateTypes = true
	}
	if (validateTypes || len(receiverBindings) > 0) && function.requiresParamValidation {
		// Variadic annotations describe each element, not the packed list.
		typeParams := function.matchTypeParams
		inherited := mergedTypeBindings(vm.pendingTypeBindings, receiverBindings)
		for i, arg := range args {
			if arg == nil || isPendingDefault(arg) || i >= len(function.ParamTypes) || function.ParamTypes[i] == "" {
				continue
			}
			values := []runtime.Value{arg}
			if function.Variadic && i == len(function.ParamSlots)-1 {
				values = arg.(*runtime.List).Elements
			}
			for j, arg := range values {
				if msg, ok := vm.paramMismatchMessage(function, i, arg, typeParams, inherited); !ok {
					vm.pendingTypeBindings = nil
					if i >= argc {
						msg = runtime.DefaultMismatch(msg, vm.castTypeRef(function.ParamTypes[i]), typeParams)
					}
					return vm.throwTyped(instruction, ip, "TypeError", msg)
				}
				if widened, ok := vm.widenBoundInt(arg, function.ParamTypes[i], inherited); ok {
					values[j] = widened
					if len(values) == 1 && !(function.Variadic && i == len(function.ParamSlots)-1) {
						args[i] = widened
					}
				}
			}
		}
	} else if len(vm.pendingTypeBindings) > 0 && function.requiresParamValidation {
		vm.widenBoundArgs(function, args, vm.pendingTypeBindings)
	}
	// Construct the frame in place rather than building a callFrame value and
	// letting append copy the whole struct. For deep call stacks (fib's
	// ~243k calls) this avoids a duffcopy per push. The pop path zeroes the
	// fields that hold references when the frame is released, so we only
	// need to assign the active fields here.
	if len(vm.frames) == cap(vm.frames) {
		grown := make([]callFrame, len(vm.frames), cap(vm.frames)*2)
		copy(grown, vm.frames)
		vm.frames = grown
	}
	vm.frames = vm.frames[:len(vm.frames)+1]
	if len(vm.frames) > vm.framesHigh {
		vm.framesHigh = len(vm.frames)
	}
	vm.syncMode = false
	frame := &vm.frames[len(vm.frames)-1]
	frame.returnIP = ip
	frame.returnOverride = returnOverride
	frame.functionName = vm.displayFunctionName(function.Name)
	if profiling.Active.Load() {
		vm.profileSample(0, true)
	}
	frame.meta = function.frameMeta
	frame.collectionParamsBound = false
	frame.returnBindings = nil
	if function.frameMeta != nil && function.frameMeta.needsBindings {
		var receiver runtime.Value
		if len(args) > 0 {
			receiver = args[0]
		}
		frame.returnBindings = vm.returnBindingsFor(function, receiver)
	}
	frame.callLine = int(instruction.Line)
	frame.tailRepeat = 0
	frame.tailCallLine = 0
	frame.tailTotal = 0
	if depth := len(vm.frames); depth > 1 {
		frame.tailTotal = vm.frames[depth-2].tailTotal
	}
	frame.negateReturn = false
	frame.ownBridgedReturn = false
	frame.isImmutableClass = false
	frame.immutableFieldsToLock = nil
	frame.lockInstance = nil
	frame.constraintInstance = nil
	frame.isDestructibleConstructor = false
	frame.shared = function.SharesParentFrame
	if function.IsGenerator && vm.generatorExecution {
		frame.generator = vm.generatorPipe
		// Only the entry call runs inline; generators the body calls must stay lazy.
		vm.generatorExecution = false
	} else {
		frame.generator = nil
	}
	frame.typeBindings = nil
	// Reuse the backing array slot for this frame's defers rather than
	// allocating a new inner slice each call.
	frameDepth := len(vm.frames)
	if frameDepth < cap(vm.defers) {
		vm.defers = vm.defers[:frameDepth+1]
		vm.defers[frameDepth] = vm.defers[frameDepth][:0]
	} else {
		vm.growDefers(frameDepth)
	}
	// Save the parent's locals slice handle (no copy) and either reuse
	// it for a nested function statement or allocate a fresh frame
	// slice for any other callee. This replaces the previous
	// snapshotLocals() deep copy.
	vm.pushLocalsStackFrame(frame, int(function.LocalCount), function.SharesParentFrame)
	for i, slot := range function.ParamSlots {
		if err := vm.setLocal(slot, args[i]); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
	}
	// Infer type parameter bindings from param types and the bound local values.
	if len(function.TypeParameters) > 0 && len(function.ParamTypes) > 0 {
		typeParamSet := function.typeParamSet
		typeBindings := map[string]string{}
		for name, bound := range vm.pendingTypeBindings {
			typeBindings[name] = bound
		}
		for i, paramType := range function.ParamTypes {
			if i >= len(function.ParamSlots) {
				break
			}
			var spec vmTypeSpec
			if i < len(function.paramTypeSpecs) && function.paramTypeSpecs[i].raw != "" {
				spec = function.paramTypeSpecs[i]
			} else {
				spec = vm.typeSpec(paramType)
			}
			if len(spec.args) > 0 {
				slot := function.ParamSlots[i]
				if v, err := vm.getLocal(slot); err == nil && v != nil && !isPendingDefault(v) {
					vm.inferGenericBindingsFromSpec(spec, v, typeParamSet, typeBindings)
				}
				continue
			}
			// Direct T parameter.
			if name := strings.TrimPrefix(paramType, "?"); typeParamSet[strings.ToLower(name)] {
				slot := function.ParamSlots[i]
				if v, err := vm.getLocal(slot); err == nil && v != nil && v.TypeName() != "null" && !isPendingDefault(v) {
					if _, exists := typeBindings[name]; !exists {
						typeBindings[name] = runtime.ReifiedTypeName(v)
					}
				}
			}
		}
		if len(typeBindings) > 0 {
			vm.frames[len(vm.frames)-1].typeBindings = typeBindings
		}
		if err := vm.checkTypeParamConstraints(instruction, function, typeBindings); err != nil {
			return 0, err
		}
	}
	if len(function.TypeParameters) > 0 && len(args) > 0 && len(function.ParamNames) > 0 && function.ParamNames[0] == "this" {
		if instance, ok := args[0].(*runtime.Instance); ok {
			vm.inheritTypeBindings(vm.instanceBindingsFor(function, instance))
		} else if variant, ok := args[0].(runtime.EnumVariant); ok && function.DefaultOwner != "" {
			vm.inheritTypeBindings(runtime.InterfaceBindings(variant, vm.moduleName, function.DefaultOwner, function.DefaultTypeParams))
		}
	}
	// If called with a forwarded receiver (e.g. via a callable decorator), inherit
	// its type bindings so that instanceof T checks work inside decorated methods.
	if forwarded, ok := vm.forwardThis.(*runtime.Instance); ok {
		vm.inheritForwardedBindings(forwarded)
	}
	// If this call inherited type bindings from a closure value (lambda
	// or generic-function-as-reference captured from an outer generic
	// frame) OR from OpPlantCallTypeBindings staging explicit `<TypeArgs>`,
	// merge them into the new frame so the body's instanceof T checks and
	// inner OpMakeClosure captures see the correct bindings. Pending
	// bindings are consumed here; the closure-inheritance path uses
	// save/restore semantics around its caller so the restore still sees
	// the original prev value regardless of this clear.
	vm.mergePendingTypeBindings()
	return int(function.Entry) - 1, nil
}

// mergePendingTypeBindings consumes staged explicit or closure-inherited bindings into the new frame; without it a call that infers nothing would leak them into the next call.
func (vm *VM) mergePendingTypeBindings() {
	if len(vm.pendingTypeBindings) == 0 || len(vm.frames) == 0 {
		return
	}
	frame := &vm.frames[len(vm.frames)-1]
	if frame.typeBindings == nil {
		frame.typeBindings = map[string]string{}
	}
	for k, v := range vm.pendingTypeBindings {
		if _, exists := frame.typeBindings[k]; !exists {
			frame.typeBindings[k] = v
		}
	}
	vm.pendingTypeBindings = nil
}

func (vm *VM) startClosureFunction(instruction Instruction, ip int, closure runtime.BytecodeClosure, args []runtime.Value) (int, error) {
	if int(closure.FunctionIndex) >= len(vm.curMod.Chunk.Functions) {
		return 0, vm.runtimeError(instruction, "closure function index out of range")
	}
	function := &vm.curMod.Chunk.Functions[closure.FunctionIndex]
	if function.Async && !vm.syncMode && !closure.AsyncInline {
		vm.push(vm.startAsyncCallable(closure, args))
		return ip, nil
	}
	if function.IsGenerator && !vm.generatorExecution {
		vm.push(vm.lazyClosureGenerator(closure, args))
		return ip, nil
	}
	upvalueCount := int(function.UpvalueCount)
	provided := make([]runtime.Value, upvalueCount+len(args))
	copy(provided[:upvalueCount], closure.Upvalues)
	copy(provided[upvalueCount:], args)
	depth := len(vm.frames)
	var next int
	var err error
	if len(closure.TypeBindings) > 0 {
		next, err = vm.startFunctionWithBindings(instruction, ip, function, provided, nil, closure.TypeBindings)
	} else {
		next, err = vm.startFunction(instruction, ip, function, provided, nil)
	}
	if err == nil && len(vm.frames) > depth && function.Name == "<closure>" && closure.Name != "<closure>" && closure.Name != "" {
		vm.frames[len(vm.frames)-1].functionName = closure.Name
	}
	return next, err
}

func (vm *VM) nativeCall(instruction Instruction) error {
	if len(instruction.Operands) != 2 {
		return vm.fatalError(instruction, "native call instruction has invalid operands")
	}
	nameIndex := instruction.Operands[0]
	argc := instruction.Operands[1]
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return vm.runtimeError(instruction, "native call name out of range")
	}
	if gen := native.PatchGeneration(); gen != vm.nativeCacheGen {
		vm.invalidateNativeCache()
		vm.nativeCacheGen = gen
	}
	if int(nameIndex) < len(vm.nativeCache) {
		if fn := vm.nativeCache[nameIndex]; fn != nil {
			args := vm.takeCallArgsBuffer(int(argc))
			for i := int(argc) - 1; i >= 0; i-- {
				value, err := vm.pop()
				if err != nil {
					vm.releaseCallArgsBuffer(args)
					return vm.callPropagate(instruction, err)
				}
				args[i] = value
			}
			result, err := fn(args)
			vm.releaseCallArgsBuffer(args)
			if err != nil {
				return recoverableNativeError{err: err}
			}
			vm.push(result)
			return nil
		}
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return vm.runtimeError(instruction, "native call name must be string")
	}
	args := make([]runtime.Value, argc)
	for i := int(argc) - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	// Pure builtins always terminate at the registry regardless of
	// whether a stateful caller is wired, so they are cacheable per
	// name-constant either way. The excluded modules have VM-inline or
	// embedder-observable routing that must stay dynamic.
	if name.Value != "errors.is" {
		if module, function, ok := strings.Cut(name.Value, "."); ok &&
			module != "collections" && module != "reflect" && module != "async" &&
			!isStatefulNativeCall(module, function) {
			if fn := vm.natives.LookupKey(name.Value); fn != nil && int(nameIndex) < len(vm.nativeCache) {
				vm.nativeCache[nameIndex] = fn
			}
		}
	}
	vm.nativeCallLine = int(instruction.Line)
	result, err := vm.evalNativeCall(name.Value, args)
	if err != nil {
		return recoverableNativeError{err: err}
	}
	vm.push(result)
	return nil
}

func (vm *VM) nativeCallSpread(instruction Instruction) error {
	if len(instruction.Operands) < 2 {
		return vm.fatalError(instruction, "native call-spread instruction has invalid operands")
	}
	nameIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return vm.runtimeError(instruction, "native call name out of range")
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return vm.runtimeError(instruction, "native call name must be string")
	}
	if len(instruction.Operands) != 2+argc {
		return vm.runtimeError(instruction, "native call-spread argument metadata mismatch")
	}
	module, function, _ := strings.Cut(name.Value, ".")
	forwards := native.ForwardsNamedArgs(module, function)
	args, names, _, hasNamed, err := vm.collectSpreadCallArgs(instruction, instruction.Operands[2:], forwards)
	if err != nil {
		return err
	}
	if hasNamed && !forwards {
		// The evaluator rejects named args mixed with spread on natives.
		return recoverableNativeError{err: errors.New(runtime.NamedArgsUnsupported)}
	}
	if !hasNamed {
		names = nil
	}
	vm.nativeCallLine = int(instruction.Line)
	result, err := vm.evalNativeCallWithNames(name.Value, args, names)
	if err != nil {
		return recoverableNativeError{err: err}
	}
	vm.push(result)
	return nil
}

func (vm *VM) nativeCallNamed(instruction Instruction) error {
	if len(instruction.Operands) < 2 {
		return vm.fatalError(instruction, "named native call instruction has invalid operands")
	}
	nameIndex := instruction.Operands[0]
	argc := instruction.Operands[1]
	if argc < 0 || len(instruction.Operands) != int(argc)+2 {
		return vm.runtimeError(instruction, "named native call argument metadata mismatch")
	}
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return vm.runtimeError(instruction, "native call name out of range")
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return vm.runtimeError(instruction, "native call name must be string")
	}
	args := make([]runtime.Value, argc)
	for i := int(argc) - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	names := make([]string, argc)
	for i := int64(0); i < argc; i++ {
		argName, err := vm.constantStringAt(instruction, instruction.Operands[i+2], "argument name constant must be string")
		if err != nil {
			return err
		}
		names[i] = argName
	}
	vm.nativeCallLine = int(instruction.Line)
	result, err := vm.evalNativeCallWithNames(name.Value, args, names)
	if err != nil {
		return recoverableNativeError{err: err}
	}
	vm.push(result)
	return nil
}

func vmBindingSignature(function FunctionInfo, paramOffset int) argbinding.Signature {
	paramNames := function.ParamNames
	if paramOffset <= len(paramNames) {
		paramNames = paramNames[paramOffset:]
	} else {
		paramNames = nil
	}
	hasDefault := make([]bool, len(paramNames))
	for i := range paramNames {
		paramIndex := i + paramOffset
		hasDefault[i] = paramIndex < len(function.DefaultConstants) && function.DefaultConstants[paramIndex] >= 0
	}
	return argbinding.Signature{
		FuncName:   function.Name,
		ParamNames: paramNames,
		HasDefault: hasDefault,
		Variadic:   function.Variadic,
	}
}

// orderArgumentsForCaller orders named args for a call made elsewhere.
func (vm *VM) orderArgumentsForCaller(function *FunctionInfo, args []runtime.Value, names []string, paramOffset int) ([]runtime.Value, error) {
	ordered, err := vm.orderRuntimeArguments(Instruction{}, function, args, names, paramOffset)
	return ordered, callerFault(err)
}

// callerFault drops the location of an argument binding fault, which the caller reports at its call site.
func callerFault(err error) error {
	var fault *vmRuntimeError
	if errors.As(err, &fault) {
		return errors.New(fault.message)
	}
	return err
}

func (vm *VM) orderRuntimeArguments(instruction Instruction, function *FunctionInfo, args []runtime.Value, names []string, paramOffset int) ([]runtime.Value, error) {
	if len(args) != len(names) {
		return nil, vm.runtimeError(instruction, "argument metadata mismatch")
	}
	if len(function.ParamNames) < paramOffset {
		return nil, vm.runtimeError(instruction, "function metadata for %s has invalid receiver offset", function.Name)
	}
	sig := vmBindingSignature(*function, paramOffset)
	bargs := make([]argbinding.Arg, len(args))
	for i, name := range names {
		bargs[i].Name = name
	}
	result, err := argbinding.Order(sig, bargs)
	if err != nil {
		return nil, vm.callPropagate(instruction, err)
	}
	ordered := make([]runtime.Value, len(result.Slots))
	assigned := make([]bool, len(result.Slots))
	for i, slot := range result.Slots {
		if slot != argbinding.DefaultSlot {
			ordered[i] = args[slot]
			assigned[i] = true
		}
	}
	for _, argIndex := range result.TailArgs {
		// Positional overflow into the variadic slot arrives unpacked;
		// downstream packing consumes the trailing run.
		ordered = append(ordered, args[argIndex])
		assigned = append(assigned, true)
	}
	variadicIndex := -1
	if function.Variadic && len(function.ParamNames) > paramOffset {
		variadicIndex = len(function.ParamNames) - 1 - paramOffset
	}
	if variadicIndex >= 0 && variadicIndex == len(ordered)-1 && !assigned[variadicIndex] {
		ordered = ordered[:variadicIndex]
		assigned = assigned[:variadicIndex]
	}
	for i := range ordered {
		if assigned[i] {
			continue
		}
		paramIndex := i + paramOffset
		defaultIndex := function.DefaultConstants[paramIndex]
		if defaultIndex < 0 || int(defaultIndex) >= vm.constantsLen() {
			return nil, vm.runtimeError(instruction, "default argument constant out of range")
		}
		ordered[i] = cloneContainerDefault(vm.constantValue(defaultIndex))
		assigned[i] = true
	}
	// Leave trailing defaults to the call, so they do not count when overloads are compared.
	for last := len(ordered) - 1; last >= 0 && last < len(result.Slots) && result.Slots[last] == argbinding.DefaultSlot; last-- {
		ordered = ordered[:last]
	}
	return ordered, nil
}

func spreadDictNamedArguments(dict runtime.Dict, positional []runtime.Value, paramNames []string) ([]runtime.Value, []string, error) {
	known := map[string]bool{}
	for _, name := range paramNames {
		known[strings.ToLower(name)] = true
	}
	type namedArg struct {
		name  string
		value runtime.Value
	}
	named := make([]namedArg, 0, dict.Len())
	var keyErr error
	dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			keyErr = fmt.Errorf("spread dict argument keys must be strings")
			return false
		}
		if len(known) > 0 && !known[strings.ToLower(key.Value)] {
			return true
		}
		named = append(named, namedArg{name: key.Value, value: entry.Value})
		return true
	})
	if keyErr != nil {
		return nil, nil, keyErr
	}
	sort.Slice(named, func(i, j int) bool { return named[i].name < named[j].name })
	args := make([]runtime.Value, 0, len(positional)+len(named))
	names := make([]string, 0, len(positional)+len(named))
	for _, value := range positional {
		args = append(args, value)
		names = append(names, "")
	}
	for _, arg := range named {
		args = append(args, arg.value)
		names = append(names, arg.name)
	}
	return args, names, nil
}

// collectSpreadCallArgs builds the flat ordered (args, names, fromSpread) a spread call's metadata describes, mirroring the evaluator so any mix of positional/named/spread agrees on both backends.
func (vm *VM) collectSpreadCallArgs(instruction Instruction, meta []int64, allowDict bool) ([]runtime.Value, []string, []bool, bool, error) {
	argc := len(meta)
	vals := make([]runtime.Value, argc)
	for i := argc - 1; i >= 0; i-- {
		v, err := vm.pop()
		if err != nil {
			return nil, nil, nil, false, vm.callPropagate(instruction, err)
		}
		vals[i] = v
	}
	args := make([]runtime.Value, 0, argc)
	names := make([]string, 0, argc)
	fromSpread := make([]bool, 0, argc)
	hasNamed := false
	for i, m := range meta {
		switch {
		case m == spreadArgMeta:
			switch sv := vals[i].(type) {
			case *runtime.List:
				for _, el := range sv.Items() {
					args = append(args, el)
					names = append(names, "")
					fromSpread = append(fromSpread, false)
				}
			case runtime.Dict:
				if !allowDict {
					return nil, nil, nil, false, vm.runtimeError(instruction, "spread argument must be a list")
				}
				dargs, dnames, err := spreadDictNamedArguments(sv, nil, nil)
				if err != nil {
					return nil, nil, nil, false, vm.runtimeError(instruction, "%s", err.Error())
				}
				for k := range dargs {
					args = append(args, dargs[k])
					names = append(names, dnames[k])
					fromSpread = append(fromSpread, true)
					hasNamed = true
				}
			default:
				if allowDict {
					return nil, nil, nil, false, vm.runtimeError(instruction, "spread argument must be a list or dict")
				}
				return nil, nil, nil, false, vm.runtimeError(instruction, "spread argument must be a list")
			}
		case m == positionalArgMeta:
			args = append(args, vals[i])
			names = append(names, "")
			fromSpread = append(fromSpread, false)
		default:
			nm, ok := vm.constantValue(m).(runtime.String)
			if !ok {
				return nil, nil, nil, false, vm.runtimeError(instruction, "argument name constant must be string")
			}
			args = append(args, vals[i])
			names = append(names, nm.Value)
			fromSpread = append(fromSpread, false)
			hasNamed = true
		}
	}
	return args, names, fromSpread, hasNamed, nil
}

// dropUnknownSpreadNames removes dict-spread named args whose key is not a declared parameter, matching the evaluator's fromSpread silent drop.
func dropUnknownSpreadNames(args []runtime.Value, names []string, fromSpread []bool, paramNames []string) ([]runtime.Value, []string) {
	unknown := func(i int) bool {
		return fromSpread[i] && names[i] != "" && !slices.ContainsFunc(paramNames, func(param string) bool { return strings.EqualFold(param, names[i]) })
	}
	if !slices.Contains(fromSpread, true) {
		return args, names
	}
	fa, fn := slices.Clone(args), names
	for i := len(args) - 1; i >= 0; i-- {
		if unknown(i) {
			if len(fn) == len(names) {
				fn = slices.Clone(names)
			}
			fa, fn = slices.Delete(fa, i, i+1), slices.Delete(fn, i, i+1)
		}
	}
	return fa, fn
}

func (vm *VM) evalNativeCall(name string, args []runtime.Value) (runtime.Value, error) {
	return vm.evalNativeCallWithNames(name, args, nil)
}

// bindNativeNamedArgs reorders named arguments to a native's declared parameter order; returns (reordered, true) when any name was present, or an error matching the evaluator when the native has no signature.
func (vm *VM) bindNativeNamedArgs(name string, args []runtime.Value, names []string) ([]runtime.Value, bool, error) {
	named := false
	for _, n := range names {
		if n != "" {
			named = true
			break
		}
	}
	if !named {
		return args, false, nil
	}
	module, function, _ := strings.Cut(name, ".")
	bargs := make([]argbinding.Arg, len(args))
	for i := range args {
		if i < len(names) {
			bargs[i].Name = names[i]
		}
	}
	sources, ok, err := native.BindNativeCall(module, function, bargs)
	if !ok {
		return nil, false, errors.New(runtime.NamedArgsUnsupported)
	}
	if err != nil {
		return nil, false, err
	}
	return native.ApplyArgSources(sources, args), true, nil
}

func (vm *VM) evalNativeCallWithNames(name string, args []runtime.Value, names []string) (runtime.Value, error) {
	if module, function, _ := strings.Cut(name, "."); len(names) > 0 && native.ForwardsNamedArgs(module, function) {
		order, outNames, err := native.ForwardedArgOrder(module, function, names)
		if err != nil {
			return nil, err
		}
		reordered := make([]runtime.Value, len(order))
		for k, idx := range order {
			reordered[k] = args[idx]
		}
		args, names = reordered, outNames
	} else if reordered, bound, err := vm.bindNativeNamedArgs(name, args, names); err != nil {
		return nil, err
	} else if bound {
		args, names = reordered, nil
	}
	if patch := native.LookupPatch(name); patch != nil {
		return patch(args)
	}
	if strings.HasPrefix(name, "collections.") {
		return vm.collectionsNativeCall(name[len("collections."):], args)
	}
	if strings.HasPrefix(name, "reflect.") {
		return vm.reflectNativeCall(name[len("reflect."):], args)
	}
	if name == "async.run" {
		return vm.asyncRun(args)
	}
	if name == "async.call" {
		return vm.asyncCall(args, names)
	}
	// async.{sleep,await,done,cancel,all,race,timeout} are self-contained on
	// runtime.Task primitives. When a stateful native caller has been
	// configured we still route through it so embedders can observe the calls
	// (existing TestVMRunsAsyncModuleThroughStatefulNativeBridge expects this).
	if vm.statefulNative == nil {
		if name == "async.sleep" {
			return vm.asyncSleepNative(args)
		}
		if name == "async.await" {
			return vm.asyncAwaitNative(args)
		}
		if name == "async.done" {
			return vm.asyncDoneNative(args)
		}
		if name == "async.cancel" {
			return vm.asyncCancelNative(args)
		}
		if name == "async.all" {
			return vm.asyncAllNative(args)
		}
		if name == "async.race" {
			return vm.asyncRaceNative(args)
		}
		if name == "async.timeout" {
			return vm.asyncTimeoutNative(args)
		}
	}
	// errors.is must use the VM's own hierarchy walk so user-defined class
	// hierarchies (stored in vm.chunk.Classes) are consulted correctly.
	if name == "errors.is" {
		return vm.errorsIs(args)
	}
	if module, function, ok := strings.Cut(name, "."); ok && isStatefulNativeCall(module, function) {
		return vm.statefulNativeCall(module, function, args, names)
	}
	return vm.natives.CallKey(name, args)
}

func (vm *VM) asyncRun(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.run expects one function argument")
	}
	switch fn := args[0].(type) {
	case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction:
		return vm.startAsyncTask(fn, nil, nil, receiverOwner{}, false, "", vm.mayStartTask(fn)), nil
	case runtime.Function:
		// A cross-module callable arrives wrapped as a Native-backed runtime.Function (wrapStatefulNativeValue).
		if fn.Native == nil {
			return nil, fmt.Errorf("async.run expects a function, got %s", args[0].TypeName())
		}
		return vm.startAsyncTask(fn, nil, nil, receiverOwner{}, false, "", vm.mayStartTask(fn)), nil
	case runtime.DecoratorTarget:
		if fn.Callable == nil {
			return nil, fmt.Errorf("async.run expects a function, got %s", fn.TypeName())
		}
		return vm.asyncRun([]runtime.Value{fn.Callable})
	default:
		return nil, fmt.Errorf("async.run expects a function, got %s", args[0].TypeName())
	}
}

func (vm *VM) asyncSleepNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.sleep expects one argument (milliseconds)")
	}
	ms, ok := asInt64Ms(args[0])
	if !ok {
		return nil, fmt.Errorf("async.sleep expects a numeric millisecond value")
	}
	task := runtime.NewTask()
	go func() {
		if ms > 0 {
			select {
			case <-time.After(time.Duration(ms) * time.Millisecond):
			case <-task.CancelChan():
				return
			}
		}
		task.Complete(runtime.Null{}, nil)
	}()
	return task, nil
}

func (vm *VM) asyncAwaitNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.await expects one task")
	}
	if task, ok := args[0].(*runtime.Task); ok {
		result := runtime.AwaitTask(task)
		if result.Err != nil {
			return nil, result.Err
		}
		if result.Value == nil {
			return runtime.Null{}, nil
		}
		return result.Value, nil
	}
	if err := runtime.AwaitPlainValue(); err != nil {
		return nil, err
	}
	return args[0], nil
}

func (vm *VM) asyncDoneNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.done expects one task")
	}
	task, ok := args[0].(*runtime.Task)
	if !ok {
		return nil, fmt.Errorf("async.done expects Task")
	}
	return runtime.Bool{Value: task.Done()}, nil
}

func (vm *VM) asyncCancelNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.cancel expects one task")
	}
	task, ok := args[0].(*runtime.Task)
	if !ok {
		return nil, fmt.Errorf("async.cancel expects Task")
	}
	task.Cancel()
	return runtime.Null{}, nil
}

func (vm *VM) asyncTimeoutNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("async.timeout expects (task, milliseconds)")
	}
	inner, ok := args[0].(*runtime.Task)
	if !ok {
		return nil, fmt.Errorf("async.timeout expects a Task as the first argument")
	}
	ms, ok := asInt64Ms(args[1])
	if !ok {
		return nil, fmt.Errorf("async.timeout expects a numeric millisecond value")
	}
	out := runtime.NewTask()
	go func() {
		select {
		case <-inner.DoneChan():
			result := inner.Await()
			out.Complete(result.Value, result.Err)
		case <-time.After(time.Duration(ms) * time.Millisecond):
			inner.Cancel()
			out.Complete(runtime.Null{}, runtime.ClassifiedError{Class: "TimeoutError", Message: fmt.Sprintf("async.timeout: task did not complete within %dms", ms)})
		}
	}()
	return out, nil
}

func (vm *VM) asyncAllNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.all expects one list of tasks")
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("async.all expects a list of tasks")
	}
	items := list.Items()
	tasks := make([]*runtime.Task, 0, len(items))
	for i, el := range items {
		task, ok := el.(*runtime.Task)
		if !ok {
			return nil, fmt.Errorf("async.all: element %d is not a Task", i)
		}
		tasks = append(tasks, task)
	}
	out := runtime.NewTask()
	go func() {
		results, err := runtime.AwaitAll(tasks)
		if err != nil {
			out.Complete(runtime.Null{}, err)
			return
		}
		out.Complete(&runtime.List{Elements: results}, nil)
	}()
	return out, nil
}

func (vm *VM) asyncRaceNative(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("async.race expects one list of tasks")
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("async.race expects a list of tasks")
	}
	if list.Len() == 0 {
		return nil, fmt.Errorf("async.race requires at least one task")
	}
	items := list.Items()
	tasks := make([]*runtime.Task, 0, len(items))
	for i, el := range items {
		task, ok := el.(*runtime.Task)
		if !ok {
			return nil, fmt.Errorf("async.race: element %d is not a Task", i)
		}
		tasks = append(tasks, task)
	}
	out := runtime.NewTask()
	go func() {
		winner := make(chan int, len(tasks))
		for i, t := range tasks {
			i, t := i, t
			go func() {
				<-t.DoneChan()
				winner <- i
			}()
		}
		first := <-winner
		for j, sibling := range tasks {
			if j != first {
				sibling.Cancel()
			}
		}
		r := tasks[first].Await()
		out.Complete(r.Value, r.Err)
	}()
	return out, nil
}

// asInt64Ms extracts a millisecond count from a runtime.Value supporting
// SmallInt, Int (big.Int that fits in int64), and Float.
func asInt64Ms(v runtime.Value) (int64, bool) {
	switch n := v.(type) {
	case runtime.SmallInt:
		return n.Value, true
	case runtime.Int:
		if n.Value.IsInt64() {
			return n.Value.Int64(), true
		}
	case runtime.Float:
		return int64(n.Value), true
	}
	return 0, false
}

func (vm *VM) statefulNativeCall(module, function string, args []runtime.Value, names []string) (runtime.Value, error) {
	if vm.statefulNative == nil {
		return nil, fmt.Errorf("stateful native module %s is not configured for VM execution", module)
	}
	result, err := vm.callStatefulBuiltin(module, function, vm.wrapStatefulNativeArgs(module, function, args), names)
	return vm.OwnBridgedValue(result), bridgedError(err)
}

func (vm *VM) shouldRouteDirectPrint() bool {
	if vm.statefulNative == nil {
		return false
	}
	router, ok := vm.statefulNative.(directPrintStatefulNative)
	return ok && router.HandleDirectPrint()
}

func (vm *VM) wrapStatefulNativeArgs(module, function string, args []runtime.Value) []runtime.Value {
	if len(args) == 0 {
		return args
	}
	handlerArg := isolatedHandlerArg(module, function, args)
	vm.prepareCallbacks(module, function, args, handlerArg)
	wrapped := make([]runtime.Value, len(args))
	var seen visitedContainers
	for i, arg := range args {
		wrapped[i] = vm.wrapStatefulNativeValue(arg, i == handlerArg, &seen)
		if i == 1 && module == "http" && (function == "listen" || function == "serve") {
			wrapped[i] = vm.responseBridgingHandler(wrapped[i])
		}
	}
	return wrapped
}

// moduleCallArgs wraps the functions among the arguments of a call into another module; collections go as they are, like an object's fields.
func (vm *VM) moduleCallArgs(args []runtime.Value) []runtime.Value {
	for i, arg := range args {
		if !wrapsAsArgument(arg) {
			continue
		}
		wrapped := slices.Clone(args)
		var seen visitedContainers
		for j := i; j < len(wrapped); j++ {
			if wrapsAsArgument(wrapped[j]) {
				wrapped[j] = vm.wrapStatefulNativeValue(wrapped[j], false, &seen)
			}
		}
		return wrapped
	}
	return args
}

func wrapsAsArgument(value runtime.Value) bool {
	switch value.(type) {
	case *runtime.List, runtime.Dict:
		return false
	}
	return needsBridging(value)
}

// isolatedHandlerArg gives the position of the handler a server entry call runs isolated, once per request, connection or signal; -1 when the call is no such entry or its options share the handler.
func isolatedHandlerArg(module, function string, args []runtime.Value) int {
	entry, ok := native.IsolatedEntryFor(module, function)
	if !ok {
		return -1
	}
	if entry.OptionsArg < 0 || len(args) <= entry.OptionsArg {
		return entry.HandlerArg
	}
	d, ok := args[entry.OptionsArg].(runtime.Dict)
	if !ok {
		return entry.HandlerArg
	}
	shared := false
	d.ForEachEntry(func(_ string, e runtime.DictEntry) bool {
		if k, ok := e.Key.(runtime.String); ok && k.Value == "shareHandler" {
			if b, ok := e.Value.(runtime.Bool); ok {
				shared = b.Value
			}
			return false
		}
		return true
	})
	if shared {
		return -1
	}
	return entry.HandlerArg
}

// visitedContainers keeps the first few ids inline because most native calls pass only one or two containers.
type visitedContainers struct {
	inline [4]unsafe.Pointer
	n      int
	ids    map[unsafe.Pointer]bool
}

func (v *visitedContainers) first(id unsafe.Pointer) bool {
	for i := 0; i < v.n; i++ {
		if v.inline[i] == id {
			return false
		}
	}
	if v.ids[id] {
		return false
	}
	if v.n < len(v.inline) {
		v.inline[v.n] = id
		v.n++
		return true
	}
	if v.ids == nil {
		v.ids = map[unsafe.Pointer]bool{}
	}
	v.ids[id] = true
	return true
}

// bridgedOverloads bridges each member of a plain overload set as the single function it is.
func (vm *VM) bridgedOverloads(set runtime.OverloadedFunction, isolated bool) runtime.OverloadedFunction {
	if len(set.Indices) != len(set.Overloads) {
		return set
	}
	set.Overloads = append([]runtime.Function(nil), set.Overloads...)
	for i, index := range set.Indices {
		fn := vm.bindCallableTypeArgs(runtime.BytecodeClosure{Module: set.Module, FunctionIndex: index}, set.TypeArguments)
		bridge, ok := vm.wrapStatefulNativeValue(fn, isolated, &visitedContainers{}).(runtime.Function)
		if !ok {
			continue
		}
		member := &set.Overloads[i]
		member.Native, member.NativeNamed = bridge.Native, bridge.NativeNamed
		member.BridgeInvoke, member.ScopedInvoke = bridge.BridgeInvoke, bridge.ScopedInvoke
		member.RequestOwned = bridge.RequestOwned
	}
	return set
}

func (vm *VM) wrapStatefulNativeValue(value runtime.Value, isolated bool, seen *visitedContainers) runtime.Value {
	wrapped := vm.bridgeStatefulNativeValue(value, isolated, seen)
	if vm.isolationScope != nil {
		if fn, ok := wrapped.(runtime.Function); ok {
			fn.RequestOwned = true
			return fn
		}
	}
	return wrapped
}

// RequestCallback is callback, registered by the program, bound to the copies of the isolated request vm runs in.
func (vm *VM) RequestCallback(callback runtime.Value) runtime.Value {
	if vm.isolationScope == nil {
		if instance, ok := callback.(*runtime.Instance); ok {
			return vm.invokableCallback(instance)
		}
		return callback
	}
	switch fn := callback.(type) {
	case runtime.Function:
		if fn.RequestOwned {
			return callback
		}
		if fn.Rebinding != nil {
			if copied, ok := fn.Rebinding.Rebind(vm.isolationScope.CopyLazy(fn.Rebinding.Receiver)); ok {
				fn = copied
			}
		}
		return vm.hostedCallback(fn)
	case runtime.OverloadedFunction:
		if len(fn.Callables) > 0 && !fn.Overloads[0].RequestOwned {
			return vm.wrapStatefulNativeValue(vm.isolationScope.CopyLazy(fn), false, &visitedContainers{})
		}
	case runtime.DecoratorTarget:
		fn.Callable = vm.RequestCallback(fn.Callable)
		return fn
	case *runtime.Instance:
		if copied, ok := vm.isolationScope.CopyLazy(fn).(*runtime.Instance); ok {
			fn = copied
		}
		return vm.invokableCallback(fn)
	}
	return callback
}

// OwnedCallback is a callback registered by the request vm runs in, which RequestCallback must not copy.
func (vm *VM) OwnedCallback(callback runtime.Value) runtime.Value {
	if instance, ok := callback.(*runtime.Instance); ok && vm.isolationScope != nil {
		return vm.invokableCallback(instance)
	}
	return callback
}

// invokableCallback binds an object's __invoke to vm.
func (vm *VM) invokableCallback(instance *runtime.Instance) runtime.Value {
	method, ok := vm.instanceMethodValue(instance, "__invoke")
	if !ok {
		return instance
	}
	fn, ok := method.(runtime.Function)
	if !ok {
		return method
	}
	bound := vm.hostedCallback(fn)
	bound.RequestOwned = vm.isolationScope != nil
	return bound
}

// hostedCallback is fn for a built-in that names vm in BridgeInvoke; binding it would keep vm from being reused.
func (vm *VM) hostedCallback(fn runtime.Function) runtime.Function {
	if fn.BridgeInvoke == nil {
		fn, _ = vm.builtinCallable(fn)
	}
	return fn
}

// bridgeInline is how many nested values of a dict are looked at without allocating.
const bridgeInline = 8

// needsBridging reports a value bridgeStatefulNativeValue may rewrite or look inside.
func needsBridging(value runtime.Value) bool {
	switch value.(type) {
	case runtime.Function, runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction, runtime.DecoratorTarget, *runtime.List, runtime.Dict:
		return true
	}
	return false
}

func (vm *VM) bridgeStatefulNativeValue(value runtime.Value, isolated bool, seen *visitedContainers) runtime.Value {
	switch callable := value.(type) {
	case runtime.Function:
		// A round-tripped bridge is re-bridged from its origin so this call's isolation applies.
		if isolated {
			switch origin := callable.BridgeOrigin.(type) {
			case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction:
				return vm.wrapStatefulNativeValue(origin, isolated, seen)
			}
			if runsOnCaller(callable) {
				return vm.isolatedMethodValue(callable)
			}
		}
		if bound, ok := vm.builtinCallable(callable); ok {
			return bound
		}
		return value
	case runtime.BytecodeFunction:
		// The wrapped Native closure can be invoked later from another
		// goroutine (timer fires, HTTP handler, etc.). From this point on,
		// any concurrent write-back into vm.globals must serialise with
		// the parent's setGlobalVM, so flip bridgeActive monotonically.
		vm.bridgeActive.Store(true)
		vm.noteEscape()
		return runtime.Function{
			Name:           callable.Name,
			Parameters:     bridgedParameters(callable.Parameters),
			Metadata:       vm.bridgedFunctionMetadata(callable),
			BridgeOrigin:   callable,
			BridgeIsolated: isolated,
			NativeNamed:    vm.bridgeNamedInvoker(callable, isolated),
			Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				if isolated {
					return vm.callCallableIsolated(callable, args)
				}
				return vm.callCallableSlow(callable, args)
			},
			BridgeInvoke: func(host any, args []runtime.Value) (runtime.Value, error) {
				if isolated {
					return vm.callCallableIsolated(callable, args)
				}
				h, _ := host.(*VM)
				return vm.callCallableSlowHosted(callable, args, h)
			},
			ScopedInvoke: func(caller any, args []runtime.Value) (runtime.Value, error) {
				native, ok := caller.(StatefulNativeCaller)
				if !ok {
					if isolated {
						return vm.callCallableIsolated(callable, args)
					}
					return vm.callCallableSlow(callable, args)
				}
				return vm.callScoped(callable, args, isolated, native)
			},
		}
	case runtime.BytecodeClosure:
		vm.bridgeActive.Store(true)
		vm.noteEscape()
		loader, onWorker := vm.moduleLoader, vm.closureOnWorker(callable)
		bridge := runtime.Function{
			Name:           callable.Name,
			Parameters:     bridgedParameters(vm.closureParameters(callable)),
			Metadata:       vm.bridgedFunctionMetadata(callable),
			BridgeOrigin:   callable,
			BridgeIsolated: isolated,
			NativeNamed:    vm.bridgeNamedInvoker(callable, isolated),
			Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				if isolated {
					return vm.callCallableIsolated(callable, args)
				}
				return vm.callCallableSlow(callable, args)
			},
			BridgeInvoke: func(host any, args []runtime.Value) (runtime.Value, error) {
				if isolated {
					return vm.callCallableIsolated(callable, args)
				}
				h, _ := host.(*VM)
				if onWorker && h != nil && !vm.forwardingFor(h) {
					// The home module's worker reads and writes the globals the caller's request sees.
					return loader.CallModuleClosure(callable, args, h)
				}
				return vm.callCallableSlowHosted(callable, args, h)
			},
			ScopedInvoke: func(caller any, args []runtime.Value) (runtime.Value, error) {
				native, ok := caller.(StatefulNativeCaller)
				if !ok {
					if isolated {
						return vm.callCallableIsolated(callable, args)
					}
					return vm.callCallableSlow(callable, args)
				}
				return vm.callScoped(callable, args, isolated, native)
			},
		}
		if len(callable.Upvalues) > 0 {
			bridge.Rebinding = &runtime.MethodRebinding{Receiver: callable, Bridged: true, Rebind: func(copied runtime.Value) (runtime.Function, bool) {
				closure, ok := copied.(runtime.BytecodeClosure)
				if !ok {
					return runtime.Function{}, false
				}
				rebuilt, ok := vm.wrapStatefulNativeValue(closure, isolated, &visitedContainers{}).(runtime.Function)
				return rebuilt, ok
			}}
		}
		return bridge
	case runtime.OverloadedFunction:
		if len(callable.Callables) == 0 {
			return vm.bridgedOverloads(callable, isolated)
		}
		vm.bridgeActive.Store(true)
		vm.noteEscape()
		original := callable
		callable.Overloads = append([]runtime.Function(nil), callable.Overloads...)
		for i := range callable.Callables {
			selected := original
			selected.Overloads = []runtime.Function{original.Overloads[i]}
			selected.Callables = []runtime.Value{original.Callables[i]}
			selected.Indices = []int64{original.Indices[i]}
			selected.Defaults = [][]runtime.Value{original.Defaults[i]}
			selected.Signatures = nil
			if i < len(original.Signatures) {
				selected.Signatures = []runtime.Value{original.Signatures[i]}
			}
			invoke := func(args []runtime.Value, host *VM) (runtime.Value, error) {
				if isolated {
					return vm.callCallableIsolated(selected, args)
				}
				if host != nil {
					return host.callOnHost(selected, args)
				}
				constants, wrapper := invokeWrapper(selected, args)
				return vm.runWrapper(constants, wrapper, traceLink{})
			}
			callable.Overloads[i].Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) { return invoke(args, nil) }
			callable.Overloads[i].BridgeInvoke = func(host any, args []runtime.Value) (runtime.Value, error) {
				caller, _ := host.(*VM)
				return invoke(args, caller)
			}
			callable.Overloads[i].NativeNamed = func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
				ordered, err := bindBoundArguments(selected, 0, args, names)
				if err != nil {
					return nil, err
				}
				if invoker, ok := caller.(*VM); ok {
					member := callable.Overloads[i]
					member.BridgeOrigin = selected
					return invoker.callCallable(member, ordered)
				}
				return invoke(ordered, nil)
			}
			callable.Overloads[i].RequestOwned = vm.isolationScope != nil
			callable.Overloads[i].ScopedInvoke = func(caller any, args []runtime.Value) (runtime.Value, error) {
				if native, ok := caller.(StatefulNativeCaller); ok {
					return vm.callScoped(selected, args, isolated, native)
				}
				return invoke(args, nil)
			}
		}
		if len(callable.Callables) == 1 {
			// A named nested function is a one-member set on the VM but a plain function on the evaluator.
			single := callable.Overloads[0]
			single.BridgeOrigin = original
			single.Metadata = vm.bridgedFunctionMetadata(original.Callables[0])
			if closure, ok := original.Callables[0].(runtime.BytecodeClosure); ok && len(closure.Upvalues) > 0 {
				single.Rebinding = &runtime.MethodRebinding{Receiver: original, Bridged: true, Rebind: func(copied runtime.Value) (runtime.Function, bool) {
					set, ok := copied.(runtime.OverloadedFunction)
					if !ok {
						return runtime.Function{}, false
					}
					rebuilt, ok := vm.wrapStatefulNativeValue(set, isolated, &visitedContainers{}).(runtime.Function)
					return rebuilt, ok
				}}
			}
			return single
		}
		return callable

	case runtime.DecoratorTarget:
		if callable.Callable != nil {
			callable.Callable = vm.wrapStatefulNativeValue(callable.Callable, isolated, seen)
		}
		return callable

	case *runtime.List:
		id, _ := runtime.ContainerIdentity(callable)
		if !seen.first(id) {
			return value
		}
		if !callable.AnyItem(needsBridging) {
			return value
		}
		// Share the list (reference semantics like the evaluator); bridge nested closures in place.
		for i, element := range callable.Items() {
			switch element := element.(type) {
			case runtime.Function:
				if _, ok := vm.builtinCallable(element); !ok {
					continue
				}
				locked := vm.lockProgramWrite()
				callable.SetAt(i, vm.wrapStatefulNativeValue(element, false, seen))
				runtime.UnlockProgramWrite(locked)
			case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction, runtime.DecoratorTarget:
				wrapped := vm.wrapStatefulNativeValue(element, false, seen)
				locked := vm.lockProgramWrite()
				callable.SetAt(i, wrapped)
				runtime.UnlockProgramWrite(locked)
			case *runtime.List, runtime.Dict:
				vm.wrapStatefulNativeValue(element, false, seen)
			}
		}
		return callable
	case runtime.Dict:
		id, _ := runtime.ContainerIdentity(callable)
		if !seen.first(id) {
			return value
		}
		// Share the dict; bridge nested closures in place so callee mutations stay visible.
		var rewriteKeys []string
		var rewriteVals []runtime.Value
		var keyBuf [bridgeInline]string
		var entryBuf [bridgeInline]runtime.DictEntry
		keys, entries := callable.SelectEntries(keyBuf[:0], entryBuf[:0], needsBridging)
		for i, key := range keys {
			entry := entries[i]
			switch element := entry.Value.(type) {
			case runtime.Function:
				if _, ok := vm.builtinCallable(element); ok {
					rewriteKeys = append(rewriteKeys, key)
					rewriteVals = append(rewriteVals, vm.wrapStatefulNativeValue(element, false, seen))
				}
			case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction, runtime.DecoratorTarget:
				rewriteKeys = append(rewriteKeys, key)
				rewriteVals = append(rewriteVals, vm.wrapStatefulNativeValue(entry.Value, false, seen))
			case *runtime.List, runtime.Dict:
				vm.wrapStatefulNativeValue(entry.Value, false, seen)
			}
		}
		if len(rewriteKeys) == 0 {
			return value
		}
		locked := vm.lockProgramWrite()
		for i, key := range rewriteKeys {
			e, _ := callable.GetEntry(key)
			callable.PutEntry(key, runtime.DictEntry{Key: e.Key, Value: rewriteVals[i]})
		}
		runtime.UnlockProgramWrite(locked)
		return callable
	default:
		return value
	}
}

func (vm *VM) closureOnWorker(closure runtime.BytecodeClosure) bool {
	if vm.moduleLoader == nil || closure.Module != vm.moduleName || closure.AsyncInline {
		return false
	}
	idx := int(closure.FunctionIndex)
	if idx < 0 || idx >= len(vm.curMod.Chunk.Functions) {
		return false
	}
	fn := &vm.curMod.Chunk.Functions[idx]
	return !fn.Async && !fn.IsGenerator
}

// runsOnCaller reports whether fn works on the module state of the VM that calls it.
func runsOnCaller(fn runtime.Function) bool {
	return fn.NativeTyped != nil || fn.NativeFrom != nil || fn.Rebinding != nil
}

// isolatedMethodValue makes each call of a method value run on the request's copy of its receiver.
func (vm *VM) isolatedMethodValue(method runtime.Function) runtime.Function {
	vm.bridgeActive.Store(true)
	vm.noteEscape()
	call := func(args []runtime.Value) (runtime.Value, error) { return vm.callCallableIsolated(method, args) }
	return runtime.Function{
		Name:           method.Name,
		Parameters:     method.Parameters,
		Metadata:       method.Metadata,
		BridgeOrigin:   method,
		BridgeIsolated: true,
		Native:         func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) { return call(args) },
		BridgeInvoke:   func(_ any, args []runtime.Value) (runtime.Value, error) { return call(args) },
		ScopedInvoke: func(caller any, args []runtime.Value) (runtime.Value, error) {
			native, _ := caller.(StatefulNativeCaller)
			return vm.callCallableIsolatedNative(method, args, native)
		},
	}
}

// builtinCallable is fn as a built-in may call it from vm: a function that runs on its caller is bound to vm, since its own entry would run on the VM that made it or on the program's module state.
func (vm *VM) builtinCallable(fn runtime.Function) (runtime.Function, bool) {
	if fn.BridgeIsolated || !runsOnCaller(fn) {
		return fn, false
	}
	if vm.isolationScope != nil {
		if fn.RequestOwned {
			return fn, false
		}
	} else if fn.NativeFrom == nil || fn.ScopedInvoke != nil {
		// Outside a request a method value's own entry reaches its module through the loader.
		return fn, false
	}
	return vm.callerBound(fn), true
}

// callerBound makes every call of fn that names no VM run through vm.
func (vm *VM) callerBound(fn runtime.Function) runtime.Function {
	vm.bridgeActive.Store(true)
	vm.noteEscape()
	bound := fn
	bound.RequestOwned = vm.isolationScope != nil
	bound.Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return vm.callScoped(fn, args, false, nil)
	}
	if fn.NativeFrom != nil {
		bound.NativeFrom = func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			if _, ok := caller.(*VM); ok {
				return fn.NativeFrom(caller, this, args)
			}
			return vm.callScoped(fn, args, false, nil)
		}
	}
	if fn.NativeNamed != nil {
		bound.NativeNamed = func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
			if _, ok := caller.(*VM); ok || len(names) > 0 {
				return fn.NativeNamed(caller, args, names)
			}
			return vm.callScoped(fn, args, false, nil)
		}
	}
	bound.ScopedInvoke = func(caller any, args []runtime.Value) (runtime.Value, error) {
		native, _ := caller.(StatefulNativeCaller)
		return vm.callScoped(fn, args, false, native)
	}
	return bound
}

func detachedCaller(native StatefulNativeCaller) bool {
	d, ok := native.(interface{ DetachedCallback() bool })
	return ok && d.DetachedCallback()
}

// forwardingFor reports a decorated-call receiver on caller's chain; vm's own state is read only when it is suspended in that chain.
func (vm *VM) forwardingFor(caller *VM) bool {
	if caller.forwardThis != nil {
		return true
	}
	return vm != caller && vm.inHostChain(caller) && vm.forwardThis != nil
}

// closureParameters resolves a bridged closure's parameter metadata from
// the function table so a callback's declared parameter types survive the
// stateful-native boundary (e.g. an http.serve handler typed func(Request)).
func (vm *VM) closureParameters(closure runtime.BytecodeClosure) []runtime.ParameterMetadata {
	if fn, ok := vm.resolveClosureFunction(closure).(runtime.BytecodeFunction); ok {
		return fn.Parameters
	}
	return nil
}

// Bridge metadata follows the callable's home chunk, including entry-script closures.
func (vm *VM) bridgedFunctionMetadata(value runtime.Value) *runtime.FunctionMetadata {
	switch callable := vm.resolveClosureFunction(value).(type) {
	case runtime.BytecodeFunction:
		return bytecodeFunctionMetadata(callable)
	}
	return nil
}

// bridgeArgOrderer binds named args against a bridge callable's signature in its home chunk, engaging declared defaults (including for an omitted middle parameter); nil when the home chunk is unknown.
func (vm *VM) bridgeArgOrderer(callable runtime.Value) func([]runtime.Value, []string) ([]runtime.Value, error) {
	var module string
	var index int64
	closure := false
	switch c := callable.(type) {
	case runtime.BytecodeFunction:
		module, index = c.Module, c.Index
	case runtime.BytecodeClosure:
		module, index, closure = c.Module, c.FunctionIndex, true
	default:
		return nil
	}
	var info FunctionInfo
	if module == vm.moduleName {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return nil
		}
		info = vm.curMod.Chunk.Functions[index]
	} else {
		if vm.moduleLoader == nil {
			return nil
		}
		var err error
		if info, err = vm.moduleLoader.ModuleFunctionInfo(module, index); err != nil {
			return nil
		}
	}
	offset := 0
	if closure {
		offset = int(info.UpvalueCount)
	}
	if module == vm.moduleName {
		return func(args []runtime.Value, names []string) ([]runtime.Value, error) {
			return vm.orderArgumentsForCaller(&info, args, names, offset)
		}
	}
	loader := vm.moduleLoader
	return func(args []runtime.Value, names []string) ([]runtime.Value, error) {
		// No caller VM: the callback may run on a goroutine other than this VM's.
		return loader.OrderModuleFunctionNamedArgs(module, index, offset, args, names, nil)
	}
}

// bridgeNamedInvoker builds the named-argument entry for a bridge wrapper: it orders named args in the callable's home chunk, then invokes positionally.
func (vm *VM) bridgeNamedInvoker(callable runtime.Value, isolated bool) func(any, []runtime.Value, []string) (runtime.Value, error) {
	order := vm.bridgeArgOrderer(callable)
	if order == nil {
		return nil
	}
	return func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
		ordered, oerr := order(args, names)
		if oerr != nil {
			return nil, oerr
		}
		if isolated {
			return vm.callCallableIsolated(callable, ordered)
		}
		if invoker, ok := caller.(*VM); ok {
			return invoker.callCallable(callable, ordered)
		}
		return vm.callCallableSlow(callable, ordered)
	}
}

// callCallableAt stamps the call line, which an inline callback frame has no other source for.
func (vm *VM) callCallableAt(line int, fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	saved := vm.hofCallLine
	vm.hofCallLine = line
	result, err := vm.callCallable(fn, args)
	vm.hofCallLine = saved
	return result, err
}

func (vm *VM) callNamedAt(line int, fn runtime.Function, args []runtime.Value, names []string) (runtime.Value, error) {
	saved := vm.hofCallLine
	vm.hofCallLine = line
	result, err := fn.NativeNamed(vm, args, names)
	vm.hofCallLine = saved
	return result, err
}

// invokerOr is the VM a function value's call runs on; vm may be running its own program on another goroutine.
func (vm *VM) invokerOr(caller any) *VM {
	if invoker, ok := caller.(*VM); ok {
		return invoker
	}
	return vm
}

// bridgedParameters reconstructs ast.Parameter entries (with a type name)
// from runtime parameter metadata so introspection that reads a Function's
// declared parameter types keeps working across the bridge.
func bridgedParameters(params []runtime.ParameterMetadata) []ast.Parameter {
	if len(params) == 0 {
		return nil
	}
	out := make([]ast.Parameter, len(params))
	for i, p := range params {
		out[i] = ast.Parameter{Name: &ast.Identifier{Value: p.Name}, Variadic: p.Variadic}
		if p.Type != "" {
			out[i].Type = &ast.TypeRef{Name: p.Type}
		}
	}
	return out
}

// isStatefulNativeModule shares the compiler's canonical stateful-module list so the VM's bridge decision cannot drift from it (the drift that left amqp/kafka compilable but "unsupported native call" at runtime).
func isStatefulNativeModule(module string) bool {
	return isStatefulBytecodeBuiltinModule(module)
}

func isStatefulNativeCall(module, function string) bool {
	if native.IsPureBuiltin(module, function) {
		return false
	}
	if isStatefulNativeModule(module) {
		return true
	}
	switch module {
	case "json", "xml", "yaml":
		return function == "reader" || function == "stream"
	default:
		return false
	}
}

// reorderCallableNamedArgs reorders deferred-callable-call arguments
// using the callable's signature. BytecodeFunction / BytecodeClosure
// expose a FunctionIndex pointing at ParamNames; other callable kinds
// (native functions, Instance.__invoke) can't be reordered statically,
// so the names list is rejected up front by the compiler in those
// cases - here we fall back to the positional order if the callable
// shape is unrecognised.
func (vm *VM) reorderCallableNamedArgs(instruction Instruction, callee runtime.Value, args []runtime.Value, names []string) ([]runtime.Value, error) {
	var funcIdx int64 = -1
	switch v := callee.(type) {
	case runtime.BytecodeFunction:
		// A cross-module callee's Index indexes its home chunk, not ours.
		if v.Module != vm.moduleName && vm.moduleLoader != nil {
			return vm.orderCrossModuleNamedArgs(v.Module, v.Index, 0, args, names)
		}
		funcIdx = v.Index
	case runtime.BytecodeClosure:
		if v.Module != vm.moduleName && vm.moduleLoader != nil {
			return vm.orderCrossModuleNamedArgs(v.Module, v.FunctionIndex, len(v.Upvalues), args, names)
		}
		funcIdx = v.FunctionIndex
	default:
		return args, nil
	}
	if funcIdx < 0 || int(funcIdx) >= len(vm.curMod.Chunk.Functions) {
		return args, nil
	}
	function := vm.curMod.Chunk.Functions[funcIdx]
	offset := 0
	if closure, ok := callee.(runtime.BytecodeClosure); ok {
		offset = len(closure.Upvalues)
	}
	return vm.orderRuntimeArguments(instruction, &function, args, names, offset)
}

// callBytecodeInline invokes a bytecode function on the current VM without
// rebuilding the chunk. Used as the fast path for callCallable when the
// target is a BytecodeFunction or no-upvalue BytecodeClosure in the same
// module. Returns the function's return value and pops it off the stack.
func (vm *VM) callBytecodeInline(funcIndex int64, args []runtime.Value) (runtime.Value, error) {
	if funcIndex < 0 || int(funcIndex) >= len(vm.curMod.Chunk.Functions) {
		return nil, fmt.Errorf("function index out of range")
	}
	function := &vm.curMod.Chunk.Functions[funcIndex]
	if function.IsGenerator || function.Async {
		return nil, fmt.Errorf("inline call does not support generator/async functions")
	}
	if len(args) > 0 {
		if replacement, ok := vm.methodPatchFor(function, args[0]); ok {
			return vm.callCallable(replacement, args)
		}
	}
	stackArgs := make([]runtime.VMValue, len(args))
	for i, a := range args {
		stackArgs[i] = runtime.VMValueFromValue(a)
	}
	return vm.runInline(function, stackArgs, "")
}

// callClosureInline runs a same-module closure inline with its captured values as the leading arguments.
func (vm *VM) callClosureInline(closure runtime.BytecodeClosure, args []runtime.Value) (runtime.Value, error) {
	function := &vm.curMod.Chunk.Functions[closure.FunctionIndex]
	stackArgs := make([]runtime.VMValue, 0, len(closure.Upvalues)+len(args))
	for _, upvalue := range closure.Upvalues {
		stackArgs = append(stackArgs, runtime.VMValueFromValue(upvalue))
	}
	for _, a := range args {
		stackArgs = append(stackArgs, runtime.VMValueFromValue(a))
	}
	label := ""
	if function.Name == "<closure>" && closure.Name != "<closure>" {
		label = closure.Name
	}
	return vm.runInline(function, stackArgs, label)
}

func (vm *VM) runInline(function *FunctionInfo, stackArgs []runtime.VMValue, label string) (runtime.Value, error) {
	baseline := len(vm.frames)
	// The enclosing primitive HOF's call-site line stamps this callback frame so the caller frame's trace line is the HOF call site; reset it for the body so an inner inline call does not inherit it.
	hofLine := vm.hofCallLine
	if compiledPrograms != nil && label == "" {
		switch compiled, outcome := vm.callCompiled(function, hofLine, stackArgs); outcome {
		case entryReturned:
			return compiled.ToValue(), nil
		case entryFailed:
			err := vm.native.takeError()
			vm.noteInlineFault(err)
			return nil, err
		}
	}
	// Isolate the handler/defer baselines so an uncaught callback throw unwinds out to the native HOF (which aborts), not into an enclosing try; enterDirectRun also drops the callback's leftover frames. traceFrameBaseline stays unset: an inline callback's caller chain belongs in its trace.
	saved := vm.enterDirectRun()
	vm.hofCallLine = 0
	defer vm.exitInlineCallback(&saved, hofLine)
	var nextIP int
	var err error
	if nextIP, err = vm.startFunctionVMValue(Instruction{Line: int32(hofLine)}, 0, function, stackArgs, nil); err != nil {
		vm.noteInlineFault(err)
		return nil, err
	}
	if label != "" && len(vm.frames) > baseline {
		vm.frames[baseline].functionName = label
	}
	// startFunctionVMValue returns Entry-1 to compensate for the dispatch loop's ip++; we enter fresh, so step to the actual entry.
	vm.runEntryIP = nextIP + 1
	vm.runInlineExitDepth = baseline
	vm.runSuppressCleanup = true
	if vm.inDispatchLoop {
		// The run around this call has done what Run prepares.
		vm.enterRun()
		err = vm.runToEnd()
	} else {
		err = vm.Run()
	}
	if err != nil {
		vm.noteInlineFault(err)
		return nil, err
	}
	result, err := vm.popVM()
	if err != nil {
		return nil, err
	}
	return result.ToValue(), nil
}

func (vm *VM) noteInlineFault(err error) {
	if fault, ok := boundaryFaultToError(err); ok && len(fault.TraceFrames) > 0 && !fault.CallerLinked {
		vm.inlineFault = &fault.TraceFrames[0]
	}
}

func (vm *VM) exitInlineCallback(saved *directRun, hofLine int) {
	vm.exitDirectRun(saved)
	vm.hofCallLine = hofLine
}

// callCallableSlow mirrors callCallable but disables the
// callBytecodeInline fast path. Used by stateful native bridges where
// the callback can fire on a different goroutine than the VM dispatch
// loop and inline state mutations would race.
func (vm *VM) callCallableSlow(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	// Force the non-inline path without mutating the shared vm.inDispatchLoop, which a callback on another goroutine would race.
	return vm.callCallableModeHostedSync(fn, args, false, nil, false, false)
}

// callCallableSlowHosted runs a bridged callback threading the invoking worker as the synchronous re-entry host so a module call inside the callback reuses that module's in-flight worker.
func (vm *VM) callCallableSlowHosted(fn runtime.Value, args []runtime.Value, reentryHost *VM) (runtime.Value, error) {
	if reentryHost != nil && reentryHost != vm && !vm.forwardingFor(reentryHost) {
		if f, ok := fn.(runtime.BytecodeFunction); !ok || !f.Raw {
			return reentryHost.callOnHost(fn, args)
		}
	}
	return vm.callCallableModeHostedSync(fn, args, false, reentryHost, false, false)
}

// callOnHost runs a built-in's callback on vm, the VM that called the built-in, so both see the same module variables.
func (vm *VM) callOnHost(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	constants, wrapper := invokeWrapper(fn, args)
	return vm.runWrapperHosted(constants, wrapper, false, vm, nil, vm.wrapperLink())
}

// CallIsolatedHandler runs a server-handler callback with per-request isolation.
func (vm *VM) CallIsolatedHandler(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return vm.callCallableIsolatedNative(fn, args, nil)
}

// CallIsolatedHandlerScoped is CallIsolatedHandler for the server entry native is the scope of; the loader uses it to run a cross-module handler on its home module's VM.
func (vm *VM) CallIsolatedHandlerScoped(fn runtime.Value, args []runtime.Value, native StatefulNativeCaller) (runtime.Value, error) {
	return vm.callCallableIsolatedNative(fn, args, native)
}

// callCallableIsolated runs a per-request server-handler callback on a fresh
// callVM that snapshots host globals but does NOT write them back, so handler
// state is per-request and concurrent request goroutines do not race the shared
// host globals. It never touches shared host-vm fields (no inDispatchLoop
// dance), since it is invoked from external net/http goroutines, not
// re-entrantly. Native handlers run directly; cross-module callables fall back.
func (vm *VM) callCallableIsolated(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return vm.callCallableIsolatedNative(fn, args, nil)
}

// callCallableIsolatedNative is callCallableIsolated with an optional native caller for the request scope.
func (vm *VM) callCallableIsolatedNative(fn runtime.Value, args []runtime.Value, native StatefulNativeCaller) (runtime.Value, error) {
	runtime.BeginIsolation()
	defer runtime.EndIsolation()
	return vm.runCallableIsolated(fn, args, native)
}

func (vm *VM) runCallableIsolated(fn runtime.Value, args []runtime.Value, native StatefulNativeCaller) (runtime.Value, error) {
	switch f := fn.(type) {
	case runtime.Function:
		if f.NativeKey != "" {
			return vm.evalNativeCallWithNames(f.NativeKey, args, nil)
		}
		if f.PrimitiveMethod != "" {
			return vm.callDeferredValueMethod(Instruction{}, f.PrimitiveReceiver, f.PrimitiveMethod, args)
		}
		if runsOnCaller(f) {
			start, cloned := vm.isolatedStart(f)
			constants, wrapper := invokeWrapper(cloned, args)
			return vm.runWrapperNative(constants, wrapper, true, nil, start, native, traceLink{})
		}
		if f.NativeFrom != nil {
			return f.NativeFrom(vm, nil, args)
		}
		if f.Native == nil {
			return nil, fmt.Errorf("runtime function is not callable by VM")
		}
		return f.Native(nil, args)
	case runtime.BytecodeFunction:
		if f.Module != vm.moduleName || f.Raw {
			if !f.Raw && vm.moduleLoader != nil {
				return vm.callModuleHandlerIsolated(fn, f.Module, args, native)
			}
			return vm.callCallableSlow(fn, args)
		}
		if err := vm.ensureCallableDecorators(); err != nil {
			return nil, err
		}
		wrapper := make([]Instruction, 0, len(args)+2)
		for i := range args {
			wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
		}
		wrapper = append(wrapper, Instruction{Op: OpCall, Operands: []int64{f.Index, int64(len(args))}})
		wrapper = append(wrapper, Instruction{Op: OpReturn})
		start, _ := vm.isolatedStart(nil)
		return vm.runWrapperNative(args, wrapper, true, nil, start, native, traceLink{})
	case runtime.BytecodeClosure:
		if f.Module != vm.moduleName {
			if vm.moduleLoader != nil {
				return vm.callModuleHandlerIsolated(fn, f.Module, args, native)
			}
			return vm.callCallableSlow(fn, args)
		}
		start, clonedF := vm.isolatedStart(f)
		constants, wrapper := invokeWrapper(clonedF.(runtime.BytecodeClosure), args)
		return vm.runWrapperNative(constants, wrapper, true, nil, start, native, traceLink{})
	case runtime.OverloadedFunction:
		if f.Module != vm.moduleName && vm.moduleLoader != nil {
			return vm.callModuleHandlerIsolated(fn, f.Module, args, native)
		}
		start, cloned := vm.isolatedStart(f)
		constants, wrapper := invokeWrapper(cloned, args)
		return vm.runWrapperNative(constants, wrapper, true, nil, start, native, traceLink{})

	default:
		return vm.callCallableSlow(fn, args)
	}
}

// isolatedRun is a request's starting state: its scope and its copy of the handler module's globals.
type isolatedRun struct {
	scope   *IsolationScope
	globals []runtime.VMValue
}

// isolatedStart opens a request scope over the handler module's globals, each copied on first use, and copies the handler when given through the same scope so a value aliased by both stays one object.
func (vm *VM) isolatedStart(handler runtime.Value) (*isolatedRun, runtime.Value) {
	scope := newIsolationScope(vm.lifetime)
	globals := vm.deferredLiveGlobals(scope)
	if handler != nil {
		handler = scope.CopyLazy(handler)
	}
	return &isolatedRun{scope: scope, globals: globals}, handler
}

// deferredLiveGlobals copies the module variables in use now; a VM whose call is over no longer holds them.
func (vm *VM) deferredLiveGlobals(via runtime.LazyCopier) []runtime.VMValue {
	vm.globalsMu.Lock()
	retired := vm.retired
	if retired == nil {
		defer vm.globalsMu.Unlock()
		return runtime.DeferVMValues(vm.globals, via)
	}
	vm.globalsMu.Unlock()
	var live []runtime.VMValue
	if visitLiveTarget(retired.chain, func(target *VM) { live = runtime.DeferVMValues(target.globals, via) }) {
		return live
	}
	if source, ok := vm.moduleLoader.(liveGlobalsSource); ok {
		if globals, found := source.DeferModuleGlobals(vm.moduleName, via); found {
			return globals
		}
	}
	return vm.DeferGlobals(via)
}

// DeferGlobals copies vm's own module variables, each through via on first use.
func (vm *VM) DeferGlobals(via runtime.LazyCopier) []runtime.VMValue {
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	return runtime.DeferVMValues(vm.globals, via)
}

// liveGlobalsSource is the optional loader side of deferredLiveGlobals.
type liveGlobalsSource interface {
	DeferModuleGlobals(module string, via runtime.LazyCopier) ([]runtime.VMValue, bool)
}

func (vm *VM) callModuleHandlerIsolated(fn runtime.Value, module string, args []runtime.Value, native StatefulNativeCaller) (runtime.Value, error) {
	if native != nil {
		if scoped, ok := vm.moduleLoader.(scopedHandlerLoader); ok {
			return scoped.CallModuleHandlerIsolatedScoped(fn, module, args, vm, native)
		}
	}
	return vm.moduleLoader.CallModuleHandlerIsolated(fn, module, args, vm)
}

// callScoped runs a bridged callback on a worker whose natives go to native, so handles it opens belong to that caller's request scope.
func (vm *VM) callScoped(fn runtime.Value, args []runtime.Value, isolated bool, native StatefulNativeCaller) (runtime.Value, error) {
	if isolated {
		return vm.callCallableIsolatedNative(fn, args, native)
	}
	constants, wrapper := invokeWrapper(fn, args)
	return vm.runWrapperNative(constants, wrapper, false, nil, nil, native, traceLink{})
}

func (vm *VM) callCallable(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	return vm.callCallableMode(fn, args, vm.inDispatchLoop)
}

// callCallableMode dispatches a callable; allowInline (the owning goroutine's dispatch-loop state, passed explicitly so cross-goroutine callbacks never read/write the shared flag) gates the inline fast path.
// overloadedValue builds a runtime.OverloadedFunction from function indices in this chunk; each overload routes through the loader (an exclusive worker per call, never reading the parent VM's dispatch state) so the value is safe to invoke from another goroutine.
func (vm *VM) overloadedValue(indices []int64) runtime.OverloadedFunction {
	loader := vm.moduleLoader
	if loader == nil {
		// No-loader overloads capture vm; keep the host VM out of the pool while the value can still call into it.
		vm.noteEscape()
	}
	moduleName := vm.moduleName
	overloads := make([]runtime.Function, 0, len(indices))
	name := ""
	for _, idx := range indices {
		fi := &vm.curMod.Chunk.Functions[idx]
		if name == "" {
			name = fi.Name
		}
		bf := runtime.BytecodeFunction{Module: moduleName, Index: idx}
		var native func(*runtime.Instance, []runtime.Value) (runtime.Value, error)
		var bridge func(any, []runtime.Value) (runtime.Value, error)
		if loader != nil {
			// caller=nil: an escaped or cross-goroutine invocation has no proven synchronous re-entry host (capturing vm could form a self-referential host chain).
			native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				return loader.CallModuleFunction(bf, args, nil)
			}
			// A synchronous invocation threads the proven active worker so the call sees the module's live (in-progress) globals, matching the evaluator.
			bridge = func(host any, args []runtime.Value) (runtime.Value, error) {
				return loader.CallModuleFunction(bf, args, host.(*VM))
			}
		} else {
			native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				return vm.callCallable(bf, args)
			}
		}
		overloads = append(overloads, runtime.Function{
			Name:           fi.Name,
			Parameters:     overloadParams(fi),
			TypeParameters: fi.TypeParameters,
			Async:          fi.Async,
			Native:         native,
			BridgeInvoke:   bridge,
		})
	}
	// Module + Indices let an async winner reconstruct its home-chunk BytecodeFunction so the async worker runs it on its own snapshot instead of the vm-capturing wrapper closure.
	return runtime.OverloadedFunction{Name: name, Overloads: overloads, Module: moduleName, Indices: append([]int64(nil), indices...)}
}

// overloadParams reconstructs ast parameters from a FunctionInfo so the shared selector sees the same names, types, defaults, and variadic flag as the evaluator's overloads.
func overloadParams(fi *FunctionInfo) []ast.Parameter {
	params := make([]ast.Parameter, len(fi.ParamNames))
	for i := range fi.ParamNames {
		var typ *ast.TypeRef
		if i < len(fi.ParamTypes) && fi.ParamTypes[i] != "" {
			typ = parsedBindingRef(fi.ParamTypes[i])
		}
		var def ast.Expression
		if i < len(fi.DefaultConstants) && fi.DefaultConstants[i] >= 0 {
			def = &ast.Identifier{Value: "_"}
		}
		params[i] = ast.Parameter{
			Name:     &ast.Identifier{Value: fi.ParamNames[i]},
			Type:     typ,
			Default:  def,
			Variadic: fi.Variadic && i == len(fi.ParamNames)-1,
		}
	}
	return params
}

// callOverloadedInHome selects in the home chunk, which resolves parameter types by module identity; the name-based selector cannot.
//
//go:noinline
func (vm *VM) callOverloadedInHome(f runtime.OverloadedFunction, args []runtime.Value, reentryHost *VM) (runtime.Value, bool, error) {
	if len(f.Overloads) < 2 || len(f.Indices) != len(f.Overloads) || len(f.Callables) != 0 {
		return nil, false, nil
	}
	if f.Module == vm.moduleName {
		result, err := vm.CallOverloadedFast(f.Indices, f.Name, args, vm)
		return result, true, err
	}
	if vm.moduleLoader != nil {
		result, err := vm.moduleLoader.CallModuleOverloaded(f.Module, f.Indices, f.Name, args, vm)
		return result, true, vm.stitchHostedError(reentryHost, err)
	}
	return nil, false, nil
}

func (vm *VM) callCallableMode(fn runtime.Value, args []runtime.Value, allowInline bool) (runtime.Value, error) {
	return vm.callCallableModeHosted(fn, args, allowInline, nil)
}

func (vm *VM) callCallableModeHosted(fn runtime.Value, args []runtime.Value, allowInline bool, reentryHost *VM) (runtime.Value, error) {
	if len(vm.pendingTypeBindings) > 0 {
		fn = bindCallableBindings(fn, vm.pendingTypeBindings)
		vm.pendingTypeBindings = nil
	}
	return vm.callCallableModeHostedSync(fn, args, allowInline, reentryHost, vm.syncMode, true)
}

// A bridged callback chooses its own mode without reading its running parent's state.
func (vm *VM) callCallableModeHostedSync(fn runtime.Value, args []runtime.Value, allowInline bool, reentryHost *VM, syncMode bool, linked bool) (runtime.Value, error) {
	switch f := fn.(type) {
	case runtime.Function:
		if f.NativeKey != "" {
			return vm.evalNativeCallWithNames(f.NativeKey, args, nil)
		}
		if f.PrimitiveMethod != "" {
			return vm.callDeferredValueMethod(Instruction{}, f.PrimitiveReceiver, f.PrimitiveMethod, args)
		}
		if !f.BridgeIsolated {
			switch origin := f.BridgeOrigin.(type) {
			case runtime.BytecodeClosure, runtime.BytecodeFunction:
				// A bridge that re-enters bytecode is the original callable to the VM.
				return vm.callCallableModeHostedSync(origin, args, allowInline, reentryHost, syncMode, linked)
			}
		}
		if f.BridgeInvoke != nil {
			if host := vm.activeReentryHost(); host != nil {
				// A bridged foreign callback's throw carries only the host chain; splice this worker's HOF caller frame back on.
				res, err := vm.bridgeThroughHost(f, host, args)
				return res, vm.stitchHostedError(reentryHost, err)
			}
			if f.BridgeOrigin != nil {
				// A task or generator has no active host, so this VM carries the decorated call's receiver, or proves there is none.
				res, err := f.BridgeInvoke(vm, args)
				return res, vm.stitchHostedError(reentryHost, err)
			}
		}
		if f.NativeTyped != nil {
			// A method value runs against its caller, which carries the globals and a decorated call's forwarded receiver.
			res, err := f.NativeTyped(vm, args, nil, nil)
			return res, vm.stitchHostedError(reentryHost, err)
		}
		if f.NativeFrom != nil {
			return f.NativeFrom(vm, nil, args)
		}
		if f.Native == nil {
			return nil, fmt.Errorf("runtime function is not callable by VM")
		}
		return f.Native(nil, args)
	case runtime.OverloadedFunction:
		if len(f.TypeArguments) > 0 && len(f.Indices) > 0 && len(f.Callables) == 0 {
			if f.Module == vm.moduleName {
				return vm.CallOverloadedFast(f.Indices, f.Name, args, vm, f.TypeArguments)
			}
			old := vm.typeArgHandoff
			vm.typeArgHandoff = f.TypeArguments
			defer func() { vm.typeArgHandoff = old }()
			result, err := vm.moduleLoader.CallModuleOverloaded(f.Module, f.Indices, f.Name, args, vm)
			return result, vm.stitchHostedError(reentryHost, err)
		}
		if result, handled, err := vm.callOverloadedInHome(f, args, reentryHost); handled {
			return result, err
		}
		var pos int
		var chosen runtime.Function
		var err error
		if len(f.Callables) == 1 {
			chosen = f.Overloads[0]
		} else {
			if pos, err = vm.selectOverloadForm(f, bindEveryForm(f, args, nil)); err == nil {
				chosen = f.Overloads[pos]
			}
		}
		if err != nil {
			return nil, err
		}
		if pos >= 0 && pos < len(f.Callables) {
			startsTask := !syncMode && vm.startsTaskAtHome(f, pos)
			if chosen.Async && !syncMode && !startsTask {
				return vm.startAsyncCallable(f, args), nil
			}
			ordered, err := bindBoundArguments(f, pos, args, nil)
			if err != nil {
				return nil, err
			}
			if info, ok := vm.functionInfoIn(f.Module, f.Indices[pos]); ok {
				offset := int(info.UpvalueCount)
				if len(info.ParamNames)-offset > len(chosen.Parameters) {
					offset++
				}
				if message := vm.boundMismatchMessage(f, pos, &info, ordered, offset); message != "" {
					return nil, vm.typedFault(Instruction{}, "TypeError", message)
				}
			}
			if pos < len(f.Signatures) {
				ordered, err = vm.prepareDecoratedCollectionArguments(vm.bindCallableTypeArgs(f.Signatures[pos], f.TypeArguments), ordered, reentryHost)
				if err != nil {
					return nil, err
				}
			}
			result, err := vm.callCallableModeHostedSync(vm.bindCallableTypeArgs(f.Callables[pos], f.TypeArguments), ordered, allowInline, reentryHost, syncMode, linked)
			if chosen.Async && !startsTask && pos < len(f.Signatures) && f.Signatures[pos] != nil {
				return settleWrapperTask(result, err)
			}
			return result, err
		}
		// An async winner yields a Task; route it through the home-chunk BytecodeFunction so the worker runs on its own snapshot (the wrapper closure captures a shared vm and would race), matching the evaluator's post-selection async check.
		if chosen.Async && !syncMode && pos >= 0 && pos < len(f.Indices) {
			bf := runtime.BytecodeFunction{Module: f.Module, Index: f.Indices[pos], Async: true}
			return vm.startAsyncCallable(bf, args), nil
		}
		return vm.callCallableModeHostedSync(chosen, args, allowInline, reentryHost, syncMode, linked)
	case runtime.BytecodeFunction:
		if f.Raw {
			if caller := vm.callStateSource(reentryHost); len(caller.frames) > 0 {
				f.TypeBindings = mergedTypeBindings(f.TypeBindings, caller.frames[len(caller.frames)-1].typeBindings)
			}
		}
		// An async function invoked as a value/callback yields a Task (the worker runs the body synchronously via syncMode), matching the evaluator and the direct-call path. A raw value is a decorated function's original body, already inside the decorated call's Task.
		if f.Async && !f.Raw && !syncMode {
			return vm.startAsyncCallable(f, args), nil
		}
		if f.Module != vm.moduleName {
			// Cross-chunk function reference - the Index resolves
			// against the defining chunk's function table, not ours.
			// Includes entry-script values (Module=="") that crossed
			// into a stdlib sub-VM.
			if vm.moduleLoader == nil {
				return nil, fmt.Errorf("bytecode module loader is not configured")
			}
			caller := vm.receiverCaller(reentryHost)
			if f.Raw {
				caller = vm.rawReceiverCaller(reentryHost, f)
			}
			res, err := vm.moduleLoader.CallModuleFunction(f, vm.moduleCallArgs(args), caller)
			return res, vm.stitchHostedError(reentryHost, err)
		}
		if f.ParameterOnly {
			return vm.PrepareCollectionParameters(f, args)
		}
		if f.Raw {
			if vm.methodReceiverFuncs[f.Index] {
				receiver := vm.forwardedReceiver(reentryHost, f)
				if receiver == nil {
					return nil, fmt.Errorf("method receiver is not available")
				}
				args = append([]runtime.Value{receiver}, args...)
			}
			return vm.callFunctionBoundHosted(f.Index, args, f.TypeBindings, true, reentryHost, vm.linkIf(linked))
		}
		if len(f.TypeBindings) > 0 {
			return vm.callFunctionBoundHosted(f.Index, args, f.TypeBindings, false, nil, vm.linkIf(linked))
		}
		if allowInline && !vm.requiresCallSitePolymorphism {
			return vm.callBytecodeInline(f.Index, args)
		}
		return vm.callFunctionLinked(f.Index, args, vm.linkIf(linked))
	case runtime.BytecodeClosure:
		if !syncMode && !f.AsyncInline && f.Module == vm.moduleName && int(f.FunctionIndex) >= 0 && int(f.FunctionIndex) < len(vm.curMod.Chunk.Functions) && vm.curMod.Chunk.Functions[f.FunctionIndex].Async {
			return vm.startAsyncCallable(f, args), nil
		}
		if f.Module != vm.moduleName {
			// The closure was created in a different chunk - its
			// FunctionIndex resolves against that chunk's function
			// table, not ours. Route through the module loader so
			// the call dispatches in the right VM context. Includes
			// closures from the entry script (Module=="") that
			// crossed into a stdlib module-defined class method.
			if vm.moduleLoader == nil {
				return nil, fmt.Errorf("bytecode module loader is not configured")
			}
			res, err := vm.moduleLoader.CallModuleClosure(f, vm.moduleCallArgs(args), vm.receiverCaller(reentryHost))
			return res, vm.stitchHostedError(reentryHost, err)
		}
		if allowInline && f.TypeBindings == nil && !vm.requiresCallSitePolymorphism && int(f.FunctionIndex) >= 0 && int(f.FunctionIndex) < len(vm.curMod.Chunk.Functions) {
			if len(f.Upvalues) == 0 {
				return vm.callBytecodeInline(f.FunctionIndex, args)
			}
			if fn := &vm.curMod.Chunk.Functions[f.FunctionIndex]; int(fn.UpvalueCount) == len(f.Upvalues) && !fn.IsGenerator && !fn.Async {
				return vm.callClosureInline(f, args)
			}
		}
		constants, wrapper := invokeWrapper(f, args)
		res, err := vm.runWrapperHosted(constants, wrapper, false, reentryHost, nil, vm.linkIf(linked))
		return res, vm.stitchHostedError(reentryHost, err)
	case *runtime.Instance:
		constants, wrapper := invokeWrapper(f, args)
		res, err := vm.runWrapperHosted(constants, wrapper, false, reentryHost, nil, vm.linkIf(linked))
		return res, vm.stitchHostedError(reentryHost, err)
	case runtime.DecoratorTarget:
		if f.Callable != nil {
			return vm.callCallableModeHostedSync(f.Callable, args, allowInline, reentryHost, syncMode, linked)
		}
		return nil, fmt.Errorf("value is not callable")
	default:
		return nil, fmt.Errorf("value is not callable")
	}
}

// bridgeThroughHost runs a bridged call on host carrying this VM's decorated-call receiver, which is innermost in the chain.
func (vm *VM) bridgeThroughHost(f runtime.Function, host *VM, args []runtime.Value) (runtime.Value, error) {
	if host == vm || vm.forwardThis == nil {
		return f.BridgeInvoke(host, args)
	}
	previous, previousOwner := host.forwardThis, host.forwardOwner
	host.forwardThis, host.forwardOwner = vm.forwardThis, vm.forwardOwner
	defer func() {
		host.forwardThis, host.forwardOwner = previous, previousOwner
	}()
	return f.BridgeInvoke(host, args)
}

// receiverCaller is the VM a bridged cross-module call runs for; a bridge VM outside the invoking chain may be running another call concurrently.
func (vm *VM) receiverCaller(reentryHost *VM) *VM {
	state, source := vm.hostedState(reentryHost)
	if state == vm && vm.forwardThis == nil && source.forwardThis != nil {
		return reentryHost
	}
	return state
}

// rawReceiverCaller hosts raw body f for the in-chain VM holding f's own decorated call, if either does.
func (vm *VM) rawReceiverCaller(reentryHost *VM, f runtime.BytecodeFunction) *VM {
	state, _ := vm.hostedState(reentryHost)
	if source := vm.receiverSource(reentryHost, f); state == vm && source != vm && source.forwardThis != nil {
		return reentryHost
	}
	return state
}

// receiverSource prefers whichever in-chain VM is running f's own decorated call over the one hostedState picks.
func (vm *VM) receiverSource(reentryHost *VM, f runtime.BytecodeFunction) *VM {
	state, source := vm.hostedState(reentryHost)
	if state == vm && reentryHost != nil && reentryHost != vm {
		if receiverFor(vm, f) != nil {
			return vm
		}
		if receiverFor(reentryHost, f) != nil {
			return reentryHost
		}
	}
	return source
}

func (vm *VM) forwardedReceiver(reentryHost *VM, f runtime.BytecodeFunction) runtime.Value {
	return receiverFor(vm.receiverSource(reentryHost, f), f)
}

func (vm *VM) callStateSource(reentryHost *VM) *VM {
	state, _ := vm.hostedState(reentryHost)
	return state
}

// stitchHostedError leaves an error from a call hosted outside this VM's chain to the invoking side, which stitches its own frames.
func (vm *VM) stitchHostedError(reentryHost *VM, err error) error {
	if err == nil || vm.callStateSource(reentryHost) != vm {
		return err
	}
	return vm.stitchHofCallbackError(err)
}

// hostedState picks the VM whose call state a hosted bridged call reads and the VM whose forwarded receiver it uses, never reading a bridge VM outside the invoking chain.
func (vm *VM) hostedState(reentryHost *VM) (*VM, *VM) {
	if reentryHost == nil || reentryHost == vm {
		return vm, vm
	}
	if !vm.inHostChain(reentryHost) {
		return reentryHost, reentryHost
	}
	if vm.forwardThis != nil {
		return vm, vm
	}
	return vm, reentryHost
}

// inHostChain reports whether vm is suspended in reentryHost's synchronous call chain.
func (vm *VM) inHostChain(reentryHost *VM) bool {
	if !reentryHost.MayReach(vm.moduleID) {
		return false
	}
	for c := hostChainFrom(reentryHost); c.at != nil; c.next() {
		if c.at == vm {
			return true
		}
	}
	return false
}

func (vm *VM) CallFunction(index int64, args []runtime.Value) (runtime.Value, error) {
	return vm.callFunctionLinked(index, args, traceLink{sameGoroutine: true})
}

func (vm *VM) callFunctionLinked(index int64, args []runtime.Value, link traceLink) (runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.chunk.Functions) {
		return nil, fmt.Errorf("function index out of range")
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, err
	}
	wrapper := make([]Instruction, 0, len(args)+2)
	for i := range args {
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
	}
	wrapper = append(wrapper, Instruction{Op: OpCall, Operands: []int64{index, int64(len(args))}})
	wrapper = append(wrapper, Instruction{Op: OpReturn})
	return vm.runWrapper(args, wrapper, link)
}

// CallRawFunctionValue runs a function value's undecorated body, prepending the forwarded receiver when it is a decorated method's original body.
func (vm *VM) CallRawFunctionValue(f runtime.BytecodeFunction, args []runtime.Value) (runtime.Value, error) {
	if vm.methodReceiverFuncs[f.Index] {
		receiver := receiverFor(vm, f)
		if receiver == nil {
			receiver = receiverFor(vm.reentryHost, f)
		}
		if receiver == nil {
			return nil, fmt.Errorf("method receiver is not available")
		}
		args = append([]runtime.Value{receiver}, args...)
	}
	return vm.CallFunctionBound(f.Index, args, f.TypeBindings, true)
}

// InheritForwardThis carries the caller's decorated-method receiver onto a worker about to run code for it.
func (vm *VM) InheritForwardThis(caller *VM) {
	if caller != nil && vm.forwardThis == nil {
		vm.forwardThis, vm.forwardOwner = caller.forwardThis, caller.forwardOwner
	}
}

// ClearForwardThis drops a decorated-method receiver inherited from a caller.
func (vm *VM) ClearForwardThis() {
	vm.forwardThis, vm.forwardOwner = nil, receiverOwner{}
}

// CallFunctionFast enters a cross-module free function directly (no synthetic wrapper bytecode / derived call VM) when it is sync, undecorated, non-generator and non-raw; otherwise it falls back to the wrapper path with identical results.
func (vm *VM) CallFunctionFast(index int64, args []runtime.Value) (runtime.Value, error) {
	if literals := vm.pendingLiteralArgs; literals != nil {
		vm.pendingLiteralArgs = nil
		if index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) {
			vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[index], args, 0, literals, nil)
		}
	}
	if vm.directEntryEligible(index) {
		return vm.executeFunctionDirect(index, args)
	}
	return vm.callFunctionLinked(index, args, vm.wrapperLink())
}

func (vm *VM) directEntryEligible(index int64) bool {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if function.IsGenerator || function.Async {
		return false
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return false
	}
	_, decorated := vm.decoratedFuncs[index]
	return !decorated
}

// directRun holds the inline-run baselines a nested direct execution restores on exit; the handler baseline keeps a nested re-entry on a shared worker from unwinding into the enclosing execution's exception handlers.
type directRun struct {
	entryIP, exitDepth, traceBaseline       int
	traceHost                               *VM
	traceHostLine                           int
	traceHostOwned, suppressCleanup         bool
	decorated                               string
	handlerBaseline, deferBaseline          int
	entryHandlers, entryDefers, entryFrames int
}

// enterDirectRun returns by value so the per-callback path does not allocate a restore closure.
func (vm *VM) enterDirectRun() directRun {
	saved := directRun{
		entryIP: vm.runEntryIP, exitDepth: vm.runInlineExitDepth, traceBaseline: vm.traceFrameBaseline,
		traceHost: vm.traceHost, traceHostLine: vm.traceHostLine, traceHostOwned: vm.traceHostOwned, suppressCleanup: vm.runSuppressCleanup, decorated: vm.traceHostDecorated,
		handlerBaseline: vm.runHandlerBaseline, deferBaseline: vm.runDeferBaseline,
		entryHandlers: len(vm.exceptionHandlers), entryDefers: len(vm.defers), entryFrames: len(vm.frames),
	}
	vm.traceHostOwned = false
	vm.pendingReturn = returnSite{}
	vm.runHandlerBaseline = saved.entryHandlers
	vm.runDeferBaseline = saved.entryDefers
	return saved
}

// enterWorkerRun is enterDirectRun for a transient worker run, which never finishes the program.
func (vm *VM) enterWorkerRun() directRun {
	saved := vm.enterDirectRun()
	vm.runSuppressCleanup = true
	return saved
}

func (vm *VM) exitDirectRun(saved *directRun) {
	vm.runSuppressCleanup = saved.suppressCleanup
	vm.runEntryIP = saved.entryIP
	vm.runInlineExitDepth = saved.exitDepth
	vm.traceFrameBaseline = saved.traceBaseline
	vm.restoreTraceHost(saved.traceHost, saved.traceHostLine, saved.traceHostOwned)
	vm.setDecoratedRun(saved.decorated)
	vm.runHandlerBaseline = saved.handlerBaseline
	vm.runDeferBaseline = saved.deferBaseline
	vm.dropInlineRunFrames(saved.entryFrames)
	if len(vm.exceptionHandlers) > saved.entryHandlers {
		vm.exceptionHandlers = vm.exceptionHandlers[:saved.entryHandlers]
	}
	if len(vm.defers) > saved.entryDefers {
		vm.defers = vm.defers[:saved.entryDefers]
	}
}

// SetTraceCaller names the VM whose call enters this worker's next direct run, so that run's traces continue through the caller.
func (vm *VM) SetTraceCaller(caller *VM) {
	if caller != nil && caller != vm {
		vm.continueCallDepth(caller)
	} else {
		vm.setCallDepth(callDepthState{})
	}
	if caller == vm || caller != nil && int(caller.wrapperDepth.Load())+caller.linkedChildren > 0 && !caller.callsItself() {
		caller = nil
	}
	vm.pendingTraceHost = caller
}

// callsItself reports that a loader call naming vm comes from vm and not from a run suspended on it.
func (vm *VM) callsItself() bool {
	at := vm.liveActivation()
	return at.relays() || vm.inCompiledCode()
}

func (vm *VM) MarkTraceRoot() { vm.traceRoot = true }

func (vm *VM) takeTraceHost() *VM {
	host := vm.pendingTraceHost
	vm.pendingTraceHost = nil
	return host
}

func (vm *VM) setTraceHost(host *VM) {
	vm.traceHost, vm.traceHostOwned = host, host != nil
	vm.runBody = 0
	if host != nil {
		vm.traceHostLine = host.callSiteLine
		vm.setDecoratedRun(host.takeDecoratedCall())
		host.linkedChildren++
		vm.runBody = host.traceBody()
	}
}

func (vm *VM) restoreTraceHost(host *VM, line int, owned bool) {
	if vm.traceHostOwned {
		vm.traceHost.linkedChildren--
	}
	vm.traceHost, vm.traceHostLine, vm.traceHostOwned = host, line, owned
	vm.runBody = 0
	if host != nil {
		vm.runBody = host.traceBody()
	}
}

// traceLink continues a wrapper run's trace into the VM that launched it, suspended on the same goroutine.
type traceLink struct {
	host      *VM
	line      int
	decorated string
	// sameGoroutine reports that the launching VM is suspended until the run ends, whether or not it has a line to link.
	sameGoroutine bool
}

// wrapperLink must only run on this VM's own goroutine; a frameless VM links through the caller that entered it.
func (vm *VM) wrapperLink() traceLink {
	link := vm.peekWrapperLink()
	link.decorated = vm.takeDecoratedCall()
	link.sameGoroutine = true
	return link
}

// takeDecoratedCall names the decorated call that the run about to start is the wrapper of, if any.
func (vm *VM) takeDecoratedCall() string {
	if vm == nil || vm.decoratedCall == "" {
		return ""
	}
	name := vm.decoratedCall
	vm.decoratedCall = ""
	return name
}

func (vm *VM) setDecoratedRun(name string) {
	if name != "" || vm.traceHostDecorated != "" {
		vm.traceHostDecorated = name
	}
}

func (vm *VM) peekWrapperLink() traceLink {
	at := vm.liveActivation()
	line := at.line()
	if at.relays() && !vm.inCompiledCode() {
		var buffer [4]usedEntries
		walk := traceWalk{at: at, passed: callChain{used: buffer[:0]}}
		line = walk.caller()
	}
	if line == 0 {
		return traceLink{}
	}
	return traceLink{host: vm, line: line}
}

func (vm *VM) linkIf(linked bool) traceLink {
	if !linked {
		return traceLink{}
	}
	return vm.wrapperLink()
}

func (vm *VM) setTraceLink(link traceLink) {
	vm.traceHost, vm.traceHostLine, vm.traceHostOwned, vm.traceHostDecorated = link.host, link.line, true, link.decorated
	link.host.linkedChildren++
	vm.runBody = link.host.traceBody()
}

// executeFunctionDirect pushes the callee's frame directly on this idle, exclusively-owned worker VM and runs to completion, mirroring callBytecodeInline as the outermost run (cleanup fires once, matching the wrapper-callVM path). startFunction applies arg validation / defaults / variadic.
func (vm *VM) executeFunctionDirect(index int64, args []runtime.Value) (runtime.Value, error) {
	inPlace := vm.inPlaceEntry
	vm.inPlaceEntry = false
	function := &vm.curMod.Chunk.Functions[index]
	if len(args) > 0 {
		if replacement, ok := vm.methodPatchFor(function, args[0]); ok {
			return vm.callCallable(replacement, args)
		}
	}
	baseline := len(vm.frames)
	host := vm.takeTraceHost()
	saved := vm.enterWorkerRun()
	defer vm.exitDirectRun(&saved)
	entry := Instruction{Line: int32(vm.directEntryLine)}
	vm.directEntryLine = 0
	if inPlace {
		entry.Line = int32(vm.callSiteLine)
		if entry.Line == 0 {
			entry.Line = int32(vm.hofCallLine)
		}
	}
	nextIP, err := vm.startFunction(entry, 0, function, args, nil)
	if err != nil {
		return nil, err
	}
	vm.runEntryIP = nextIP + 1
	vm.runInlineExitDepth = baseline
	if inPlace {
		if err := vm.Run(); err != nil {
			return nil, vm.detachInPlaceCallers(err, baseline)
		}
	} else {
		vm.traceFrameBaseline = baseline
		vm.setTraceHost(host)
		if err := vm.Run(); err != nil {
			return nil, err
		}
	}
	result, perr := vm.popVM()
	if perr != nil {
		return nil, perr
	}
	return result.ToValue(), nil
}

// detachInPlaceCallers drops the caller frames an unlinked in-place fault captured, since the boundary that receives it appends them again.
func (vm *VM) detachInPlaceCallers(err error, entryFrames int) error {
	fault, ok := boundaryFaultToError(err)
	if !ok || fault.CallerLinked || fault.TraceSealed() {
		return err
	}
	callers, _ := vm.contractFramesBelow(entryFrames)
	own := len(fault.TraceFrames) - len(callers)
	if own <= 0 {
		return err
	}
	fault.TraceFrames = slices.Clone(fault.TraceFrames[:own])
	fault.TopLevelLine, fault.TopLevelSource = 0, runtime.FrameSource{}
	return vm.uncaughtThrowError(Instruction{Line: int32(fault.ErrorLine)}, fault)
}

// CallClosureFast enters a cross-module closure directly (no wrapper) when its function is sync, undecorated and non-generator; otherwise falls back to the wrapper/inline path with identical results.
func (vm *VM) CallClosureFast(closure runtime.BytecodeClosure, args []runtime.Value) (runtime.Value, error) {
	if literals := vm.pendingLiteralArgs; literals != nil {
		vm.pendingLiteralArgs = nil
		if index := closure.FunctionIndex; index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) {
			vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[index], args, len(closure.Upvalues), literals, nil)
		}
	}
	if vm.closureDirectEligible(closure) {
		return vm.executeClosureDirect(closure, args)
	}
	return vm.callCallable(closure, args)
}

func (vm *VM) closureDirectEligible(closure runtime.BytecodeClosure) bool {
	index := closure.FunctionIndex
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return false
	}
	function := &vm.curMod.Chunk.Functions[index]
	if function.IsGenerator || function.Async {
		return false
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return false
	}
	_, decorated := vm.decoratedFuncs[index]
	return !decorated
}

// executeClosureDirect pushes the closure's frame directly on this idle, exclusively-owned worker VM (startClosureFunction binds upvalues + type bindings) and runs to completion, mirroring executeFunctionDirect.
func (vm *VM) executeClosureDirect(closure runtime.BytecodeClosure, args []runtime.Value) (runtime.Value, error) {
	baseline := len(vm.frames)
	host := vm.takeTraceHost()
	saved := vm.enterWorkerRun()
	defer vm.exitDirectRun(&saved)
	nextIP, err := vm.startClosureFunction(Instruction{}, 0, closure, args)
	if err != nil {
		return nil, err
	}
	vm.runEntryIP = nextIP + 1
	vm.runInlineExitDepth = baseline
	vm.traceFrameBaseline = baseline
	vm.setTraceHost(host)
	if err := vm.Run(); err != nil {
		return nil, err
	}
	result, perr := vm.popVM()
	if perr != nil {
		return nil, perr
	}
	return result.ToValue(), nil
}

// runUndecorated runs a call that already went through any decorators, on a fresh task or generator worker.
func (vm *VM) runUndecorated(index int64, args []runtime.Value, bindings map[string]string) (runtime.Value, error) {
	if len(bindings) == 0 {
		return vm.callFunctionRawHosted(index, args, nil, vm.wrapperLink())
	}
	return vm.CallFunctionBound(index, args, bindings, true)
}

func (vm *VM) CallFunctionRaw(index int64, args []runtime.Value) (runtime.Value, error) {
	return vm.callFunctionRawHosted(index, args, nil, vm.wrapperLink())
}

func (vm *VM) callFunctionRawHosted(index int64, args []runtime.Value, reentryHost *VM, link traceLink) (runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.chunk.Functions) {
		return nil, fmt.Errorf("function index out of range")
	}
	wrapper := make([]Instruction, 0, len(args)+2)
	for i := range args {
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
	}
	wrapper = append(wrapper, Instruction{Op: OpCallBody, Operands: []int64{index, int64(len(args))}})
	wrapper = append(wrapper, Instruction{Op: OpReturn})
	return vm.runWrapperHosted(args, wrapper, false, reentryHost, nil, link)
}

func (vm *VM) CallClosure(closure runtime.BytecodeClosure, args []runtime.Value) (runtime.Value, error) {
	return vm.callCallable(closure, args)
}

func (vm *VM) ReflectConstructorsForChunkClass(class runtime.BytecodeClass) (runtime.Value, error) {
	return vm.reflectConstructors(class)
}

func (vm *VM) ReflectFieldsForChunkClass(class runtime.BytecodeClass) (runtime.Value, error) {
	return vm.reflectFieldsResult(class, runtime.ClassMetadata{})
}

func (vm *VM) collectChunkClasses(chunk Chunk) []runtime.Value {
	out := make([]runtime.Value, 0, len(chunk.Classes))
	for i, classInfo := range chunk.Classes {
		out = append(out, vm.bytecodeClassFromInfo(classInfo, int64(i)))
	}
	return out
}

func dedupeClassValues(values []runtime.Value) []runtime.Value {
	seen := map[string]bool{}
	out := make([]runtime.Value, 0, len(values))
	for _, v := range values {
		if bc, ok := v.(runtime.BytecodeClass); ok {
			key := bc.Module + "." + bc.Name
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, v)
	}
	return out
}

// DeserializeIntoChunkClass is the public entry the moduleLoader uses
// to deserialize a class declared in this VM's chunk. It bypasses the
// cross-module dispatch in deserializeIntoClass (we are already on the
// right VM) and goes straight to the local logic.
func (vm *VM) DeserializeIntoChunkClass(class runtime.BytecodeClass, value runtime.Value, typeArgs []string, budget *runtime.ExponentBudget) (runtime.Value, error) {
	if class.Index < 0 || int(class.Index) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("deserialize %s: class index out of range", class.Name)
	}
	classInfo := &vm.chunk.Classes[class.Index]
	if indices, name, ok := vm.lookupStaticDunder(classInfo, "__deserialize", "__deserialize__"); ok && len(indices) > 0 {
		args := []runtime.Value{value}
		functionIndex, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(name), indices, args, 0)
		if err != nil {
			return nil, fmt.Errorf("deserialize %s: %w", class.Name, err)
		}
		return vm.CallFunctionRaw(functionIndex, args)
	}
	if result, found, err := vm.deserializeViaInheritedFactory(class, value); found || err != nil {
		return result, err
	}
	dict, ok := value.(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("deserialize %s: expected dict, got %s", class.Name, value.TypeName())
	}
	inherited := runtime.InheritedFields(vm.RuntimeClassValue(class.Index))
	infos := vm.boundFieldTypeInfos(class, typeArgs)
	if len(classInfo.ConstructorIndices) == 0 {
		var err error
		dict, err = native.HydrateNestedClassFields(class.Name, infos, dict, vm.resolveConversionType, vm.deserializeIntoClass, budget)
		if err != nil {
			return nil, err
		}
		v, err := vm.ConstructClassWithTypeArgs(class.Index, nil, typeArgs)
		if err != nil {
			return nil, err
		}
		instance, ok := v.(*runtime.Instance)
		if !ok {
			return v, nil
		}
		boundTypes := native.BoundTypes(infos)
		set := func(name, declared string) error {
			if bound, ok := boundTypes[name]; ok {
				declared = bound
			}
			entry, hit := dict.GetEntry(native.DictKey(runtime.String{Value: name}))
			if !hit {
				return nil
			}
			value := entry.Value
			if declared != "" {
				converted, err := native.ConvertParsedNumbers(value, declared, budget)
				if err != nil {
					return err
				}
				value = converted
			}
			if msg, ok := vm.checkFieldWrite(instance, name, &value); !ok {
				return runtime.ClassifiedError{Class: "TypeError", Message: msg}
			}
			instance.SetField(name, value)
			return nil
		}
		for i, name := range classInfo.FieldNames {
			declared := ""
			if i < len(classInfo.FieldCheckTypes) {
				declared = classInfo.FieldCheckTypes[i]
			}
			if err := set(name, declared); err != nil {
				return nil, err
			}
		}
		for _, extra := range vm.interfaceExtraFields[class.Index] {
			if err := set(extra.name, extra.check); err != nil {
				return nil, err
			}
		}
		for _, field := range inherited {
			if err := set(field.Name, field.TypeName); err != nil {
				return nil, err
			}
		}
		return instance, nil
	}
	ctorIndex := classInfo.ConstructorIndices[0]
	if ctorIndex < 0 || int(ctorIndex) >= len(vm.chunk.Functions) {
		return nil, fmt.Errorf("deserialize %s: constructor index out of range", class.Name)
	}
	data := &native.ConstructorData{ClassName: class.Name, Fields: infos, Resolve: vm.resolveConversionType, Deserialize: vm.deserializeIntoClass, Budget: budget}
	args, err := vm.deserializeConstructorArgs(data, class, &vm.chunk.Functions[ctorIndex], dict, classTypeArgBindings(classInfo.TypeParameters, typeArgs))
	if err != nil {
		return nil, err
	}
	return data.Constructed(vm.ConstructClassWithTypeArgs(class.Index, args, typeArgs))
}

// deserializeConstructorArgs binds dict keys to constructor parameters by declared name, filling defaults and spreading a variadic list.
func (vm *VM) deserializeConstructorArgs(data *native.ConstructorData, class runtime.BytecodeClass, ctor *FunctionInfo, dict runtime.Dict, bindings map[string]string) ([]runtime.Value, error) {
	err := data.Rest(dict, func(name string) bool {
		for i := ctor.receiverOffset(); i < len(ctor.ParamNames); i++ {
			if ctor.displayParamName(i) == name {
				return true
			}
		}
		return false
	})
	if err != nil {
		return nil, err
	}
	args := make([]runtime.Value, 0, len(ctor.ParamNames))
	for i := ctor.receiverOffset(); i < len(ctor.ParamNames); i++ {
		paramName := ctor.displayParamName(i)
		paramType := ""
		if i < len(ctor.ParamTypes) {
			paramType = vm.expandTypeAliases(ctor.ParamTypes[i])
		}
		variadic := ctor.Variadic && i == len(ctor.ParamNames)-1
		entry, ok := native.LookupDictEntry(dict, runtime.String{Value: paramName})
		if ok && !variadic && len(bindings) == 0 {
			if value, done, err := data.Direct(paramName, paramType, entry.Value); err != nil {
				return nil, err
			} else if done {
				args = append(args, value)
				continue
			}
		}
		if ok {
			target := native.ClassFieldInfo{Name: paramName, Type: paramType, Declaring: class}
			if len(bindings) > 0 {
				target = native.BindFieldTypes([]native.ClassFieldInfo{target}, bindings, vm.castTypeRef)[0]
			}
			accepts := func(value runtime.Value) bool {
				if paramType == "" {
					return true
				}
				_, fits := vm.paramMismatchMessage(ctor, i, value, ctor.matchTypeParams, bindings)
				return fits
			}
			if variadic {
				spread, err := data.VariadicArguments(target, entry.Value, accepts)
				if err != nil {
					return nil, err
				}
				args = append(args, spread...)
				continue
			}
			converted, err := data.Argument(target, entry.Value, accepts)
			if err != nil {
				return nil, err
			}
			args = append(args, converted)
			continue
		}
		if variadic {
			continue
		}
		if i < len(ctor.DefaultConstants) && ctor.DefaultConstants[i] >= 0 && int(ctor.DefaultConstants[i]) < len(vm.chunk.Constants) {
			args = append(args, cloneContainerDefault(vm.chunk.Constants[ctor.DefaultConstants[i]]))
			continue
		}
		return nil, fmt.Errorf("deserialize %s: missing field %q", data.ClassName, paramName)
	}
	return args, nil
}

// stageTypeArgsAsBindings zips positional explicit `<TypeArgs>` against
// the class's declared type parameters and stages the result in
// vm.pendingTypeBindings for the construction path to consume.
func (vm *VM) stageTypeArgsAsBindings(classIndex int64, typeArgs []string) {
	if len(typeArgs) == 0 || classIndex < 0 || int(classIndex) >= len(vm.chunk.Classes) {
		return
	}
	if bindings := classTypeArgBindings(vm.chunk.Classes[classIndex].TypeParameters, typeArgs); len(bindings) > 0 {
		vm.pendingTypeBindings = bindings
	}
}

func classTypeArgBindings(params, typeArgs []string) map[string]string {
	if len(params) == 0 || len(typeArgs) == 0 {
		return nil
	}
	bindings := map[string]string{}
	for i, name := range params {
		if i >= len(typeArgs) {
			break
		}
		if typeArgs[i] != "" {
			bindings[name] = typeArgs[i]
		}
	}
	return bindings
}

// constructOperands hands a chosen constructor to the VM that runs the wrapper.
func (vm *VM) constructOperands(index int64, argc int) []int64 {
	operands := []int64{index, int64(argc)}
	if vm.chosenOverload > 0 {
		operands = append(operands, vm.chosenOverload-1)
		vm.chosenOverload = 0
	}
	return operands
}

// ConstructClassWithTypeArgs embeds the bindings in the wrapper itself:
// runWrapper executes on a pooled callVM, so staging this VM's
// pendingTypeBindings would never reach the executing VM.
func (vm *VM) ConstructClassWithTypeArgs(index int64, args []runtime.Value, typeArgs []string) (runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	params := vm.chunk.Classes[index].TypeParameters
	if len(typeArgs) == 0 || len(params) == 0 {
		return vm.ConstructClass(index, args)
	}
	extended := make([]runtime.Value, 0, len(args)+len(params)*2)
	extended = append(extended, args...)
	plant := []int64{0}
	count := int64(0)
	for i, name := range params {
		if i >= len(typeArgs) {
			break
		}
		if typeArgs[i] == "" {
			continue
		}
		plant = append(plant, int64(len(extended)))
		extended = append(extended, runtime.String{Value: name})
		plant = append(plant, int64(len(extended)))
		extended = append(extended, runtime.String{Value: typeArgs[i]})
		count++
	}
	if count == 0 {
		return vm.ConstructClass(index, args)
	}
	plant[0] = -count
	wrapper := make([]Instruction, 0, len(args)+3)
	for i := range args {
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
	}
	wrapper = append(wrapper, Instruction{Op: OpPlantCallTypeBindings, Operands: plant})
	wrapper = append(wrapper, Instruction{Op: OpConstructClass, Operands: vm.constructOperands(index, len(args))})
	wrapper = append(wrapper, Instruction{Op: OpReturn})
	return vm.runWrapper(extended, wrapper, traceLink{sameGoroutine: true})
}

// ConstructClassFast constructs a cross-module class by directly running OpConstructClass + the constructor frame on the exclusive worker VM (no synthetic wrapper bytecode / derived call VM), for a non-decorated class; decorated classes fall back to the wrapper path.
func (vm *VM) ConstructClassFast(index int64, args []runtime.Value, typeArgs []string) (runtime.Value, error) {
	if index >= 0 && int(index) < len(vm.curMod.Chunk.Classes) {
		if err := vm.ensureCallableDecorators(); err == nil {
			if _, decorated := vm.decoratedClasses[index]; !decorated {
				return vm.executeConstructDirect(index, args, typeArgs)
			}
		}
	}
	return vm.ConstructClassWithTypeArgs(index, args, typeArgs)
}

// ConstructClassFastNamed selects the constructor overload and orders named/positional args against the home chunk, then constructs through the shared positional path.
func (vm *VM) ConstructClassFastNamed(index int64, args []runtime.Value, names []string, typeArgs []string) (runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	classInfo := &vm.curMod.Chunk.Classes[index]
	if len(classInfo.ConstructorIndices) == 0 {
		if vm.classExtendsBuiltinError(classInfo) {
			if err := runtime.ErrorMessageNames(classInfo.Name, names); err != nil {
				return nil, err
			}
			return vm.ConstructClassFast(index, args, typeArgs)
		}
		if len(args) > 0 {
			return nil, fmt.Errorf("%s constructor expects no arguments", classInfo.Name)
		}
		return vm.ConstructClassFast(index, args, typeArgs)
	}
	ordered, err := vm.bindConstructorNames(Instruction{}, plainOverload(classInfo.Name), classInfo.ConstructorIndices, args, names, nil, vm.takeLiterals(), classTypeArgBindings(classInfo.TypeParameters, typeArgs))
	if err != nil {
		return nil, err
	}
	return vm.ConstructClassFast(index, ordered, typeArgs)
}

// applyPendingLiterals types an adopted int-literal mask against the candidate overloads, converting args in place.
func (vm *VM) applyPendingLiterals(name string, indices []int64, args []runtime.Value, paramOffset int, types typeLookup) {
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if literals == nil || len(indices) == 0 {
		return
	}
	_, _ = vm.selectRuntimeFunctionLiterals(Instruction{}, plainOverload(name), indices, args, paramOffset, literals, types)
}

// applyMethodLiterals is applyPendingLiterals for a method that is selected again from args, which leaves literals that settle a tie pending.
func (vm *VM) applyMethodLiterals(name string, indices []int64, args []runtime.Value, paramOffset int, types typeLookup) {
	literals := vm.pendingLiteralArgs
	if literals == nil || tiedLiterals(literals, len(args)) {
		return
	}
	if index, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(name), indices, args, paramOffset); err == nil {
		vm.pendingLiteralArgs = nil
		function := &vm.curMod.Chunk.Functions[index]
		vm.typeLiteralArgs(function, args, paramOffset, literals, vm.lookUpTypes(types, function))
	}
}

// handOffLiterals stages literals for the next loader call and returns the reset for a handoff no callee adopted.
func (vm *VM) handOffLiterals(literals []bool) func() {
	vm.literalHandoff = literals
	return func() { vm.literalHandoff = nil }
}

// takeLiterals is the literal mask of the call being bound, adopted from another module or staged by this one.
func (vm *VM) takeLiterals() []bool {
	literals := vm.pendingLiteralArgs
	if literals == nil {
		literals = vm.literalHandoff
	}
	vm.pendingLiteralArgs, vm.literalHandoff = nil, nil
	return literals
}

// AdoptLiteralArgs moves the int-literal argument mask a caller handed off for a cross-module call onto this home VM, so the next fast call types those arguments as a same-module call would.
func (vm *VM) AdoptLiteralArgs(caller *VM) {
	if caller == nil {
		return
	}
	vm.pendingLiteralArgs = caller.literalHandoff
	caller.literalHandoff = nil
	site := caller.pendingReturn
	caller.pendingReturn = returnSite{}
	vm.pendingReturn = site
	vm.pendingClassLabel = caller.classLabelHandoff
	caller.classLabelHandoff = ""
}

func (vm *VM) takeClassLabel(className string) string {
	label := vm.pendingClassLabel
	vm.pendingClassLabel = ""
	if label == "" {
		return className
	}
	return label
}

type inheritedStaticCaller interface {
	CallModuleStaticMethodAs(module, className, methodName string, args []runtime.Value, names []string, caller *VM) (runtime.Value, bool, error)
}

// callInheritedStatic runs a static declared on a cross-module ancestor of the class named label, which overload errors then name.
func (vm *VM) callInheritedStatic(module, parent, name, label string, args []runtime.Value, names []string) (runtime.Value, bool, error) {
	if loader, ok := vm.moduleLoader.(inheritedStaticCaller); ok {
		vm.classLabelHandoff = label
		defer func() { vm.classLabelHandoff = "" }()
		return loader.CallModuleStaticMethodAs(module, parent, name, args, names, vm)
	}
	if len(names) > 0 {
		return nil, false, nil
	}
	return vm.moduleLoader.CallModuleStaticMethodByName(module, parent, name, args, vm)
}

// CallOverloadedFast selects a positional overload against the home chunk and calls it; displayName carries the call-site-qualified name for selection errors. An async winner yields a Task unless the caller is already inside an async worker.
func (vm *VM) CallOverloadedFast(indices []int64, displayName string, args []runtime.Value, caller *VM, providedTypeArgs ...[]string) (runtime.Value, error) {
	typeArgs := []string(nil)
	if len(providedTypeArgs) > 0 {
		typeArgs = providedTypeArgs[0]
	}
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	index, err := vm.selectRuntimeFunctionLiterals(Instruction{}, plainOverload(displayName), indices, args, 0, literals, nil, typeArgs)
	if err != nil {
		return nil, err
	}
	fn := &vm.curMod.Chunk.Functions[index]
	bound := vm.bindCallTypeArgs(runtime.BytecodeFunction{Module: vm.moduleName, Index: index, Name: fn.Name, TypeParameters: fn.TypeParameters, Async: fn.Async}, typeArgs)
	if vm.overloadWinnerAsync(index, caller) {
		return vm.startAsyncCallable(bound, args), nil
	}
	return vm.CallFunctionBound(index, args, bound.TypeBindings, false)
}

// CallOverloadedFastNamed orders named/positional args and selects a matching overload against the home chunk, then calls it.
func (vm *VM) CallOverloadedFastNamed(indices []int64, displayName string, args []runtime.Value, names []string, caller *VM, providedTypeArgs ...[]string) (runtime.Value, error) {
	vm.takeNamedLiterals(indices, 0, args, names, nil)
	typeArgs := []string(nil)
	if len(providedTypeArgs) > 0 {
		typeArgs = providedTypeArgs[0]
	}
	index, ordered, err := vm.selectRuntimeNamedFunction(Instruction{}, plainOverload(displayName), indices, args, names, 0, typeArgs)
	if err != nil {
		return nil, err
	}
	fn := &vm.curMod.Chunk.Functions[index]
	bound := vm.bindCallTypeArgs(runtime.BytecodeFunction{Module: vm.moduleName, Index: index, Name: fn.Name, TypeParameters: fn.TypeParameters, Async: fn.Async}, typeArgs)
	if vm.overloadWinnerAsync(index, caller) {
		return vm.startAsyncCallable(bound, ordered), nil
	}
	return vm.CallFunctionBound(index, ordered, bound.TypeBindings, false)
}

// overloadWinnerAsync reports whether the selected home-chunk overload runs as a Task: async and the caller is not already inside an async worker.
func (vm *VM) overloadWinnerAsync(index int64, caller *VM) bool {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) || !vm.curMod.Chunk.Functions[index].Async {
		return false
	}
	return caller == nil || !caller.syncMode
}

// executeConstructDirect builds the instance + runs its constructor directly on this idle, exclusively-owned worker VM. constructClassWithArgs pushes a constructor frame (run it) or leaves the instance/result on the stack (no-ctor); detect via the frame depth.
func (vm *VM) executeConstructDirect(index int64, args []runtime.Value, typeArgs []string) (runtime.Value, error) {
	baseline := len(vm.frames)
	host := vm.takeTraceHost()
	saved := vm.enterWorkerRun()
	defer vm.exitDirectRun(&saved)
	// Field defaults and an inherited constructor run before this class has a frame.
	vm.traceFrameBaseline = baseline
	vm.setTraceHost(host)
	vm.stageTypeArgsAsBindings(index, typeArgs)
	nextIP, err := vm.constructClassWithArgs(Instruction{}, 0, index, args, false)
	if err != nil {
		return nil, err
	}
	if len(vm.frames) > baseline {
		vm.runEntryIP = nextIP + 1
		vm.runInlineExitDepth = baseline
		if err := vm.Run(); err != nil {
			return nil, err
		}
	}
	result, perr := vm.popVM()
	if perr != nil {
		return nil, perr
	}
	return result.ToValue(), nil
}

func (vm *VM) ConstructClass(index int64, args []runtime.Value) (runtime.Value, error) {
	return vm.constructClassLinked(index, args, traceLink{sameGoroutine: true})
}

func (vm *VM) constructClassLinked(index int64, args []runtime.Value, link traceLink) (runtime.Value, error) {
	if index < 0 || int(index) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	wrapper := make([]Instruction, 0, len(args)+2)
	for i := range args {
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
	}
	wrapper = append(wrapper, Instruction{Op: OpConstructClass, Operands: vm.constructOperands(index, len(args))})
	wrapper = append(wrapper, Instruction{Op: OpReturn})
	return vm.runWrapper(args, wrapper, link)
}

// CallMethodAs invokes `name` on `instance` using the supplied
// className to locate the method definition. Used by cross-module
// parent dispatch where the subclass instance is declared in
// another chunk: `instance.Class.Name` would point at the subclass,
// which doesn't exist in the parent module's chunk.
// CallMethodAsNamed binds named arguments against className's method (following a parent into its own module) and then calls it positionally.
func (vm *VM) CallMethodAsNamed(className string, instance *runtime.Instance, name string, args []runtime.Value, names []string, fromSpread []bool) (runtime.Value, error) {
	written := vm.takeClassLabel("")
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return nil, fmt.Errorf("unknown class %s", className)
	}
	var indices []int64
	if name == className {
		indices, ok = classInfo.ConstructorIndices, len(classInfo.ConstructorIndices) > 0
		if !ok {
			if !vm.classExtendsBuiltinError(classInfo) {
				return nil, fmt.Errorf("%s constructor does not accept named arguments", className)
			}
			if err := runtime.ErrorMessageNames(className, names); err != nil {
				return nil, err
			}
			return vm.CallMethodAs(className, instance, name, args)
		}
	} else {
		indices, ok = vm.lookupMethod(classInfo, name)
	}
	var literals []bool
	if ok {
		literals = vm.takeLiterals()
		if name != className {
			if len(literals) > 0 {
				literals = vm.literalTie(classInfo, indices, overloadCall{name: name, args: args, names: names, literals: literals, site: vm.returnSiteOf(Instruction{})})
			}
			if result, ferr, foreign := vm.callForeignTakingNamed(classInfo, indices, instance, name, args, names, fromSpread, literals); foreign {
				return result, ferr
			}
		}
	}
	if !ok {
		vm.classLabelHandoff = written
		result, handled, err := vm.callInterfaceDefaultAs(className, instance, name, args, names)
		vm.classLabelHandoff = ""
		if handled {
			return result, err
		}
		if module, parentClass, mok := vm.crossModuleBoundary(classInfo); mok && vm.moduleLoader != nil {
			if _, lerr := vm.moduleLoader.LoadModule(module, module); lerr == nil {
				vm.literalHandoff = vm.pendingLiteralArgs
				vm.pendingLiteralArgs = nil
				vm.classLabelHandoff = written
				defer func() { vm.classLabelHandoff = "" }()
				return vm.moduleLoader.CallParentInModuleNamed(module, parentClass, name, instance, args, names, fromSpread, vm)
			}
		}
		return nil, &runtime.MethodNotFoundError{Class: className, Method: name}
	}
	label := plainOverload(name)
	if name != className {
		label = receiverOverload(instance, name)
		if written != "" {
			label.class = written
		}
	}
	var types typeLookup = receiverTypes{instance}
	if name == className {
		if written := vm.parentTypeBindings(classInfo, instance); len(written) > 0 {
			types = boundNames(written)
			indices = vm.keepBoundFits(indices, args, names, fromSpread, written)
		}
	}
	index, ordered, err := vm.selectNamedOrSpread(Instruction{}, label, indices, args, names, fromSpread, literals, types)
	if err != nil {
		if result, ferr, foreign := vm.callForeignNamedOverload(classInfo, instance, name, args, names, fromSpread); foreign {
			return result, ferr
		}
		return nil, err
	}
	if name != className {
		return vm.runMethod(index, instance, ordered)
	}
	vm.chosenOverload = index + 1
	return vm.CallMethodAs(className, instance, name, ordered)
}

// constructParentWithoutConstructor runs parent(args) into a class without its own constructor; an error class takes the optional message there as it does when constructed.
func (vm *VM) constructParentWithoutConstructor(classInfo *ClassInfo, instance *runtime.Instance, args []runtime.Value) error {
	var message runtime.String
	var given bool
	if vm.classExtendsBuiltinError(classInfo) {
		var err error
		if message, given, err = runtime.ErrorMessageArg(classInfo.Name, args); err != nil {
			return err
		}
	} else if len(args) > 0 {
		return fmt.Errorf("%s constructor expects no arguments", classInfo.Name)
	}
	if err := vm.constructAbove(classInfo, instance, 0, false); err != nil {
		return err
	}
	if given {
		instance.SetErrorMessage(message.Value)
	}
	return nil
}

func (vm *VM) CallMethodAs(className string, instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, error) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return nil, fmt.Errorf("unknown class %s", className)
	}
	written := vm.takeClassLabel("")
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	isConstructor := name == className
	chosen := vm.chosenOverload
	vm.chosenOverload = 0
	var indices []int64
	if !isConstructor {
		indices, ok = vm.lookupMethod(classInfo, name)
	}
	if !ok || isConstructor {
		if isConstructor {
			indices = append([]int64(nil), classInfo.ConstructorIndices...)
			if len(indices) == 0 {
				return runtime.Null{}, vm.constructParentWithoutConstructor(classInfo, instance, args)
			}
			if chosen > 0 {
				indices = []int64{chosen - 1}
			}
		} else {
			vm.classLabelHandoff = written
			result, handled, err := vm.callInterfaceDefaultLiterals(className, instance, name, args, literals)
			vm.classLabelHandoff = ""
			if handled {
				return result, err
			}
			if module, parentClass, mok := vm.crossModuleBoundary(classInfo); mok && vm.moduleLoader != nil {
				if _, lerr := vm.moduleLoader.LoadModule(module, module); lerr == nil {
					defer vm.handOffLiterals(literals)()
					vm.classLabelHandoff = written
					defer func() { vm.classLabelHandoff = "" }()
					return vm.moduleLoader.CallParentInModule(module, parentClass, name, instance, args, vm)
				}
			}
			return nil, &runtime.MethodNotFoundError{Class: className, Method: name}
		}
	}
	if !isConstructor {
		if len(literals) > 0 {
			literals = vm.literalTie(classInfo, indices, overloadCall{name: name, args: args, literals: literals, site: vm.returnSiteOf(Instruction{})})
		}
		if result, ferr, foreign := vm.callForeignOverload(Instruction{}, classInfo, indices, instance, name, args, literals); foreign {
			return result, ferr
		}
	}
	label := plainOverload(name)
	if !isConstructor {
		label = receiverOverload(instance, name)
		if written != "" {
			label.class = written
		}
	}
	if !isConstructor {
		functionIndex, err := vm.selectRuntimeFunctionLiterals(Instruction{}, label, indices, args, 1, literals, receiverTypes{instance})
		if err != nil {
			return nil, err
		}
		return vm.runMethod(functionIndex, instance, args)
	}
	bindings := vm.parentTypeBindings(classInfo, instance)
	functionIndex, err := vm.selectParentConstructor(Instruction{}, className, indices, args, literals, bindings, instance.BindingsInClass(vm.moduleName, className))
	if err != nil {
		return nil, err
	}
	if len(bindings) > 0 {
		if msg, ok := vm.settleConstructorArgs(functionIndex, args, bindings); !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: msg}
		}
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, err
	}
	if decorated, ok := vm.decoratedFunc(functionIndex); ok {
		if err := vm.runDecoratedConstructor(classInfo, functionIndex, decorated, args, instance, 0); err != nil {
			return nil, vm.restampDecoratedError(err, vm.chunk.Functions[functionIndex].Name)
		}
		return runtime.Null{}, nil
	}
	return vm.callConstructorBound(functionIndex, append([]runtime.Value{instance}, args...), bindings)
}

// missingInstanceClass reports a native module class, which has no bytecode class, as lacking the method rather than as unknown.
func missingInstanceClass(instance *runtime.Instance, name string) error {
	if native.IsNativeModule(instance.Class.Module) {
		return &runtime.MethodNotFoundError{Class: instance.Class.Name, Method: name}
	}
	return fmt.Errorf("unknown class %s", instance.Class.Name)
}

func (vm *VM) CallMethod(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, error) {
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	// Only a foreign-class instance dispatches via the trampoline wrapper; a local instance resolves directly (the wrapper routes cross-module to the loader, so using it on the instance's own module VM would recurse).
	if instance.Class.Module != vm.moduleName {
		if nativeMethods := instance.Class.Methods[strings.ToLower(name)]; len(nativeMethods) > 0 && nativeMethods[0].Native != nil {
			result, err := vm.callNativeMethod(nativeMethods[0], instance, args)
			return result, bridgedError(err)
		}
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		if instance.Class.Module != vm.moduleName && vm.moduleLoader != nil {
			defer vm.handOffLiterals(literals)()
			result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, name, instance, args, vm)
			return result, bridgedError(err)
		}
		return nil, missingInstanceClass(instance, name)
	}
	indices, ok := vm.lookupMethod(classInfo, name)
	if !ok {
		if result, handled, derr := vm.callInterfaceDefaultLiterals(classInfo.Name, instance, name, args, literals); handled {
			return result, derr
		}
		if module, parentClass, mok := vm.crossModuleBoundary(classInfo); mok && vm.moduleLoader != nil {
			if _, lerr := vm.moduleLoader.LoadModule(module, module); lerr == nil {
				restore := vm.handOffLiterals(literals)
				result, err := vm.moduleLoader.CallParentInModule(module, parentClass, name, instance, args, vm)
				restore()
				var notFound *runtime.MethodNotFoundError
				if err == nil || !errors.As(err, &notFound) {
					return result, bridgedError(err)
				}
			}
		}
		if vm.inheritsBuiltinErrorMethodIn(classInfo, instance, name) {
			result, _, err := native.ErrorInstanceMethod(instance, name, args)
			return result, err
		}
		return nil, &runtime.MethodNotFoundError{Class: instance.Class.Name, Method: name}
	}
	if len(literals) > 0 {
		literals = vm.literalTie(classInfo, indices, overloadCall{name: name, args: args, literals: literals, site: vm.returnSiteOf(Instruction{})})
	}
	if result, ferr, foreign := vm.callForeignOverload(Instruction{}, classInfo, indices, instance, name, args, literals); foreign {
		return result, ferr
	}
	functionIndex, err := vm.selectRuntimeFunctionLiterals(Instruction{}, receiverOverload(instance, name), indices, args, 1, literals, receiverTypes{instance})
	if err != nil {
		return nil, err
	}
	return vm.runMethod(functionIndex, instance, args)
}

// runMethod runs the method chosen for a call on instance, through its decorators.
func (vm *VM) runMethod(functionIndex int64, instance *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, err
	}
	if decorated, ok := vm.decoratedFunc(functionIndex); ok {
		if vm.chunk.Functions[functionIndex].Async && !vm.syncMode {
			return vm.startDecoratedAsync(decorated, args, instance, functionIndex, vm.chunk.Functions[functionIndex].Name), nil
		}
		result, err := vm.callDecoratedMethod(functionIndex, decorated, args, instance)
		if err != nil {
			err = vm.restampDecoratedError(err, vm.chunk.Functions[functionIndex].Name)
		}
		return result, err
	}
	callArgs := append([]runtime.Value{instance}, args...)
	if task, ok := vm.startAsyncMethod(functionIndex, callArgs); ok {
		return task, nil
	}
	return vm.callFunctionLinked(functionIndex, callArgs, vm.wrapperLink())
}

// CallMethodFast enters a cross-module instance method directly (no method-wrapper / derived call VM) when it resolves to a sync, undecorated, non-generator method; otherwise it falls back to CallMethod (wrapper, decorators, cross-module-parent / interface-default resolution).
func (vm *VM) CallMethodFast(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, error) {
	if result, err, handled := vm.hostedMethodCall(instance, name, args); handled {
		return result, err
	}
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok && !vm.hasForeignAncestor(classInfo) {
		if indices, ok := vm.lookupMethod(classInfo, name); ok {
			vm.applyMethodLiterals(name, indices, args, 1, receiverTypes{instance})
		}
	}
	if vm.pendingLiteralArgs != nil {
		return vm.CallMethod(instance, name, args)
	}
	if idx, ok := vm.methodDirectIndex(instance, name, args); ok {
		return vm.executeFunctionDirect(idx, receiverArgs(instance, args))
	}
	return vm.CallMethod(instance, name, args)
}

// CallMethodTyped selects in the declaring chunk before handing bindings to the body.
func (vm *VM) CallMethodTyped(instance *runtime.Instance, name string, args []runtime.Value, names []string, types []string) (runtime.Value, error) {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return nil, missingInstanceClass(instance, name)
	}
	indices, ok := vm.lookupMethod(classInfo, name)
	if !ok {
		return nil, &runtime.MethodNotFoundError{Class: instance.Class.Name, Method: name}
	}
	if len(names) == 0 {
		if result, ferr, foreign := vm.callForeignOverload(Instruction{}, classInfo, indices, instance, name, args, nil); foreign {
			return result, ferr
		}
	}
	var index int64
	var err error
	if len(names) > 0 {
		index, args, err = vm.selectNamedLiterals(Instruction{}, receiverOverload(instance, name), indices, args, names, vm.takeLiterals(), 1, receiverTypes{instance}, types)
	} else {
		index, err = vm.selectRuntimeFunctionLiterals(Instruction{}, receiverOverload(instance, name), indices, args, 1, vm.takeLiterals(), receiverTypes{instance}, types)
	}
	if err != nil {
		return nil, err
	}
	return vm.CallBoundMethodValue(instance, index, args, nil, types)
}

// CallMethodTypedAs calls className's own or inherited method on an instance of a descendant with written type arguments.
func (vm *VM) CallMethodTypedAs(className string, instance *runtime.Instance, name string, args []runtime.Value, names, types []string) (runtime.Value, error) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return nil, fmt.Errorf("unknown class %s", className)
	}
	indices, ok := vm.lookupMethod(classInfo, name)
	if !ok {
		previous := vm.typeArgHandoff
		vm.typeArgHandoff = types
		defer func() { vm.typeArgHandoff = previous }()
		if len(names) > 0 {
			return vm.CallMethodAsNamed(className, instance, name, args, names, nil)
		}
		return vm.CallMethodAs(className, instance, name, args)
	}
	label := receiverOverload(instance, name)
	label.class = vm.takeClassLabel(label.class)
	var index int64
	var err error
	if len(names) > 0 {
		index, args, err = vm.selectNamedLiterals(Instruction{}, label, indices, args, names, vm.takeLiterals(), 1, receiverTypes{instance}, types)
	} else {
		index, err = vm.selectRuntimeFunctionLiterals(Instruction{}, label, indices, args, 1, vm.takeLiterals(), receiverTypes{instance}, types)
	}
	if err != nil {
		return nil, err
	}
	return vm.CallBoundMethodValue(instance, index, args, nil, types)
}

// CallMethodFastNamed runs the method that takes the named arguments, with its declared defaults for omitted ones; the caller runs it on the method's home-module VM.
func (vm *VM) CallMethodFastNamed(instance *runtime.Instance, name string, args []runtime.Value, names []string) (runtime.Value, error) {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if ok {
		if indices, found := vm.lookupMethod(classInfo, name); found {
			literals := vm.literalTie(classInfo, indices, overloadCall{name: name, args: args, names: names, literals: vm.takeLiterals(), site: vm.returnSiteOf(Instruction{})})
			if result, ferr, foreign := vm.callForeignTakingNamed(classInfo, indices, instance, name, args, names, nil, literals); foreign {
				return result, ferr
			}
			index, ordered, err := vm.selectNamedLiterals(Instruction{}, plainOverload(name), indices, args, names, literals, 1, receiverTypes{instance})
			if err != nil {
				if result, ferr, foreign := vm.callForeignNamedOverload(classInfo, instance, name, args, names, nil); foreign {
					return result, ferr
				}
				return nil, err
			}
			if vm.directEntryEligible(index) {
				return vm.executeFunctionDirect(index, receiverArgs(instance, ordered))
			}
			return vm.runMethod(index, instance, ordered)
		}
		return vm.CallMethodAsNamed(classInfo.Name, instance, name, args, names, nil)
	}
	return vm.CallMethodFast(instance, name, args)
}

// callBoundDecoratedValue applies a bound method/static value's decorator wrapper with the receiver forwarded (nil for a static), so the value runs the decorator like a direct call; an uncaught throw's frames are restamped to match. handled is false when funcIndex is not decorated.
func (vm *VM) callBoundDecoratedValue(instance *runtime.Instance, funcIndex int64, args []runtime.Value) (runtime.Value, error, bool) {
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, err, true
	}
	decorated, ok := vm.decoratedFunc(funcIndex)
	if !ok {
		return nil, nil, false
	}
	name := vm.curMod.Chunk.Functions[funcIndex].Name
	if vm.curMod.Chunk.Functions[funcIndex].Async && !vm.syncMode {
		return vm.startDecoratedAsync(decorated, args, instance, funcIndex, name), nil, true
	}
	res, err := vm.callDecoratedMethod(funcIndex, decorated, args, instance)
	if err != nil {
		if fault, ok := boundaryFaultToError(err); ok {
			vm.restampDecoratedFrames(&fault, name)
			return nil, vm.uncaughtThrowError(Instruction{Line: int32(fault.ErrorLine)}, fault), true
		}
	}
	return res, err, true
}

// CallBoundMethodValue dispatches a bound method value pinned to funcIndex (first overload, no re-selection) with the receiver, honoring a decorator wrapper. Run on the home-module worker so a bound-method value stays goroutine-safe.
func (vm *VM) CallBoundMethodValue(instance *runtime.Instance, funcIndex int64, args []runtime.Value, names []string, explicit ...[]string) (runtime.Value, error) {
	if vm.pendingLiteralArgs != nil && funcIndex >= 0 && int(funcIndex) < len(vm.curMod.Chunk.Functions) {
		offset := 0
		if instance != nil {
			offset = 1
		}
		if len(names) > 0 {
			var types typeLookup
			if instance != nil {
				types = receiverTypes{instance}
			}
			vm.takeNamedLiterals([]int64{funcIndex}, offset, args, names, types)
		} else {
			literals := vm.pendingLiteralArgs
			vm.pendingLiteralArgs = nil
			var bindings map[string]string
			function := &vm.curMod.Chunk.Functions[funcIndex]
			if instance != nil {
				bindings = receiverTypes{instance}.bindingsFor(vm, function)
			}
			vm.typeLiteralArgs(function, args, offset, literals, bindings)
		}
	}
	if len(explicit) > 0 && len(explicit[0]) > 0 {
		if funcIndex < 0 || int(funcIndex) >= len(vm.curMod.Chunk.Functions) {
			return nil, fmt.Errorf("method function index out of range")
		}
		fn := vm.curMod.Chunk.Functions[funcIndex]
		bound := vm.bindCallTypeArgs(runtime.BytecodeFunction{TypeParameters: fn.TypeParameters}, explicit[0])
		vm.pendingTypeBindings = bound.TypeBindings
	}
	if len(names) > 0 {
		if funcIndex < 0 || int(funcIndex) >= len(vm.curMod.Chunk.Functions) {
			return nil, fmt.Errorf("method function index out of range")
		}
		offset := 0
		if instance != nil {
			offset = 1
		}
		ordered, err := vm.orderArgumentsForCaller(&vm.curMod.Chunk.Functions[funcIndex], args, names, offset)
		if err != nil {
			return nil, err
		}
		args = ordered
	}
	if res, err, handled := vm.callBoundDecoratedValue(instance, funcIndex, args); handled {
		return res, err
	}
	inPlace := vm.inPlaceEntry
	vm.inPlaceEntry = false
	if instance != nil {
		if vm.pendingTypeBindings == nil && vm.pendingLiteralArgs == nil && !runtime.MethodPatchesActive() && vm.directEntryEligible(funcIndex) {
			vm.inPlaceEntry = inPlace
			return vm.executeBoundDirect(funcIndex, instance, args)
		}
		callArgs := append([]runtime.Value{instance}, args...)
		if task, ok := vm.startAsyncMethod(funcIndex, callArgs); ok {
			return task, nil
		}
		bindings := vm.pendingTypeBindings
		vm.pendingTypeBindings = nil
		return vm.CallFunctionBound(funcIndex, callArgs, bindings, false)
	}
	bindings := vm.pendingTypeBindings
	vm.pendingTypeBindings = nil
	return vm.CallFunctionBound(funcIndex, args, bindings, false)
}

// executeBoundDirect builds the receiver-first args in a reused buffer: the direct entry copies them into the frame and keeps no reference.
func (vm *VM) executeBoundDirect(funcIndex int64, instance *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	buf := vm.boundArgs
	vm.boundArgs = nil
	callArgs := append(append(buf[:0], instance), args...)
	result, err := vm.executeFunctionDirect(funcIndex, callArgs)
	clear(callArgs)
	vm.boundArgs = callArgs[:0]
	return result, err
}

// methodDirectIndex resolves a directly-enterable method to its function index, returning ok=false for anything CallMethod must handle (unknown class/method, overload error, decorated, generator, async).
func (vm *VM) methodDirectIndex(instance *runtime.Instance, name string, args []runtime.Value) (int64, bool) {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return 0, false
	}
	indices, ok := vm.lookupMethod(classInfo, name)
	if !ok || (vm.hasForeignAncestor(classInfo) && !vm.localOverloadApplies(indices, args, 1, false, nil)) {
		return 0, false
	}
	functionIndex, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(name), indices, args, 1)
	if err != nil {
		return 0, false
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return 0, false
	}
	function := &vm.curMod.Chunk.Functions[functionIndex]
	if function.IsGenerator || function.Async {
		return 0, false
	}
	if _, decorated := vm.decoratedFuncs[functionIndex]; decorated {
		return 0, false
	}
	return functionIndex, true
}

func (vm *VM) CallStaticMethod(classIndex int64, name string, args []runtime.Value) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	return vm.callStaticMethodAs(classIndex, name, args, vm.takeClassLabel(vm.chunk.Classes[classIndex].Name))
}

func (vm *VM) callStaticMethodAs(classIndex int64, name string, args []runtime.Value, label string) (runtime.Value, error) {
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	indices, ok := vm.lookupStaticMethod(&vm.chunk.Classes[classIndex], name)
	if !ok {
		if module, parentClass, boundary := vm.crossModuleBoundary(&vm.chunk.Classes[classIndex]); boundary && vm.moduleLoader != nil {
			restore := vm.handOffLiterals(literals)
			result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, nil)
			restore()
			if found {
				return result, err
			}
		}
		return vm.callStaticHook(&vm.chunk.Classes[classIndex], label, name, args, nil)
	}
	if len(literals) > 0 {
		literals = vm.literalTie(&vm.chunk.Classes[classIndex], indices, overloadCall{name: name, static: true, args: args, literals: literals, site: vm.returnSiteOf(Instruction{})})
	}
	if module, parentClass, outcome := vm.foreignOverloadOwner(&vm.chunk.Classes[classIndex], indices, name, true, args, literals, vm.returnSiteOf(Instruction{})); outcome == foreignRun {
		restore := vm.handOffLiterals(literals)
		result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, nil)
		restore()
		if found {
			return result, err
		}
	} else if outcome == foreignNoMatch {
		return nil, fmt.Errorf("no matching overload for %s", vm.receiverOverloadLabel(label, name, indices))
	}
	functionIndex, err := vm.selectRuntimeFunctionLiterals(Instruction{}, staticOverload(label, name), indices, args, 0, literals, nil)
	if err != nil {
		return nil, err
	}
	return vm.callStaticFunction(functionIndex, args)
}

func (vm *VM) CallStaticMethodTyped(classIndex int64, name string, args []runtime.Value, names []string, types []string) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	label := vm.takeClassLabel(vm.curMod.Chunk.Classes[classIndex].Name)
	indices, ok := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name)
	if !ok {
		classInfo := &vm.curMod.Chunk.Classes[classIndex]
		if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
			old := vm.typeArgHandoff
			vm.typeArgHandoff = types
			result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, names)
			vm.typeArgHandoff = old
			if found {
				return result, err
			}
		}
		return vm.callStaticHook(classInfo, label, name, args, names)
	}
	var index int64
	var err error
	if len(names) > 0 {
		index, args, err = vm.selectNamedLiterals(Instruction{}, staticOverload(label, name), indices, args, names, vm.takeLiterals(), 0, nil, types)
	} else {
		index, err = vm.selectRuntimeFunctionLiterals(Instruction{}, staticOverload(label, name), indices, args, 0, vm.takeLiterals(), nil, types)
	}
	if err != nil {
		return nil, err
	}
	return vm.CallBoundMethodValue(nil, index, args, nil, types)
}

func (vm *VM) callStaticFunction(functionIndex int64, args []runtime.Value) (runtime.Value, error) {
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, err
	}
	if decorated, ok := vm.decoratedFunc(functionIndex); ok {
		if vm.chunk.Functions[functionIndex].Async && !vm.syncMode {
			return vm.startDecoratedAsync(decorated, args, nil, functionIndex, vm.chunk.Functions[functionIndex].Name), nil
		}
		result, err := vm.callDecoratedInline(decorated, args, vm.chunk.Functions[functionIndex].Async, vm.chunk.Functions[functionIndex].Name)
		if err != nil {
			err = vm.restampDecoratedError(err, vm.chunk.Functions[functionIndex].Name)
		}
		return result, err
	}
	if task, ok := vm.startAsyncMethod(functionIndex, args); ok {
		return task, nil
	}
	return vm.CallFunction(functionIndex, args)
}

// CallStaticMethodNamed binds named arguments against a static method's own signature (engaging declared defaults), then calls it; a static inherited from another module's class is called in that module.
func (vm *VM) CallStaticMethodNamed(classIndex int64, name string, args []runtime.Value, names []string) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	label := vm.takeClassLabel(classInfo.Name)
	indices, ok := vm.lookupStaticMethod(classInfo, name)
	literals := vm.takeLiterals()
	if ok {
		if len(literals) > 0 {
			literals = vm.literalTie(classInfo, indices, overloadCall{name: name, static: true, args: args, names: names, literals: literals, site: vm.returnSiteOf(Instruction{})})
		}
	}
	if !ok || vm.foreignTakesNamed(classInfo, indices, name, true, args, names, nil, literals) {
		if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
			restore := vm.handOffLiterals(literals)
			result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, names)
			restore()
			if found {
				return result, err
			}
		}
		return vm.callStaticHook(classInfo, label, name, args, names)
	}
	functionIndex, ordered, err := vm.selectNamedLiterals(Instruction{}, staticOverload(label, name), indices, args, names, literals, 0, nil)
	if err != nil {
		if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
			if !vm.localNamedApplies(indices, true, args, names, nil, true, nil) && vm.memberOverloadCount(module, parentClass, name, true) > 0 && !vm.overridesAllForeign(indices, module, parentClass, name, true) {
				return nil, fmt.Errorf("no matching overload for %s", vm.receiverOverloadLabel(label, name, indices))
			}
		}
		return nil, err
	}
	return vm.callStaticFunction(functionIndex, ordered)
}

// CallStaticMethodFast enters a cross-module static method directly on the exclusive worker VM (no wrapper) when it resolves to a sync, undecorated, non-generator method; otherwise it falls back to CallStaticMethod.
func (vm *VM) CallStaticMethodFast(classIndex int64, name string, args []runtime.Value) (runtime.Value, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, fmt.Errorf("class index out of range")
	}
	label := vm.takeClassLabel(vm.curMod.Chunk.Classes[classIndex].Name)
	if indices, ok := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name); ok && !vm.hasForeignAncestor(&vm.curMod.Chunk.Classes[classIndex]) {
		vm.applyMethodLiterals(name, indices, args, 0, nil)
	}
	if vm.pendingLiteralArgs != nil {
		return vm.callStaticMethodAs(classIndex, name, args, label)
	}
	if idx, ok := vm.staticDirectIndex(classIndex, name, args); ok {
		return vm.executeFunctionDirect(idx, args)
	}
	return vm.callStaticMethodAs(classIndex, name, args, label)
}

func (vm *VM) staticDirectIndex(classIndex int64, name string, args []runtime.Value) (int64, bool) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, false
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	indices, ok := vm.lookupStaticMethod(classInfo, name)
	if !ok || (vm.hasForeignAncestor(classInfo) && !vm.localOverloadApplies(indices, args, 0, false, nil)) {
		return 0, false
	}
	functionIndex, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(name), indices, args, 0)
	if err != nil {
		return 0, false
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return 0, false
	}
	function := &vm.curMod.Chunk.Functions[functionIndex]
	if function.IsGenerator || function.Async {
		return 0, false
	}
	if _, decorated := vm.decoratedFuncs[functionIndex]; decorated {
		return 0, false
	}
	return functionIndex, true
}

func (vm *VM) runWrapper(args []runtime.Value, wrapper []Instruction, link traceLink) (runtime.Value, error) {
	return vm.runWrapperHosted(args, wrapper, false, nil, nil, link)
}

func (vm *VM) runWrapperHosted(args []runtime.Value, wrapper []Instruction, isolated bool, reentryHost *VM, start *isolatedRun, link traceLink) (runtime.Value, error) {
	return vm.runWrapperNative(args, wrapper, isolated, reentryHost, start, nil, link)
}

// runWrapperNative is runWrapperHosted with an optional native caller that overrides the parent's for this call.
func (vm *VM) runWrapperNative(args []runtime.Value, wrapper []Instruction, isolated bool, reentryHost *VM, start *isolatedRun, native StatefulNativeCaller, link traceLink) (runtime.Value, error) {
	// Fail at the call site in the caller, which holds the trace, before a frameless run would.
	launcher := link.host
	if launcher == nil && link.sameGoroutine {
		launcher = vm
	}
	if launcher != nil && launcher.callDepth() >= int(launcher.maxCallDepth.Load()) && launcher.callDepthReached() {
		fault := launcher.callDepthExceeded(Instruction{Line: int32(link.line)})
		launcher.noteInlineFault(fault)
		return nil, fault
	}
	chunk := vm.chunk
	meta := vm.chunk.sharedMeta
	var callVM *VM
	var wrapperPool *wrapperVMPool
	if meta != nil {
		// Shared layout: the callVM reuses the parent's constants,
		// functions, classes, meta and code untouched. Call arguments live
		// in the constantsExtra tail (indices >= len(Constants)) and the
		// wrapper sequence runs from OpWrapperTail after the parent code.
		base := vm.chunk.Instructions
		if vm.wrapperBase != nil {
			base = vm.wrapperBase
		}
		translated := make([]Instruction, len(wrapper))
		operandCount := 0
		for _, instruction := range wrapper {
			operandCount += len(instruction.Operands)
		}
		operands := make([]int64, 0, operandCount)
		for i, instruction := range wrapper {
			copied := instruction
			start := len(operands)
			operands = append(operands, instruction.Operands...)
			copied.Operands = operands[start:len(operands):len(operands)]
			shiftInstructionOperands(&copied, 0, len(vm.chunk.Constants))
			translated[i] = copied
		}
		pool := meta.poolFor(wrapperShape{baseLen: len(base), wrapperLen: len(translated)})
		wrapperPool = pool
		if pooled := pool.Get(); pooled != nil {
			if !sameInstructionBase(pooled.wrapperBase, base) {
				pooled.chunk.Instructions = meta.wrapperInstructions(base)
				pooled.curMod.Chunk.Instructions = pooled.chunk.Instructions
				pooled.wrapperBase = base
			}
			pooled.stdout = vm.stdout
			if pooled.moduleLoader != vm.moduleLoader {
				pooled.moduleLoader = vm.moduleLoader
				pooled.guardSites, pooled.planSites, pooled.recentPlans = nil, nil, nil
			}
			callVM = pooled
		} else {
			chunk.Instructions = meta.wrapperInstructions(base)
			callVM = NewWorkerVMWithModuleLoader(chunk, vm.stdout, vm.moduleLoader)
			callVM.wrapperBase = base
		}
		callVM.wrapperTail = translated
		callVM.constantsExtra = args
		callVM.runEntryIP = len(base)
	} else {
		shift := len(wrapper)
		chunk.Constants = append(append(make([]runtime.Value, 0, len(args)+len(vm.chunk.Constants)), args...), vm.chunk.Constants...)
		chunk.Instructions = append([]Instruction(nil), wrapper...)
		chunk.Functions = append([]FunctionInfo(nil), vm.chunk.Functions...)
		for i := range chunk.Functions {
			chunk.Functions[i].Entry += int64(shift)
			chunk.Functions[i].ParameterEntry += int64(shift)
			chunk.Functions[i].DefaultConstants = append([]int64(nil), chunk.Functions[i].DefaultConstants...)
			for j, defaultIndex := range chunk.Functions[i].DefaultConstants {
				if defaultIndex >= 0 {
					chunk.Functions[i].DefaultConstants[j] = defaultIndex + int64(len(args))
				}
			}
		}
		chunk.Classes = copyClasses(vm.chunk.Classes)
		for i := range chunk.Classes {
			for j, defaultIndex := range chunk.Classes[i].FieldDefaults {
				if defaultIndex >= 0 {
					chunk.Classes[i].FieldDefaults[j] = defaultIndex + int64(len(args))
				}
			}
			for name, constantIndex := range chunk.Classes[i].StaticValues {
				if constantIndex >= 0 {
					chunk.Classes[i].StaticValues[name] = constantIndex + int64(len(args))
				}
			}
		}
		for _, instruction := range vm.chunk.Instructions {
			copied := instruction
			copied.Operands = append([]int64(nil), instruction.Operands...)
			shiftInstructionOperands(&copied, shift, len(args))
			chunk.Instructions = append(chunk.Instructions, copied)
		}
	}
	if callVM == nil {
		callVM = NewWorkerVMWithModuleLoader(chunk, vm.stdout, vm.moduleLoader)
	}
	callVM.wrapperArgPrefix = 0
	if meta == nil {
		callVM.wrapperArgPrefix = len(args)
	}
	// Chain a synchronous same-goroutine module re-entry from inside this callback to the live worker that invoked it (nil when not re-entering).
	if link.sameGoroutine {
		callVM.linkCall(reentryHost, vm)
	} else {
		callVM.linkCall(reentryHost, nil)
	}
	// Profiler link: a VM that has handed out no closures is reachable only from this goroutine, so it stays blocked here while callVM runs.
	if vm.escapedRefs.Load() == 0 {
		callVM.profileParent = vm
	} else {
		callVM.profileParent = nil
	}
	// The callVM is a wrap-bridge worker: its setGlobalVM writes feed the
	// write-back loop below, so it must take the locked + dirty-tracking
	// path even if no further wrap fires inside it.
	callVM.bridgeActive.Store(true)
	// Mark this parent VM as bridging so its subsequent setGlobalVM
	// writes serialise with the snapshot-in / write-back done by the
	// callVM on whichever goroutine eventually invokes the wrapped
	// callable. The store happens on the parent's goroutine before any
	// possibility of cross-goroutine read.
	vm.bridgeActive.Store(true)
	// Snapshot parent globals under the mutex so a wrap-bridge callback
	// invoked from a worker goroutine doesn't race with the parent's
	// setGlobal writes.
	var scope *IsolationScope
	if isolated {
		scope = start.scope
		callVM.restoreGlobalsVM(start.globals)
		callVM.SetModuleName(vm.moduleName)
		scope.setRoot(callVM)
	} else {
		scope = vm.isolationScope
		if scope == nil && reentryHost != nil {
			scope = reentryHost.isolationScope
		}
		owner := vm
		if scope != nil && vm.isolationScope == nil {
			// A program VM's callable run inside a request uses that request's copy of its module.
			if request := vm.requestGlobalsOwner(scope, reentryHost); request != nil {
				owner = request
			}
		}
		owner.globalsMu.Lock()
		callVM.adoptGlobals(owner.globals, owner.stampGlobalsLocked())
		retired := owner.retired
		owner.globalsMu.Unlock()
		callVM.SetModuleName(vm.moduleName)
		if retired == nil {
			callVM.globalsOwner = owner
		} else {
			callVM.applyWriteBack(retired.chain)
			callVM.refreshGlobalsFromChain()
		}
	}
	callVM.isolationScope = scope
	callVM.loaderlessSharing = vm.loaderlessSharing
	callVM.isolatedGlobals = isolated
	switch {
	case isolated:
		callVM.lifetime, callVM.ownsLifetime = scope.lifetime, true
	case reentryHost != nil:
		callVM.ShareLifetime(reentryHost.lifetime)
	default:
		callVM.ShareLifetime(vm.lifetime)
	}
	// Set unconditionally so a pooled worker never keeps an earlier request's scoped caller.
	callVM.SetStatefulNativeCaller(vm.statefulNative)
	if native != nil {
		callVM.SetStatefulNativeCaller(native)
	}
	// A callback run for a VM that is inside a function body starts tasks as any call there does.
	callVM.syncMode = reentryHost != vm || vm.syncMode
	if isolated || detachedCaller(native) {
		// A request or detached callback starts on its own goroutine, never inside vm's decorated call or generator body.
		callVM.forwardThis, callVM.forwardOwner = nil, receiverOwner{}
		callVM.generatorExecution, callVM.generatorPipe = false, nil
	} else {
		state, source := vm.hostedState(reentryHost)
		callVM.forwardThis, callVM.forwardOwner = source.forwardThis, source.forwardOwner
		callVM.generatorExecution, callVM.generatorPipe = state.generatorExecution, state.generatorPipe
	}
	// Interface defaults ride along so a function body run on this wrapper still dispatches them (built binaries hit this path).
	shareCallMaps(vm, callVM)
	callVM.decoratorsApplied = true
	callVM.runSuppressCleanup = true
	callVM.relaysCall = true
	vm.wrapperDepth.Add(1)
	if link.host != nil {
		callVM.setTraceLink(link)
	}
	callVM.maxCallDepth.Store(vm.maxCallDepth.Load())
	switch {
	case isolated:
		request := vm.callBody.Load().Spawn(int(vm.depthBase.Load()), int(vm.maxCallDepth.Load()))
		defer request.End()
		callVM.setCallDepth(callDepthState{base: int64(request.Base()), body: request})
	case launcher != nil:
		callVM.continueCallDepth(launcher)
	case reentryHost != nil:
		callVM.continueCallDepth(reentryHost)
	default:
		callVM.setCallDepth(vm.savedCallDepth())
	}
	if link.host == nil {
		// detachedID is fixed before a worker starts, so it is safe to read from another goroutine.
		callVM.runBody = vm.detachedID
	}
	run := callVM.Run
	var entry *entryRun
	if isolated {
		entry = &entryRun{vm: callVM, scope: scope}
		defer entry.release(native)()
		run = callVM.runSettled
	}
	runErr := run()
	callVM.endWrapperCall()
	if isolated {
		// A stream callback runs after vm has moved on to other calls.
		callVM.profileParent = nil
	}
	callVM.setCallDepth(callDepthState{})
	if link.host != nil {
		callVM.restoreTraceHost(nil, 0, false)
		callVM.traceHostDecorated = ""
	}
	vm.wrapperDepth.Add(-1)
	// Propagate any global-state mutations the callVM produced back to the
	// caller. Without this, deferred function calls and any other paths that
	// invoke CallFunction from inside a running VM silently discard global
	// writes the callee performed (defer-fired closures over module-level
	// state were the symptom). Write only the slots the callee touched -
	// a slicecopy of the entire backing array would race the parent's
	// lock-free OpGetGlobal on unrelated slots when the bridge fires on a
	// goroutine. Isolated calls (per-request server handlers) skip write-back:
	// their state stays per-request, which is what keeps concurrent handlers
	// from racing the shared host globals. A write made before a throw
	// persists too, as the evaluator's live environment keeps it.
	if !isolated {
		callVM.Retire()
		callVM.EndActivation()
		callVM.MergeGlobalsToOwner()
	}
	if runErr != nil {
		// A run error leaves throw/handler state behind; collect this VM instead of pooling it.
		return nil, bridgedError(runErr)
	}
	callVM.EndActivation()
	var result runtime.Value = runtime.Null{}
	var popErr error
	if len(callVM.stack) > 0 {
		result, popErr = callVM.pop()
	}
	if !isolated {
		if wrapperPool != nil && popErr == nil && callVM.escapedRefs.Load() == 0 {
			callVM.resetForReuse()
			wrapperPool.Put(callVM)
		}
		return result, popErr
	}
	if popErr == nil {
		entry.pool = wrapperPool
	}
	return callVM.bridgeResponse(result), popErr
}

// entryOwner is a native caller that ends the server entry it runs for.
type entryOwner interface {
	AtEntryEnd(end func()) bool
}

// entryRun is an isolated run of a server entry's handler; pool is set once its VM may be reused.
type entryRun struct {
	vm    *VM
	scope *IsolationScope
	pool  *wrapperVMPool
}

// release gives the run's end to the entry its caller runs for, or returns it for the call itself when no entry owns the call.
func (r *entryRun) release(native StatefulNativeCaller) func() {
	if owner, ok := native.(entryOwner); ok && owner.AtEntryEnd(r.end) {
		return func() {}
	}
	return r.end
}

// end destroys the objects the entry made.
func (r *entryRun) end() {
	r.vm.sweepDestructors(false)
	if !r.scope.end() && r.pool != nil && r.vm.escapedRefs.Load() == 0 {
		r.vm.resetForReuse()
		r.pool.Put(r.vm)
	}
}

// errWrapperEntry makes Run enter the wrapper call from its own loop rather than a nested one.
var errWrapperEntry = errors.New("wrapper entry")

// enterWrapperCall pushes the call sequence's arguments and starts its call from ip, returning where the loop resumes.
func (vm *VM) enterWrapperCall(ip int) (int, error) {
	tail := vm.wrapperTail
	n := len(tail)
	if n < 2 || tail[n-1].Op != OpReturn {
		return 0, fmt.Errorf("malformed wrapper call sequence")
	}
	if n > 2 {
		vm.runEntryIP = 0
		if err := vm.dispatchLoop(tail[:n-2], -1); err != nil {
			return 0, err
		}
	}
	call := tail[n-2]
	vm.callSiteLine = int(call.Line)
	var next int
	var err error
	switch call.Op {
	case OpCall, OpCallBody:
		next, err = vm.call(call, ip)
	case OpMethodCall:
		next, err = vm.methodCall(call, ip)
	case OpConstructClass:
		next, err = vm.constructClass(call, ip)
	default:
		err = fmt.Errorf("unsupported wrapper call op %d", call.Op)
	}
	vm.callSiteLine = 0
	return next + 1, err
}

// invokeWrapper builds the constants and code for callee.__invoke(args...), with all operands in one backing array.
var invokeConstant runtime.Value = runtime.String{Value: "__invoke"}

// invokeWrappers caches the read-only call sequence per argument count; only the constants differ per call.
var invokeWrappers sync.Map

func invokeWrapper(callee runtime.Value, args []runtime.Value) ([]runtime.Value, []Instruction) {
	n := len(args)
	constants := make([]runtime.Value, 0, n+2)
	constants = append(constants, callee)
	constants = append(constants, args...)
	constants = append(constants, invokeConstant)
	if cached, ok := invokeWrappers.Load(n); ok {
		return constants, cached.([]Instruction)
	}
	operands := make([]int64, n+3)
	wrapper := make([]Instruction, 0, n+3)
	for i := 0; i <= n; i++ {
		operands[i] = int64(i)
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: operands[i : i+1 : i+1]})
	}
	operands[n+1], operands[n+2] = int64(n+1), int64(n)
	wrapper = append(wrapper, Instruction{Op: OpMethodCall, Operands: operands[n+1 : n+3 : n+3]}, Instruction{Op: OpReturn})
	invokeWrappers.Store(n, wrapper)
	return constants, wrapper
}

// shareCallMaps aliases parent's read-mostly call maps into child instead of copying them per call; a later writer copies first (unshareCallMaps).
func shareCallMaps(parent, child *VM) {
	// The parent may be decorating on its own goroutine; its writers copy under this lock once the flag is set.
	parent.decoratorMu.Lock()
	defer parent.decoratorMu.Unlock()
	parent.callMapsShared.Store(true)
	child.callMapsShared.Store(true)
	child.methodReceiverFuncs = parent.methodReceiverFuncs
	child.decoratedFuncs = parent.decoratedFuncs
	child.decoratedClasses = parent.decoratedClasses
	child.interfaceFallbacks = parent.interfaceFallbacks
	child.interfaceExtraFields = parent.interfaceExtraFields
	child.classDeclTracking = parent.classDeclTracking
	child.decoratingClasses = snapshotDecoratingClasses(parent.decoratingClasses)
	child.pendingDecorations = nil
	if len(parent.pendingDecorations) > 0 {
		child.pendingDecorations = copyBoolMap(parent.pendingDecorations)
	}
}

func (vm *VM) unshareCallMaps() {
	if !vm.callMapsShared.Load() {
		return
	}
	vm.decoratedFuncs = copyRuntimeValueMap(vm.decoratedFuncs)
	vm.decoratedClasses = copyRuntimeValueMap(vm.decoratedClasses)
	if vm.methodReceiverFuncs != nil {
		vm.methodReceiverFuncs = copyBoolMap(vm.methodReceiverFuncs)
	}
	state := vm.InterfaceFallbackState()
	vm.interfaceFallbacks, vm.interfaceExtraFields = state.fallbacks, state.extraFields
	vm.callMapsShared.Store(false)
}

func copyRuntimeValueMap(values map[int64]runtime.Value) map[int64]runtime.Value {
	copied := make(map[int64]runtime.Value, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func copyBoolMap(values map[int64]bool) map[int64]bool {
	copied := make(map[int64]bool, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func copyClasses(classes []ClassInfo) []ClassInfo {
	copied := append([]ClassInfo(nil), classes...)
	for i := range copied {
		copied[i].FieldNames = append([]string(nil), classes[i].FieldNames...)
		copied[i].FieldDefaults = append([]int64(nil), classes[i].FieldDefaults...)
		copied[i].FieldDefaultFuncs = append([]int64(nil), classes[i].FieldDefaultFuncs...)
		copied[i].Methods = copyStringInt64SliceMap(classes[i].Methods)
		copied[i].StaticValues = copyStringInt64Map(classes[i].StaticValues)
		copied[i].StaticMethods = copyStringInt64SliceMap(classes[i].StaticMethods)
		copied[i].Implements = append([]string(nil), classes[i].Implements...)
		copied[i].WrittenImplements = append([]string(nil), classes[i].WrittenImplements...)
		copied[i].ImplementsArguments = append([][]string(nil), classes[i].ImplementsArguments...)
		copied[i].Decorators = copyDecoratorMetadata(classes[i].Decorators)
		copied[i].MethodDecorators = copyDecoratorMetadataMap(classes[i].MethodDecorators)
		copied[i].StaticDecorators = copyDecoratorMetadataMap(classes[i].StaticDecorators)
	}
	return copied
}

func copyDecoratorMetadata(values []runtime.DecoratorMetadata) []runtime.DecoratorMetadata {
	if values == nil {
		return nil
	}
	copied := make([]runtime.DecoratorMetadata, len(values))
	for i, value := range values {
		copied[i] = value
		copied[i].Args = append([]runtime.Value(nil), value.Args...)
		if value.NamedArgs != nil {
			copied[i].NamedArgs = make(map[string]runtime.Value, len(value.NamedArgs))
			for key, arg := range value.NamedArgs {
				copied[i].NamedArgs[key] = arg
			}
		}
	}
	return copied
}

func copyDecoratorMetadataMap(values map[string][]runtime.DecoratorMetadata) map[string][]runtime.DecoratorMetadata {
	if values == nil {
		return nil
	}
	copied := make(map[string][]runtime.DecoratorMetadata, len(values))
	for key, value := range values {
		copied[key] = copyDecoratorMetadata(value)
	}
	return copied
}

func copyStringInt64Map(values map[string]int64) map[string]int64 {
	if values == nil {
		return nil
	}
	copied := make(map[string]int64, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func copyStringInt64SliceMap(values map[string][]int64) map[string][]int64 {
	if values == nil {
		return nil
	}
	copied := make(map[string][]int64, len(values))
	for key, value := range values {
		copied[key] = append([]int64(nil), value...)
	}
	return copied
}

func shiftInstructionOperands(instruction *Instruction, instructionShift int, constantShift int) {
	switch instruction.Op {
	case OpCast:
		instruction.Operands[0] += int64(constantShift)
		if len(instruction.Operands) > 2 {
			instruction.Operands[2] += int64(constantShift)
		}
	case OpInstanceOf:
		if len(instruction.Operands) > 0 {
			instruction.Operands[0] += int64(constantShift)
		}
	case OpConstant, OpDel, OpRuntimeError, OpMatchError, OpNativeCall, OpNativeCallNamed, OpNativeCallSpread, OpGetField, OpSetField, OpCallParentMethod, OpGetStaticValue, OpSetStaticValue, OpCallStaticMethod, OpCallStaticMethodSpread, OpMethodCall, OpMethodCallSpread, OpMethodCallNamed, OpCallSpread, OpConstructClassSpread, OpMakeError, OpImportModule, OpLoadModuleValue, OpCatch, OpTypeAssert, OpAddStringConst, OpAppendStringConst, OpAppendGlobalStringConst, OpAppendStringConstStmt, OpAppendGlobalStringConstStmt, OpBuildDictConstKeys, OpPrimMethod, OpLoadInterface, OpLoadErrorClass, OpLoadTypeParam, OpPrimMethodGlobal, OpPrimMethodLocal, OpCallParentConstructor, OpCallParentConstructorNamed, OpCallParentMethodNamed, OpPrint, OpInstanceOfLocal, OpCallResolvedStatic, OpCallGuardedMethod, OpCallImported, OpGetImportedMember, OpCallImportedStatic:
		for i := range instruction.Operands {
			if isConstantOperand(instruction.Op, i) && instruction.Operands[i] >= 0 {
				instruction.Operands[i] += int64(constantShift)
			}
		}
	case OpSetTypeBindings, OpPlantCallTypeBindings, OpPlantCallTypeArgs:
		// Operands: count followed by constant indices (paired for the
		// bindings ops, single for the positional type-args op).
		for i := 1; i < len(instruction.Operands); i++ {
			if instruction.Operands[i] >= 0 {
				instruction.Operands[i] += int64(constantShift)
			}
		}
	}
	switch instruction.Op {
	case OpDeferCall:
		instruction.Operands[1] += int64(instructionShift)
	case OpJump, OpJumpIfFalse, OpIterNext, OpPushExceptionHandler,
		OpJumpIfNotLessInt, OpJumpIfNotLessEqualInt, OpJumpIfNotGreaterInt,
		OpJumpIfNotGreaterEqualInt, OpJumpIfNotEqualInt, OpJumpIfEqualInt,
		OpNullCoalesce, OpOptionalChain, OpJumpIfArgPresent,
		OpJumpIfModNotZero, OpJumpIfModZero, OpJumpIfLocalCmpIntConst, OpJumpIfLocalCmpIntGlobal:
		if len(instruction.Operands) > 0 && instruction.Operands[0] >= 0 {
			instruction.Operands[0] += int64(instructionShift)
		}
	case OpCatch:
		if len(instruction.Operands) > 0 && instruction.Operands[0] >= 0 {
			instruction.Operands[0] += int64(instructionShift)
		}
	}
}

func isConstantOperand(op Op, index int) bool {
	switch op {
	case OpCast:
		return index == 0 || index == 2
	case OpInstanceOf:
		return index == 0
	case OpMakeError:
		return index == 0 || index >= 2
	case OpCallParentConstructor:
		return index >= 2
	case OpConstant, OpRuntimeError, OpMatchError, OpNativeCall, OpGetField, OpSetField, OpMethodCall, OpAddStringConst, OpLoadModuleValue, OpLoadInterface, OpLoadErrorClass, OpPrint:
		return index == 0
	case OpTypeAssert, OpLoadTypeParam:
		return index <= 1
	case OpAppendStringConst, OpAppendGlobalStringConst, OpAppendStringConstStmt, OpAppendGlobalStringConstStmt:
		return index == 1
	case OpNativeCallNamed:
		return index == 0 || index >= 2
	case OpNativeCallSpread, OpMethodCallSpread:
		return index == 0 || index >= 2
	case OpCallSpread, OpConstructClassSpread:
		return index >= 2
	case OpBuildDictConstKeys:
		return index >= 1
	case OpPrimMethod:
		return index == 0
	case OpPrimMethodGlobal, OpPrimMethodLocal:
		return index == 1
	case OpCallParentMethod:
		return index == 1
	case OpDel:
		return index == 2
	case OpCallParentConstructorNamed:
		return index >= 2
	case OpCallParentMethodNamed:
		return index == 1 || index >= 3
	case OpGetStaticValue, OpSetStaticValue:
		return index == 1
	case OpCallStaticMethod, OpCallResolvedStatic:
		return index == 1
	case OpCallGuardedMethod, OpCallImported, OpGetImportedMember, OpCallImportedStatic:
		return index == 0
	case OpInstanceOfLocal:
		return index <= 1
	case OpCallStaticMethodSpread:
		return index == 1 || index >= 3
	case OpMethodCallNamed:
		return index == 0 || index >= 2
	case OpImportModule:
		return index == 0 || index == 1
	case OpCatch:
		return index == 1
	default:
		return false
	}
}

// CallTypeArguments is consumed synchronously before a loader starts any async body.
func (vm *VM) CallTypeArguments() []string {
	if vm == nil {
		return nil
	}
	return vm.typeArgHandoff
}

func (vm *VM) bindCallTypeArgs(function runtime.BytecodeFunction, args []string) runtime.BytecodeFunction {
	if len(args) == 0 || len(function.TypeParameters) == 0 {
		return function
	}
	bindings := map[string]string{}
	for name, bound := range function.TypeBindings {
		bindings[name] = bound
	}
	for i, name := range function.TypeParameters {
		if i < len(args) {
			bindings[name] = args[i]
		}
	}
	function.TypeBindings = bindings
	return function
}

func (vm *VM) bindCallableTypeArgs(value runtime.Value, args []string) runtime.Value {
	if len(args) == 0 {
		return value
	}
	switch f := value.(type) {
	case runtime.BytecodeFunction:
		return vm.bindCallTypeArgs(f, args)
	case runtime.BytecodeClosure:
		if info, ok := vm.functionInfoIn(f.Module, f.FunctionIndex); ok {
			bound := vm.bindCallTypeArgs(runtime.BytecodeFunction{TypeParameters: info.TypeParameters, TypeBindings: f.TypeBindings}, args)
			f.TypeBindings = bound.TypeBindings
		}
		return f
	case runtime.OverloadedFunction:
		f.TypeArguments = args
		f.Overloads = append([]runtime.Function(nil), f.Overloads...)
		for i, overload := range f.Overloads {
			bound := vm.bindCallTypeArgs(runtime.BytecodeFunction{TypeParameters: overload.TypeParameters, TypeBindings: overload.TypeBindings}, args)
			f.Overloads[i].TypeBindings = bound.TypeBindings
		}
		return f
	case runtime.Function:
		if f.NativeTyped != nil {
			f.MethodTarget, f.Rebinding, f.NativeFrom = nil, nil, nil
			typed := f.NativeTyped
			f.Native = func(_ *runtime.Instance, values []runtime.Value) (runtime.Value, error) {
				return typed(vm, values, nil, args)
			}
			f.NativeNamed = func(caller any, values []runtime.Value, names []string) (runtime.Value, error) {
				return typed(vm.invokerOr(caller), values, names, args)
			}
			f.BridgeInvoke = func(host any, values []runtime.Value) (runtime.Value, error) {
				return typed(host, values, nil, args)
			}
			f.NativeTyped = func(host any, values []runtime.Value, names []string, _ []string) (runtime.Value, error) {
				return typed(host, values, names, args)
			}
		}
		return f
	}
	return value
}

func bindCallableBindings(value runtime.Value, bindings map[string]string) runtime.Value {
	switch f := value.(type) {
	case runtime.BytecodeFunction:
		f.TypeBindings = mergedTypeBindings(bindings, f.TypeBindings)
		return f
	case runtime.BytecodeClosure:
		f.TypeBindings = mergedTypeBindings(bindings, f.TypeBindings)
		return f
	case runtime.OverloadedFunction:
		f.Overloads = append([]runtime.Function(nil), f.Overloads...)
		f.Callables = append([]runtime.Value(nil), f.Callables...)
		f.Signatures = append([]runtime.Value(nil), f.Signatures...)
		for i := range f.Signatures {
			f.Signatures[i] = bindCallableBindings(f.Signatures[i], bindings)
		}
		for i := range f.Overloads {
			f.Overloads[i].TypeBindings = mergedTypeBindings(bindings, f.Overloads[i].TypeBindings)
		}
		for i := range f.Callables {
			f.Callables[i] = bindCallableBindings(f.Callables[i], bindings)
		}
		return f
	}
	return value
}

// CallFunctionBound preserves invocation-specific bindings through wrapper and async entry.
func (vm *VM) CallFunctionBound(index int64, args []runtime.Value, bindings map[string]string, raw bool) (runtime.Value, error) {
	return vm.callFunctionBoundHosted(index, args, bindings, raw, nil, vm.wrapperLink())
}

func (vm *VM) callFunctionBoundHosted(index int64, args []runtime.Value, bindings map[string]string, raw bool, reentryHost *VM, link traceLink) (runtime.Value, error) {
	if len(bindings) == 0 {
		if raw {
			return vm.callFunctionRawHosted(index, args, reentryHost, link)
		}
		return vm.CallFunctionFast(index, args)
	}
	call := OpCall
	if raw {
		call = OpCallBody
	}
	extended := append([]runtime.Value(nil), args...)
	operands := []int64{-int64(len(bindings))}
	names := make([]string, 0, len(bindings))
	for name := range bindings {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		operands = append(operands, int64(len(extended)))
		extended = append(extended, runtime.String{Value: name})
		operands = append(operands, int64(len(extended)))
		extended = append(extended, runtime.String{Value: bindings[name]})
	}
	wrapper := make([]Instruction, 0, len(args)+3)
	for i := range args {
		wrapper = append(wrapper, Instruction{Op: OpConstant, Operands: []int64{int64(i)}})
	}
	wrapper = append(wrapper, Instruction{Op: OpPlantCallTypeBindings, Operands: operands}, Instruction{Op: call, Operands: []int64{index, int64(len(args))}}, Instruction{Op: OpReturn})
	return vm.runWrapperHosted(extended, wrapper, false, reentryHost, nil, link)
}
