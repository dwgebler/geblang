package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/limits"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"weak"
)

type vmCapacities struct {
	stack, frames, locals, defers int
}

// Pooled loader workers start small: up to maxPooledVMs of them stay resident per module, and the buffers grow on demand.
var mainVMCapacities = vmCapacities{stack: 1024, frames: 256, locals: 256, defers: 64}
var workerVMCapacities = vmCapacities{stack: 16, frames: 4, locals: 8, defers: 2}

func NewVM(chunk Chunk, stdout io.Writer) *VM {
	vm := newVMWithCapacities(chunk, stdout, mainVMCapacities).ownProgram()
	vm.loaderlessSharing = &VarSharing{}
	return vm
}

func (vm *VM) ownProgram() *VM {
	vm.lifetime, vm.ownsLifetime = runtime.NewProgramLifetime(), true
	return vm
}

func newVMWithCapacities(chunk Chunk, stdout io.Writer, caps vmCapacities) *VM {
	classIndex := make(map[string]int, len(chunk.Classes))
	for i, classInfo := range chunk.Classes {
		classIndex[strings.ToLower(classInfo.Name)] = i
	}
	initialDefers := make([][]deferredAction, 1, caps.defers)
	initialStack := make([]runtime.VMValue, 0, caps.stack)
	globalSize := int(chunk.GlobalCount)
	localsCap := int(chunk.TopLevelLocalCount)
	if localsCap < caps.locals {
		localsCap = caps.locals
	}
	if meta := chunk.sharedMeta; meta != nil {
		// Shared-meta path: reuse the memoised functions, class index, and type-assert specs.
		meta.prepare(chunk)
		chunk.Functions = meta.preparedFunctions
		vm := &VM{chunk: chunk, stdout: stdout, globals: make([]runtime.VMValue, globalSize), dirtyGlobals: make([]bool, globalSize), localsStack: make([]runtime.VMValue, 0, localsCap), stack: initialStack, frames: make([]callFrame, 0, caps.frames), defers: initialDefers, classIndex: meta.classIndex, natives: native.NewBuiltinRegistry(), nativeCache: make([]native.Function, len(chunk.Constants)), decoratedFuncs: map[int64]runtime.Value{}, decoratedClasses: map[int64]runtime.Value{}, methodReceiverFuncs: map[int64]bool{}, interfaceFallbacks: map[int64]map[string]crossModuleDefault{}, interfaceExtraFields: map[int64][]extraField{}, typeSpecCache: map[string]vmTypeSpec{}, runInlineExitDepth: -1}
		vm.maxCallDepth.Store(int64(runtime.CallDepthLimit()))
		vm.typeAssertSpecs = meta.typeAssertSpecs
		vm.requiresCallSitePolymorphism = meta.requiresCallSitePolymorphism
		vm.curMod = &ModuleContext{Chunk: chunk, classIndex: meta.classIndex, overloads: meta.overloads, expecting: meta.expecting}
		vm.curGlobals = vm.globals
		vm.instanceInvokerFn = vm.invokeInstanceMethod
		vm.signatureFits = vm.signatureCheck
		vm.classDeserializerFn = vm.deserializeIntoClass
		vm.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: vm.instanceInvokerFn, ClassDeserializer: vm.classDeserializerFn, ClassFields: vm.classFieldsForConversion, ResolveType: vm.resolveConversionType, StreamWriter: vm.writeJSONBytes, CopyHooks: vm.copyHooks()})
		return vm
	}
	// Detach Functions so per-VM metadata mutations don't race concurrent VMs sharing the chunk.
	chunk.Functions = append([]FunctionInfo(nil), chunk.Functions...)
	vm := &VM{chunk: chunk, stdout: stdout, globals: make([]runtime.VMValue, globalSize), dirtyGlobals: make([]bool, globalSize), localsStack: make([]runtime.VMValue, 0, localsCap), stack: initialStack, frames: make([]callFrame, 0, caps.frames), defers: initialDefers, classIndex: classIndex, natives: native.NewBuiltinRegistry(), nativeCache: make([]native.Function, len(chunk.Constants)), decoratedFuncs: map[int64]runtime.Value{}, decoratedClasses: map[int64]runtime.Value{}, methodReceiverFuncs: map[int64]bool{}, interfaceFallbacks: map[int64]map[string]crossModuleDefault{}, interfaceExtraFields: map[int64][]extraField{}, typeSpecCache: map[string]vmTypeSpec{}, runInlineExitDepth: -1}
	vm.maxCallDepth.Store(int64(runtime.CallDepthLimit()))
	vm.curMod = &ModuleContext{Chunk: chunk, classIndex: classIndex, overloads: buildOverloadTable(chunk.Classes, chunk.Functions), expecting: chunk.expectingCalls()}
	vm.curGlobals = vm.globals
	vm.prepareFunctionTypeMetadata()
	vm.instanceInvokerFn = vm.invokeInstanceMethod
	vm.signatureFits = vm.signatureCheck
	vm.classDeserializerFn = vm.deserializeIntoClass
	vm.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: vm.instanceInvokerFn, ClassDeserializer: vm.classDeserializerFn, ClassFields: vm.classFieldsForConversion, ResolveType: vm.resolveConversionType, StreamWriter: vm.writeJSONBytes, CopyHooks: vm.copyHooks()})
	return vm
}

// deserializeIntoClass implements native.ClassDeserializer for
// the bytecode VM. Tries static __deserialize__ first; falls back
// to positional constructor calls with dict keys matched against
// constructor parameter names.
func (vm *VM) deserializeIntoClass(classValue runtime.Value, value runtime.Value, budget *runtime.ExponentBudget) (runtime.Value, error) {
	var typeArgs []string
	if bound, isBound := classValue.(runtime.BoundClass); isBound {
		classValue, typeArgs = bound.Class, bound.TypeArgs
	}
	class, ok := classValue.(runtime.BytecodeClass)
	if !ok {
		// `reflect.class("Name")` on the VM can compile-time-resolve
		// to a DecoratorTarget; promote it to a BytecodeClass via
		// the chunk's class index so json.parseAs et al. can
		// deserialize through the same path.
		if target, isTarget := classValue.(runtime.DecoratorTarget); isTarget && target.Target == "class" && target.Class != nil {
			if idx, ok := vm.classIndex[strings.ToLower(target.Class.Name)]; ok && int(idx) < len(vm.chunk.Classes) {
				class = vm.bytecodeClassFromInfo(vm.chunk.Classes[idx], int64(idx))
			} else if vm.moduleLoader != nil {
				if v, found := vm.moduleLoader.FindClassByName(target.Class.Name); found {
					if bc, isClass := v.(runtime.BytecodeClass); isClass {
						class = bc
					} else {
						return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
					}
				} else {
					return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
				}
			} else {
				return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
			}
		} else {
			return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
		}
	}
	// If the class was declared in a different chunk than the one
	// this VM is bound to, dispatch to a sub-VM via the moduleLoader
	// so the indices resolve against the right chunk. The check
	// covers both directions: a sub-VM holding a main-chunk class
	// (class.Module=="" while vm.moduleName!=""), and the main VM
	// holding an imported-module class.
	if vm.moduleLoader != nil && class.Module != vm.moduleName {
		return vm.moduleLoader.DeserializeModuleClass(class, value, typeArgs, budget, vm)
	}
	return vm.DeserializeIntoChunkClass(class, value, typeArgs, budget)
}

// deserializeViaInheritedFactory runs a static __deserialize factory inherited from a cross-module ancestor (same-chunk ancestors handled by lookupStaticDunder); found is false when none declares it.
func (vm *VM) deserializeViaInheritedFactory(class runtime.BytecodeClass, value runtime.Value) (runtime.Value, bool, error) {
	if vm.moduleLoader == nil {
		return nil, false, nil
	}
	for _, dunder := range [2]string{"__deserialize", "__deserialize__"} {
		result, found, err := vm.moduleLoader.CallModuleStaticMethodByName(class.Module, class.Name, dunder, []runtime.Value{value}, vm)
		if err != nil {
			return nil, true, err // unwrapped, matching the own-factory path and the evaluator so a fault renders identically
		}
		if found {
			return result, true, nil
		}
	}
	return nil, false, nil
}

// resolveDeserializeClass resolves a field's declared class name to a
// BytecodeClass for nested parseAs, locally then via the module loader.
func (vm *VM) resolveDeserializeClass(name string) (runtime.Value, bool) {
	if idx, ok := vm.classIndex[strings.ToLower(name)]; ok && int(idx) < len(vm.chunk.Classes) {
		return vm.bytecodeClassFromInfo(vm.chunk.Classes[idx], int64(idx)), true
	}
	if vm.moduleLoader != nil {
		if v, ok := vm.moduleLoader.FindClassByName(name); ok {
			if bc, isClass := v.(runtime.BytecodeClass); isClass {
				return bc, true
			}
		}
	}
	return nil, false
}

func NewVMWithModuleLoader(chunk Chunk, stdout io.Writer, loader ModuleLoader) *VM {
	return newLoaderVM(newVMWithCapacities(chunk, stdout, mainVMCapacities).ownProgram(), loader)
}

func NewWorkerVMWithModuleLoader(chunk Chunk, stdout io.Writer, loader ModuleLoader) *VM {
	return newLoaderVM(newVMWithCapacities(chunk, stdout, workerVMCapacities), loader)
}

func newLoaderVM(vm *VM, loader ModuleLoader) *VM {
	vm.moduleLoader = loader
	// Conversion context set on this VM's own registry after moduleLoader is assigned; serialize/deserialize routes through the loader (a fresh exclusive worker per call) with no process-global, so no partially built VM is ever published.
	vm.instanceInvokerFn = vm.loaderInstanceInvoker(loader)
	vm.classDeserializerFn = vm.loaderClassDeserializer(loader)
	vm.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: vm.instanceInvokerFn, ClassDeserializer: vm.classDeserializerFn, ClassFields: vm.classFieldsForConversion, ResolveType: vm.resolveConversionType, StreamWriter: vm.writeJSONBytes, CopyHooks: vm.copyHooks()})
	return vm
}

// loaderInstanceInvoker dispatches an instance method (e.g. __serialize) through the loader; the existence check reads only immutable class and chunk metadata so a value without the method never acquires a worker.
func (vm *VM) loaderInstanceInvoker(loader ModuleLoader) native.InstanceInvokerFunc {
	return func(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error) {
		if instance == nil || instance.Class == nil {
			return nil, false, nil
		}
		if !classOrDefaultHasMethod(loader, nil, "", instance.Class, method) {
			return nil, false, nil
		}
		result, err := loader.CallModuleMethod(instance.Class.Module, instance.Class.Name, method, instance, args, vm)
		if err != nil {
			return nil, false, bridgedError(err)
		}
		return result, true, nil
	}
}

// classHasMethod walks the immutable class + parent chain (race-safe) for a method, so inherited dunders like __serialize are found without touching a VM's mutable lookup cache.
func classHasMethod(class *runtime.Class, method string) bool {
	lower := strings.ToLower(method)
	for c := class; c != nil; c = c.Parent {
		if len(c.Methods[lower]) > 0 {
			return true
		}
	}
	return false
}

// loaderClassDeserializer deserializes into a class on a loader worker; a reflect-style class target resolves through FindClassByName.
func (vm *VM) loaderClassDeserializer(loader ModuleLoader) native.ClassDeserializerFunc {
	return func(classValue runtime.Value, value runtime.Value, budget *runtime.ExponentBudget) (runtime.Value, error) {
		var typeArgs []string
		if bound, isBound := classValue.(runtime.BoundClass); isBound {
			classValue, typeArgs = bound.Class, bound.TypeArgs
		}
		class, ok := classValue.(runtime.BytecodeClass)
		if !ok {
			target, isTarget := classValue.(runtime.DecoratorTarget)
			if !isTarget || target.Target != "class" || target.Class == nil {
				return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
			}
			resolved, found := loader.FindClassByName(target.Class.Name)
			if !found {
				return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
			}
			class, ok = resolved.(runtime.BytecodeClass)
			if !ok {
				return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
			}
		}
		result, err := loader.DeserializeModuleClass(class, value, typeArgs, budget, vm)
		return result, bridgedError(err)
	}
}

// Cleanup invokes the destructor of every tracked instance whose
// class declared `func ~ClassName()`. Called at program exit by the
// CLI shutdown path. Instances are visited in reverse-creation
// order so younger objects clean up first. A destructor that
// instantiates more destructor-bearing objects is handled by
// re-draining the registry, bounded by maxDepth to guard against
// pathological recursion.
func (vm *VM) Cleanup() error {
	if !vm.ownsLifetime {
		return nil
	}
	vm.sweepDestructors(false)
	return nil
}

// sweepDestructors runs the destructor sweep; with captureExit a destructor's sys.exit is returned (the last one wins) instead of reported.
func (vm *VM) sweepDestructors(captureExit bool) (exit ExitError, exited bool) {
	const maxDepth = 4
	defer vm.lifetime.Close()
	batch := vm.lifetime.End()
	if len(batch) == 0 {
		return exit, exited
	}
	defer vm.leaveCalls()()
	for depth := 0; depth < maxDepth; depth++ {
		if depth > 0 {
			if batch = vm.lifetime.End(); len(batch) == 0 {
				return exit, exited
			}
		}
		for i := len(batch) - 1; i >= 0; i-- {
			inst := batch[i]
			if inst == nil || inst.Destroyed || inst.Class == nil {
				continue
			}
			inst.Destroyed = true
			for _, failure := range vm.destroy(inst.Class.Module, inst.Class.Name, inst, 0) {
				if code, ok := runtime.SysExitCode(failure.Err); ok && captureExit {
					exit, exited = ExitError{Code: code, Destructor: failure.Class}, true
					continue
				}
				vm.reportDestructorFailure(failure)
			}
		}
	}
	return exit, exited
}

// leaveCalls hides the calls the finished run was in, which a fatal error leaves behind, and returns what brings them back.
func (vm *VM) leaveCalls() func() {
	frames, depth, trace := vm.frames, vm.savedCallDepth(), vm.pendingTraceHost
	baseline, line, native := vm.traceFrameBaseline, vm.callSiteLine, vm.hofCallLine
	body := depth.body.Sweep()
	vm.pendingTraceHost = nil
	if len(vm.frames) > 0 {
		vm.frames = make([]callFrame, 0, 8)
	}
	vm.traceFrameBaseline, vm.callSiteLine, vm.hofCallLine = 0, 0, 0
	vm.setCallDepth(callDepthState{base: int64(body.Base()), body: body})
	return func() {
		vm.frames, vm.pendingTraceHost = frames, trace
		vm.traceFrameBaseline, vm.callSiteLine, vm.hofCallLine = baseline, line, native
		vm.setCallDepth(depth)
	}
}

// CallDestructor runs a class destructor on instance, through its decorators when it has any.
func (vm *VM) CallDestructor(index int64, instance *runtime.Instance, inline bool) (runtime.Value, error) {
	if index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) && len(vm.curMod.Chunk.Functions[index].Decorators) > 0 {
		if err := vm.ensureCallableDecorators(); err != nil {
			return nil, err
		}
		if decorated, ok := vm.decoratedFunc(index); ok {
			return vm.callDecoratedMethod(index, decorated, nil, instance)
		}
	}
	if inline {
		return vm.callBytecodeInline(index, []runtime.Value{instance})
	}
	return vm.callFunctionRawHosted(index, []runtime.Value{instance}, nil, vm.wrapperLink())
}

// Lifetime returns the owner of the destructor-bearing instances this VM makes.
func (vm *VM) Lifetime() *runtime.Lifetime { return vm.lifetime }

// ShareLifetime makes this VM's instances outlive it, owned by lifetime.
func (vm *VM) ShareLifetime(lifetime *runtime.Lifetime) {
	vm.lifetime, vm.ownsLifetime = lifetime, false
}

// endLifetime ends a task's lifetime.
func (vm *VM) endLifetime() {
	vm.ownsLifetime = true
	_ = vm.Cleanup()
	vm.ownsLifetime = false
}

func (vm *VM) destructorStderr() io.Writer {
	if vm.stderr != nil {
		return vm.stderr
	}
	return limits.Stderr()
}

// destructorFailure recovers the typed throw from a destructor error; non-throw faults class as RuntimeError.
func destructorFailure(err error) runtime.Error {
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return thrown.err
	}
	return runtime.NewRecoverableError(err)
}

// GlobalsSnapshot returns a copy of the current globals as a
// []runtime.Value for callers that interoperate with the evaluator's
// environment model. Internally globals are stored as []VMValue; the
// snapshot pays the conversion cost once at the boundary.
func (vm *VM) GlobalsSnapshot() []runtime.Value {
	out := make([]runtime.Value, len(vm.globals))
	for i, v := range vm.globals {
		out[i] = settledGlobal(v).ToValue()
	}
	return out
}

// RestoreGlobals replaces the globals with a converted copy of the caller-provided []runtime.Value.
func (vm *VM) RestoreGlobals(globals []runtime.Value) {
	if cap(vm.globals) >= len(globals) {
		vm.globals = vm.globals[:len(globals)]
	} else {
		vm.globals = make([]runtime.VMValue, len(globals))
	}
	vm.curGlobals = vm.globals
	vm.globalsStamp, vm.adoptedStamp = 0, 0
	for i, v := range globals {
		vm.globals[i] = runtime.VMValueFromValue(v)
	}
}

// HasDirtyGlobals reports whether this run reassigned any module global.
func (vm *VM) HasDirtyGlobals() bool { return len(vm.dirtySlots) > 0 }

// PersistDirtyGlobals copies the slots this run reassigned back into dst (the loader's live module globals), so cross-module module-global writes persist across calls. The caller serializes access to dst.
func (vm *VM) PersistDirtyGlobals(dst []runtime.VMValue) {
	n := len(dst)
	if len(vm.globals) < n {
		n = len(vm.globals)
	}
	if len(vm.dirtyGlobals) < n {
		n = len(vm.dirtyGlobals)
	}
	for _, i := range vm.dirtySlots {
		if i < n {
			mergeGlobal(&dst[i], vm.globals[i])
		}
	}
}

// PersistDirtyGlobalsKeeping is PersistDirtyGlobals for dst named by current; when this VM adopted exactly those contents it ends up holding dst's new contents, named next, so its next adopt can skip the copy.
func (vm *VM) PersistDirtyGlobalsKeeping(dst []runtime.VMValue, current, next uint64) {
	vm.PersistDirtyGlobals(dst)
	if current == 0 || vm.adoptedStamp != current || len(vm.globals) != len(dst) || vm.bridgeActive.Load() {
		return
	}
	for _, i := range vm.dirtySlots {
		vm.globals[i] = dst[i]
	}
	vm.globalsStamp, vm.adoptedStamp = next, next
}

// MergeDirtyGlobalsFrom writes back only the global slots worker reassigned, so unrelated slots are never overwritten with a stale snapshot.
func (vm *VM) MergeDirtyGlobalsFrom(worker *VM) {
	vm.globalsMu.Lock()
	vm.mergeDirtyGlobalsLocked(worker)
	vm.globalsMu.Unlock()
}

func (vm *VM) mergeDirtyGlobalsLocked(worker *VM) {
	for _, i := range worker.dirtySlots {
		if i >= len(worker.globals) {
			continue
		}
		if i >= len(vm.globals) {
			// A request copy holds only the slots set when it was made.
			if !vm.requestCopy || ensureSlot(&vm.globals, int64(i), "global") != nil {
				continue
			}
			vm.curGlobals = vm.globals
		}
		mergeGlobal(&vm.globals[i], worker.globals[i])
		vm.globalsStamp = 0
		vm.markGlobalDirtyLocked(i)
	}
}

// detachedGlobal materialises a string accumulator so a written-back slot never shares the writer's mutable buffer.
func detachedGlobal(value runtime.VMValue) runtime.VMValue {
	value = settledGlobal(value)
	if acc, ok := value.Boxed.(*runtime.StringAccumulator); ok && value.Kind == runtime.VMKindBoxed {
		return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: acc.Materialize()}
	}
	return value
}

type consumerCall struct {
	call       *targetCall
	activation uint64
}

// EndActivation marks this VM's current call as over, so writes still in flight for it go further up the chain; call it before saving the VM's own writes, or one landing meanwhile is lost.
func (vm *VM) EndActivation() {
	// Targets are captured only after MarkBridgeActive, so without it no write-back can be merging into this activation.
	if !vm.bridgeActive.Load() {
		vm.activation.Add(1)
		return
	}
	vm.globalsMu.Lock()
	vm.activation.Add(1)
	vm.ownTargetsCache = nil
	if call := vm.targetCall; call != nil {
		if call.home {
			call.last = slices.Clone(vm.globals)
		}
		call.vm.Store(nil)
		vm.targetCall = nil
	}
	vm.globalsMu.Unlock()
}

// targetCall is one activation of a VM as a write-back target; its end clears vm, so no list keeps a finished VM reachable.
type targetCall struct {
	vm atomic.Pointer[VM]
	// home is set once a waiting generator relies on this call for its module variables, which then stay in last; guarded by the VM's globalsMu until the call ends.
	home bool
	last []runtime.VMValue
}

// targetChain lists the calls a worker's module writes may land in, nearest first; it is never changed once built, so every worker started under one call shares it.
type targetChain struct {
	call *targetCall
	next *targetChain
	// then comes after all of next: the owner of a worker that also joined its callers.
	then *targetChain
	// isolated marks a list that ends inside an isolated request.
	isolated bool
}

func (c *targetChain) over() bool { return c.call.vm.Load() == nil }

// live drops the leading targets whose call is over.
func (c *targetChain) live() *targetChain {
	for c != nil && c.over() {
		switch {
		case c.then == nil:
			c = c.next
		case c.next.live() == nil:
			c = c.then
		default:
			return c
		}
	}
	return c
}

// trimmed is live without the finished targets right after its first, so a chain of tasks that each start the next stays short.
func (c *targetChain) trimmed() *targetChain {
	c = c.live()
	if c == nil {
		return nil
	}
	next, then := c.next.live(), c.then.live()
	if next == c.next && then == c.then {
		return c
	}
	return &targetChain{call: c.call, next: next, then: then, isolated: c.isolated}
}

// endsWith reports whether owner is a single target that c already ends in.
func (c *targetChain) endsWith(owner *targetChain) bool {
	if owner.next != nil || owner.then != nil {
		return false
	}
	for c.next != nil && c.then == nil {
		c = c.next
	}
	return c.then == nil && c.call == owner.call
}

// targetWalk yields a list's targets in order.
type targetWalk struct {
	at      *targetChain
	pending []*targetChain
}

func (w *targetWalk) next() *targetChain {
	for w.at == nil {
		n := len(w.pending)
		if n == 0 {
			return nil
		}
		w.at, w.pending = w.pending[n-1], w.pending[:n-1]
	}
	c := w.at
	if c.then != nil {
		w.pending = append(w.pending, c.then)
	}
	w.at = c.next
	return c
}

// retirement is where late callbacks of a finished worker keep module state.
type retirement struct{ chain *targetChain }

// ownTargets lists where a task or generator started from vm should merge its global writes: vm, then where vm's own writes go. It runs on vm's goroutine while vm's call is live.
func (vm *VM) ownTargets() *targetChain {
	type owned struct {
		vm   *VM
		call *targetCall
	}
	var pending []owned
	var chain *targetChain
	for h := vm; h != nil; h = h.globalsOwner {
		h.MarkBridgeActive()
		h.globalsMu.Lock()
		if h.targetCall == nil {
			h.targetCall = &targetCall{}
			h.targetCall.vm.Store(h)
		}
		retired, cached, call := h.retired, h.ownTargetsCache, h.targetCall
		h.globalsMu.Unlock()
		if retired != nil {
			chain = retired.chain
			break
		}
		if cached != nil && cached.call == call {
			chain = cached
			break
		}
		pending = append(pending, owned{vm: h, call: call})
		if h.isolatedGlobals || h.globalsOwner == h {
			break
		}
	}
	for i := len(pending) - 1; i >= 0; i-- {
		h := pending[i].vm
		node := &targetChain{call: pending[i].call, isolated: h.isolatedGlobals}
		joined, owner := h.writeBackChain.trimmed(), chain.trimmed()
		switch {
		case joined == nil:
			node.next = owner
		case owner == nil || joined.endsWith(owner):
			node.next = joined
		default:
			node.next, node.then = joined, owner
		}
		node.isolated = node.isolated || joined != nil && joined.isolated || owner != nil && owner.isolated
		h.globalsMu.Lock()
		if h.targetCall == node.call {
			h.ownTargetsCache = node
		}
		h.globalsMu.Unlock()
		chain = node
	}
	return chain
}

// suspendedVisits serialises visits that pass through a suspended generator, the only ones to hold several VMs' locks at once.
var suspendedVisits sync.Mutex

// visitLiveTarget calls visit on the first VM of chain still running the same activation, holding its lock; false when none is.
func visitLiveTarget(chain *targetChain, visit func(*VM)) bool {
	walk := targetWalk{at: chain}
	for target := walk.next(); target != nil; target = walk.next() {
		vm := target.call.vm.Load()
		if vm == nil {
			continue
		}
		vm.globalsMu.Lock()
		if target.over() {
			vm.globalsMu.Unlock()
			continue
		}
		if !vm.suspended {
			defer vm.globalsMu.Unlock()
			visit(vm)
			return true
		}
		vm.globalsMu.Unlock()
		suspendedVisits.Lock()
		defer suspendedVisits.Unlock()
		return visitThroughSuspended(chain, nil, visit)
	}
	return false
}

// visitThroughSuspended is visitLiveTarget for a caller that holds suspendedVisits and the locks of held.
func visitThroughSuspended(chain *targetChain, held []*VM, visit func(*VM)) bool {
	walk := targetWalk{at: chain}
	for target := walk.next(); target != nil; target = walk.next() {
		vm := target.call.vm.Load()
		// A generator's own task may have taken its last step, which leads back here.
		if vm == nil || slices.Contains(held, vm) {
			continue
		}
		vm.globalsMu.Lock()
		done := false
		if !target.over() {
			if !vm.suspended {
				visit(vm)
				done = true
			} else {
				// It stays locked while its consumer is visited, so it cannot resume and miss the write.
				done = visitThroughSuspended(vm.suspension, append(held, vm), visit)
			}
		}
		vm.globalsMu.Unlock()
		if done {
			return true
		}
	}
	return false
}

// consumerTargets lists where writes go while generator root is not running: the calls its last step ran for.
func (root *VM) consumerTargets() *targetChain {
	if !root.bridgeActive.Load() {
		return nil
	}
	owner := root.generatorOwner
	if owner == nil {
		return root.stepCallers
	}
	if last := root.consumerCall; last.call == nil || last.call.vm.Load() != owner || last.activation != owner.activation.Load() {
		root.consumer = owner.ownTargets()
		root.consumerCall = consumerCall{call: root.consumer.call, activation: owner.activation.Load()}
	}
	return root.consumer
}

// suspend sends task writes meant for this generator worker to targets instead; call it before handing its own writes on.
func (vm *VM) suspend(targets *targetChain) {
	if !vm.bridgeActive.Load() {
		return
	}
	vm.globalsMu.Lock()
	vm.suspended, vm.suspension = true, targets
	vm.globalsMu.Unlock()
}

// resume brings vm's globals up to date and takes task writes again; root is the generator vm runs for.
func (vm *VM) resume(root *VM) {
	shared := vm.bridgeActive.Load()
	if vm == root {
		root.beginStep()
	}
	if shared {
		if vm == root && root.generatorOwner == nil {
			suspendedVisits.Lock()
			defer suspendedVisits.Unlock()
		}
		vm.globalsMu.Lock()
		defer vm.globalsMu.Unlock()
	}
	vm.reclaimGlobals()
	if vm == root {
		root.loadGeneratorGlobals(shared)
	} else {
		vm.RefreshGlobalsFrom(root)
	}
	if shared {
		vm.suspended, vm.suspension = false, nil
	}
}

// steppedHere reports whether this generator is taking a step on its stepper's call chain, which then answers for other modules before the generator's creator does.
func (vm *VM) steppedHere() bool { return vm.generatorRoot && vm.wrapperHost != nil }

// outerCallerTargets lists, by module, where a call back into each other module on vm's call chain keeps that module's variables.
func (vm *VM) outerCallerTargets() map[string]*targetChain {
	c := callChainFrom(vm)
	return chainTargets(&c, vm.moduleName)
}

// chainTargets is outerCallerTargets for the rest of c, leaving out module skip. A generator keeps the part past itself for the step, so nested generators do not each walk the whole chain.
func chainTargets(c *callChain, skip string) map[string]*targetChain {
	var out map[string]*targetChain
	add := func(module string, chain *targetChain) {
		if _, nearer := out[module]; nearer || chain == nil || module == skip {
			return
		}
		if out == nil {
			out = map[string]*targetChain{}
		}
		out[module] = chain
	}
	for ; c.at != nil; c.next() {
		h := c.at
		if h.moduleName != skip {
			if _, nearer := out[h.moduleName]; !nearer {
				if h.hostsForeignBody {
					add(h.moduleName, h.writeBackChain.live())
				} else {
					add(h.moduleName, h.ownTargets())
				}
			}
		}
		stepped := h.steppedHere()
		if stepped {
			if !h.stepOuterKnown {
				c.next()
				h.stepOuter, h.stepOuterKnown = chainTargets(c, h.moduleName), true
			}
			for module, chain := range h.stepOuter {
				add(module, chain)
			}
		}
		for module, chain := range h.callerTargets {
			add(module, chain.live())
		}
		if stepped {
			break
		}
	}
	return out
}

// ModuleHolder returns the nearest VM on vm's call chain running module, and the write-back targets for module of the calls that led to vm's task when those come first. It walks the chain, so ask MayReach first.
func (vm *VM) ModuleHolder(module string) (*VM, *targetChain) {
	if vm == nil {
		return nil, nil
	}
	holder, callers, _ := vm.moduleHolder(module)
	if callers != nil {
		holder = vm.GlobalsOwnerFor(module)
	}
	return holder, callers
}

// moduleHolder finds who holds module's variables for a call from vm: the nearest VM on its call chain running module, else the calls that led to vm's task, else those a generator on the chain was created in; false when none does. It walks the chain, so ask MayReach first.
func (vm *VM) moduleHolder(module string) (*VM, *targetChain, bool) {
	var origin *targetChain
	for c := callChainFrom(vm); c.at != nil; c.next() {
		h := c.at
		if h.moduleName == module {
			if h.hostsForeignBody {
				return nil, h.writeBackChain, true
			}
			return h, nil, true
		}
		if chain := h.callerTargets[module]; chain != nil {
			if !h.steppedHere() {
				return nil, chain, true
			}
			if chain = chain.live(); chain != nil {
				origin = chain
			}
		}
	}
	return nil, origin, origin != nil
}

// JoinCallers makes this worker share its module's variables with the first of chain still running, if any.
func (vm *VM) JoinCallers(chain *targetChain) {
	vm.writeBackChain = chain
	visitLiveTarget(chain, func(target *VM) { vm.RefreshGlobalsVM(target.globals, target.stampGlobalsLocked()) })
}

// CallerVariable reads a module's global from the first of chain still running; false when none is.
func CallerVariable(chain *targetChain, slot int64) (runtime.Value, bool) {
	var value runtime.Value
	found := false
	visitLiveTarget(chain, func(target *VM) {
		if slot >= 0 && int(slot) < len(target.globals) {
			value, found = GlobalSlotValue(target.globals[slot])
		}
	})
	return value, found
}

// MergeIntoCallers merges this worker's writes into the first of its joined callers still running; false when there is none.
func (vm *VM) MergeIntoCallers() bool {
	return visitLiveTarget(vm.writeBackChain, func(target *VM) { target.mergeDirtyGlobalsLocked(vm) })
}

func (worker *VM) applyWriteBack(chain *targetChain) {
	worker.SetPersistGlobals(true)
	worker.writeBackChain = chain
	worker.isolatedGlobals = chain != nil && chain.isolated
}

// dropTargets forgets a finished task worker's lists, which would otherwise keep every ancestor reachable through it.
func (worker *VM) dropTargets() {
	worker.writeBackChain = nil
	worker.dropCallerTargets()
}

// refreshGlobalsFromChain reloads globals from the first write-back target still running its call, else the module's live state.
func (worker *VM) refreshGlobalsFromChain() { worker.refreshGlobalsThrough(visitLiveTarget) }

func (worker *VM) refreshGlobalsThrough(visit func(*targetChain, func(*VM)) bool) {
	refresh := func(target *VM) { worker.RefreshGlobalsVM(target.globals, target.stampGlobalsLocked()) }
	if visit(worker.stepCallers, refresh) || visit(worker.writeBackChain, refresh) {
		return
	}
	if !worker.isolatedGlobals && worker.moduleLoader != nil && worker.ModuleName() != "" {
		worker.moduleLoader.RefreshModuleGlobals(worker)
	}
}

// lockProgramWrite keeps request copies out around an in-place write made outside an isolated request.
func (vm *VM) lockProgramWrite() bool {
	return vm.isolationScope == nil && runtime.ProgramStateGuarded() && runtime.LockProgramWrite()
}

// generatorGlobalsRoot returns the generator worker whose globals a yield on vm must sync, or nil.
func (vm *VM) generatorGlobalsRoot(pipe *runtime.GeneratorPipe) *VM {
	if vm.generatorRoot {
		return vm
	}
	if owner := vm.globalsOwner; owner != nil && owner.generatorRoot && owner.generatorPipe == pipe {
		return owner
	}
	return nil
}

// beginStep puts generator root on the call chain of the VM that asked for this step or close, and finds who holds root's module variables for that VM.
func (root *VM) beginStep() {
	root.endStep()
	stepper, ok := root.generatorPipe.Stepper().(*VM)
	if !ok || stepper == root || stepper.isolationScope != root.isolationScope {
		return
	}
	root.linkStep(stepper)
	if stepper.MayReach(root.moduleID) {
		root.generatorOwner, root.stepCallers, _ = stepper.moduleHolder(root.moduleName)
	}
}

// endStep takes root off its stepper's call chain; nothing may run on root until its next step.
func (root *VM) endStep() {
	root.endFamilyStep()
	root.linkStep(nil)
	root.generatorOwner, root.stepCallers = nil, nil
	root.stepOuter, root.stepOuterKnown = nil, false
}

// loadGeneratorGlobals reloads a generator's module globals as its stepper sees them, else as its creator's chain does; shared means it holds its own lock and suspendedVisits.
func (root *VM) loadGeneratorGlobals(shared bool) {
	if owner := root.generatorOwner; owner != nil {
		root.RefreshGlobalsFrom(owner)
		return
	}
	visit := visitLiveTarget
	if shared {
		visit = func(chain *targetChain, refresh func(*VM)) bool {
			return visitThroughSuspended(chain, []*VM{root}, refresh)
		}
	}
	root.refreshGlobalsThrough(visit)
	if home := root.globalsHome; len(root.globals) == 0 && home != nil && home.vm.Load() == nil {
		root.restoreGlobalsVM(home.last)
	}
}

// storeGeneratorGlobals writes a generator's global writes to where its last step read them.
func (root *VM) storeGeneratorGlobals() {
	if !root.HasDirtyGlobals() {
		return
	}
	if owner := root.generatorOwner; owner != nil {
		owner.MergeDirtyGlobalsFrom(root)
	} else {
		root.writeBackGlobals()
	}
	root.clearDirtyGlobals()
}

// syncGeneratorGlobalsOut hands vm's global writes to its generator root and on to the stepper before a yield.
func (vm *VM) syncGeneratorGlobalsOut(root *VM) {
	targets := root.consumerTargets()
	root.suspend(targets)
	if vm != root {
		vm.suspend(targets)
	}
	if vm != root && vm.HasDirtyGlobals() {
		root.MergeDirtyGlobalsFrom(vm)
		vm.clearDirtyGlobals()
	}
	root.storeGeneratorGlobals()
	if runtime.GeneratorsCrowded() && root.canReloadGlobals() {
		root.releaseGlobals()
		if vm != root {
			vm.releaseGlobals()
		}
	}
	if vm != root {
		vm.endFamilyStep()
	}
	root.endStep()
}

// canReloadGlobals reports whether generator root finds its module variables again without its own copy, whoever takes the next step.
func (root *VM) canReloadGlobals() bool {
	if root.moduleName != "" && !root.isolatedGlobals && root.moduleLoader != nil {
		return true
	}
	if root.globalsHome == nil || root.globalsHome.vm.Load() == nil {
		root.globalsHome = root.writeBackChain.home()
	}
	return root.globalsHome != nil
}

// home marks and returns the last call of c still running, whose variables outlast the others'.
func (c *targetChain) home() *targetCall {
	var last *targetCall
	walk := targetWalk{at: c}
	for target := walk.next(); target != nil; target = walk.next() {
		if vm := target.call.vm.Load(); vm != nil && !vm.generatorRoot {
			last = target.call
		}
	}
	if last == nil {
		return nil
	}
	vm := last.vm.Load()
	if vm == nil {
		return nil
	}
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	if last.vm.Load() == nil {
		return nil
	}
	last.home = true
	return last
}

type droppedGlobals struct {
	slots          []runtime.VMValue
	stamp, adopted uint64
}

// releaseGlobals lets a collection take a waiting generator's copy of the module variables, which may hold the generator itself.
func (vm *VM) releaseGlobals() {
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	spare := vm.spareGlobals.Value()
	if spare == nil {
		spare = &droppedGlobals{}
		vm.spareGlobals = weak.Make(spare)
	}
	spare.slots, spare.stamp, spare.adopted = vm.globals, vm.globalsStamp, vm.adoptedStamp
	vm.globals, vm.curGlobals = nil, nil
	vm.globalsStamp, vm.adoptedStamp = 0, 0
}

// reclaimGlobals takes back what releaseGlobals dropped, if it is still there.
func (vm *VM) reclaimGlobals() {
	if vm.globals != nil {
		return
	}
	if spare := vm.spareGlobals.Value(); spare != nil {
		vm.globals, vm.curGlobals = spare.slots, spare.slots
		vm.globalsStamp, vm.adoptedStamp = spare.stamp, spare.adopted
	}
}

// syncGeneratorGlobalsIn reloads live module globals when a generator resumes or is closed.
func (vm *VM) syncGeneratorGlobalsIn(root *VM) {
	root.resume(root)
	if vm != root {
		vm.resume(root)
	}
}

// yieldTo delivers value and waits at the yield; when the generator is dropped there, nothing its calls hold may keep the generators they were walking alive.
func (vm *VM) yieldTo(pipe *runtime.GeneratorPipe, root *VM, value runtime.Value) bool {
	dropped := true
	defer func() {
		if !dropped {
			return
		}
		vm.EndActivation()
		vm.openGenerators = nil
		if root != nil {
			root.EndActivation()
			root.openGenerators = nil
		}
	}()
	resumed, kept := pipe.YieldKeeping(value, vm.putAside())
	dropped = false
	vm.takeBack(kept)
	return resumed
}

// waitingValues are the values the calls of a waiting generator hold.
type waitingValues struct {
	stack, localsStack []runtime.VMValue
	constantsExtra     []runtime.Value
	openGenerators     []openGenerator
	defers             [][]deferredAction
}

// putAside empties vm of the values its calls hold, so a dropped generator goes in the same collection as the ones only it holds; nil when too few generators wait for that to matter.
func (vm *VM) putAside() any {
	if !runtime.GeneratorsCrowded() {
		return nil
	}
	kept := vm.spareWaiting
	if kept == nil {
		kept = &waitingValues{}
	}
	*kept = waitingValues{stack: vm.stack, localsStack: vm.localsStack, constantsExtra: vm.constantsExtra, openGenerators: vm.openGenerators, defers: vm.defers}
	vm.spareWaiting, vm.stack, vm.localsStack, vm.constantsExtra, vm.openGenerators, vm.defers = nil, nil, nil, nil, nil, nil
	return kept
}

func (vm *VM) takeBack(aside any) {
	kept, ok := aside.(*waitingValues)
	if !ok {
		return
	}
	vm.stack, vm.localsStack, vm.constantsExtra, vm.openGenerators, vm.defers = kept.stack, kept.localsStack, kept.constantsExtra, kept.openGenerators, kept.defers
	*kept = waitingValues{}
	vm.spareWaiting = kept
}

func (vm *VM) clearDirtyGlobals() {
	for _, i := range vm.dirtySlots {
		if i < len(vm.dirtyGlobals) {
			vm.dirtyGlobals[i] = false
		}
	}
	vm.dirtySlots = vm.dirtySlots[:0]
}

// writeBackGlobals merges a finished worker's global writes into the first target still running the same activation, else its module record.
func (worker *VM) writeBackGlobals() {
	if !worker.HasDirtyGlobals() {
		return
	}
	merge := func(target *VM) { target.mergeDirtyGlobalsLocked(worker) }
	if visitLiveTarget(worker.stepCallers, merge) || visitLiveTarget(worker.writeBackChain, merge) {
		return
	}
	if !worker.isolatedGlobals && worker.moduleLoader != nil && worker.ModuleName() != "" {
		worker.moduleLoader.PersistModuleGlobals(worker)
	}
}

// AdoptGlobalsFrom gives this worker owner's globals and records owner as the VM its writes merge back into.
func (vm *VM) AdoptGlobalsFrom(owner *VM) {
	owner.MarkBridgeActive()
	vm.SetPersistGlobals(true)
	owner.CopyGlobalsTo(vm)
	vm.globalsOwner = owner
}

// MergeGlobalsToOwner writes this worker's reassigned globals back to the VM it adopted them from.
func (vm *VM) MergeGlobalsToOwner() {
	if vm.HasDirtyGlobals() && vm.MergeIntoCallers() {
		return
	}
	owner := vm.globalsOwner
	if owner == nil || owner == vm {
		if vm.writeBackChain != nil {
			vm.writeBackGlobals()
		}
		return
	}
	owner.globalsMu.Lock()
	retired := owner.retired
	if retired == nil {
		owner.mergeDirtyGlobalsLocked(vm)
	}
	owner.globalsMu.Unlock()
	if retired != nil {
		vm.applyWriteBack(retired.chain)
		vm.writeBackGlobals()
	}
}

// Retire marks a finishing worker whose callbacks may still run, so they use live module state instead of the worker's; call it before EndActivation.
func (vm *VM) Retire() {
	if vm.escapedRefs.Load() == 0 || vm.isolatedGlobals {
		return
	}
	if (vm.globalsOwner == nil || vm.globalsOwner == vm) && vm.isolationScope != nil {
		return
	}
	chain := vm.ownTargets()
	if chain.isolated {
		return
	}
	vm.globalsMu.Lock()
	vm.retired = &retirement{chain: chain}
	vm.globalsMu.Unlock()
}

// GlobalsOwnerFor returns the nearest VM on vm's call chain running module, or nil.
func (vm *VM) GlobalsOwnerFor(module string) *VM {
	if !vm.MayReachModule(module) {
		return nil
	}
	for c := callChainFrom(vm); c.at != nil; c.next() {
		if h := c.at; h.moduleName == module && !h.hostsForeignBody {
			return h
		}
	}
	return nil
}

// HasGlobalsOwner reports whether this worker merges its globals into another VM rather than a module record.
func (vm *VM) HasGlobalsOwner() bool { return vm.globalsOwner != nil }

// MarkBridgeActive makes this VM's global writes take the locked path, since a worker may merge into its globals.
func (vm *VM) MarkBridgeActive() { vm.bridgeActive.Store(true) }

// GlobalsSnapshotVM returns a copy of the raw VM globals, counting later writes from there and avoiding the VMValue<->Value round-trip a loader pays restoring an immutable module snapshot every cross-module call.
func (vm *VM) GlobalsSnapshotVM() []runtime.VMValue {
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	vm.clearDirtyGlobals()
	out := make([]runtime.VMValue, len(vm.globals))
	for i, value := range vm.globals {
		out[i] = settledOnce(value)
	}
	return out
}

// RestoreGlobalsVM copies a pre-converted VMValue snapshot into the globals buffer (memmove), the fast path for a stable immutable module snapshot.
func (vm *VM) RestoreGlobalsVM(globals []runtime.VMValue) {
	if cap(vm.globals) >= len(globals) {
		vm.globals = vm.globals[:len(globals)]
	} else {
		vm.globals = make([]runtime.VMValue, len(globals))
	}
	copy(vm.globals, globals)
	vm.curGlobals = vm.globals
	vm.globalsStamp, vm.adoptedStamp = 0, 0
}

// AdoptGlobalsVM is RestoreGlobalsVM for a source whose contents are named by stamp; it skips the copy when this VM already holds them.
func (vm *VM) AdoptGlobalsVM(globals []runtime.VMValue, stamp uint64) {
	vm.adoptGlobals(globals, stamp)
	vm.classDeclTracking = false
}

// RefreshGlobalsVM replaces a running VM's globals with a module's live copy, keeping its class-declaration state.
func (vm *VM) RefreshGlobalsVM(globals []runtime.VMValue, stamp uint64) {
	vm.adoptGlobals(globals, stamp)
}

// RefreshGlobalsFrom is RefreshGlobalsVM reading src's globals under its lock.
func (vm *VM) RefreshGlobalsFrom(src *VM) {
	src.globalsMu.Lock()
	vm.RefreshGlobalsVM(src.globals, src.stampGlobalsLocked())
	src.globalsMu.Unlock()
}

// AdoptStampedGlobals is AdoptGlobalsVM for a VM already holding the contents stamp names; false means the caller must copy them.
func (vm *VM) AdoptStampedGlobals(stamp uint64) bool {
	if stamp == 0 || vm.globalsStamp != stamp {
		return false
	}
	vm.adoptedStamp = stamp
	vm.classDeclTracking = false
	return true
}

// ClearGlobals drops every global, including ones a pooled VM kept across reuse.
func (vm *VM) ClearGlobals() {
	clear(vm.globals)
	vm.globalsStamp, vm.adoptedStamp = 0, 0
	vm.classDeclTracking = false
}

var globalsStamps atomic.Uint64

// NewGlobalsStamp returns a process-unique name for one version of a globals slice.
func NewGlobalsStamp() uint64 { return globalsStamps.Add(1) }

// stampGlobalsLocked names the current globals contents; the caller holds globalsMu.
func (vm *VM) stampGlobalsLocked() uint64 {
	if vm.globalsStamp == 0 {
		vm.globalsStamp = NewGlobalsStamp()
	}
	return vm.globalsStamp
}

func (vm *VM) adoptGlobals(globals []runtime.VMValue, stamp uint64) {
	if stamp != 0 && vm.globalsStamp == stamp && len(vm.globals) == len(globals) {
		vm.adoptedStamp = stamp
		return
	}
	vm.restoreGlobalsVM(globals)
	vm.globalsStamp, vm.adoptedStamp = stamp, stamp
}

// CopyGlobalsTo hands this VM's globals to a worker VM without boxing them into runtime.Values.
func (vm *VM) CopyGlobalsTo(dst *VM) {
	vm.globalsMu.Lock()
	dst.adoptGlobals(vm.globals, vm.stampGlobalsLocked())
	vm.globalsMu.Unlock()
	vm.decoratorMu.Lock()
	dst.classDeclTracking = vm.classDeclTracking
	dst.decoratingClasses = snapshotDecoratingClasses(vm.decoratingClasses)
	vm.decoratorMu.Unlock()
}

// restoreGlobalsVM is the VM-internal fast path used when one VM hands
// its globals to a wrapper / generator VM. It copies the VMValue slice
// directly without round-tripping through runtime.Value.
func (vm *VM) restoreGlobalsVM(globals []runtime.VMValue) {
	vm.globals = append(vm.globals[:0], globals...)
	vm.curGlobals = vm.globals
	vm.globalsStamp, vm.adoptedStamp = 0, 0
}

func (vm *VM) FunctionDecoratorState() FunctionDecoratorState {
	return FunctionDecoratorState{
		decorated:           copyRuntimeValueMap(vm.decoratedFuncs),
		decoratedClasses:    copyRuntimeValueMap(vm.decoratedClasses),
		applied:             vm.decoratorsApplied,
		methodReceiverFuncs: copyBoolMap(vm.methodReceiverFuncs),
		pending:             copyBoolMap(vm.pendingDecorations),
	}
}

// AsApplied marks the state as already decorated so a VM restoring it never runs decorators itself.
func (state FunctionDecoratorState) AsApplied() FunctionDecoratorState {
	state.applied = true
	return state
}

func (vm *VM) RestoreFunctionDecoratorState(state FunctionDecoratorState) {
	vm.decoratorsApplied = state.applied
	// nil, not an empty-map copy: an undecorated module restores these every cross-module call, and a pooled worker only reads them (decoratorsApplied is true, so it never populates them).
	if len(state.decorated) > 0 {
		vm.decoratedFuncs = copyRuntimeValueMap(state.decorated)
	} else {
		vm.decoratedFuncs = nil
	}
	if len(state.decoratedClasses) > 0 {
		vm.decoratedClasses = copyRuntimeValueMap(state.decoratedClasses)
	} else {
		vm.decoratedClasses = nil
	}
	if len(state.methodReceiverFuncs) > 0 {
		vm.methodReceiverFuncs = copyBoolMap(state.methodReceiverFuncs)
	} else {
		vm.methodReceiverFuncs = nil
	}
	if len(state.pending) > 0 {
		vm.pendingDecorations = copyBoolMap(state.pending)
	} else {
		vm.pendingDecorations = nil
	}
}

// InterfaceFallbackState carries a module's runtime interface-default tables
// (built at OpDefineClass) so cross-module-spawned VMs can resolve interface
// default methods and interface-provided fields, mirroring globals/decorator
// state restoration.
type InterfaceFallbackState struct {
	fallbacks   map[int64]map[string]crossModuleDefault
	extraFields map[int64][]extraField
}

func (vm *VM) InterfaceFallbackState() InterfaceFallbackState {
	fallbacks := make(map[int64]map[string]crossModuleDefault, len(vm.interfaceFallbacks))
	for idx, methods := range vm.interfaceFallbacks {
		inner := make(map[string]crossModuleDefault, len(methods))
		for name, def := range methods {
			inner[name] = def
		}
		fallbacks[idx] = inner
	}
	extras := make(map[int64][]extraField, len(vm.interfaceExtraFields))
	for idx, fields := range vm.interfaceExtraFields {
		extras[idx] = append([]extraField(nil), fields...)
	}
	return InterfaceFallbackState{fallbacks: fallbacks, extraFields: extras}
}

// LiveInterfaceFallbackState is InterfaceFallbackState for a worker on another goroutine; workers share the cached copy read-only.
func (vm *VM) LiveInterfaceFallbackState() InterfaceFallbackState {
	vm.decoratorMu.Lock()
	defer vm.decoratorMu.Unlock()
	if vm.ifaceSnapshot == nil {
		state := vm.InterfaceFallbackState()
		vm.ifaceSnapshot = &state
	}
	return *vm.ifaceSnapshot
}

func (vm *VM) RestoreInterfaceFallbackState(state InterfaceFallbackState) {
	if state.fallbacks != nil {
		vm.interfaceFallbacks = state.fallbacks
	}
	if state.extraFields != nil {
		vm.interfaceExtraFields = state.extraFields
	}
}

func (vm *VM) noteEscape() { vm.escapedRefs.Add(1) }

// ResetForReuse clears per-run state so a pooled VM can host another call against the same chunk.
func (vm *VM) ResetForReuse() { vm.resetForReuse() }

// Recyclable reports whether this VM handed out no vm-capturing
// closures during its run (safe to pool).
func (vm *VM) Recyclable() bool { return vm.escapedRefs.Load() == 0 }

func (vm *VM) resetForReuse() {
	if len(vm.leases) > 0 {
		vm.releaseLeases()
	}
	vm.strAppend.Reset()
	// A stamped copy is kept so the next borrow of this VM can skip recopying the same globals.
	if vm.globalsStamp == 0 {
		clear(vm.globals)
	}
	// Only slots up to each high-water mark were ever written; clearing the
	// whole capacity on every pooled cross-module call dominated busy
	// multi-worker runs (it zeroed ~90 KB per call and saturated memory
	// bandwidth).
	clear(vm.stack[:min(vm.stackHigh, cap(vm.stack))])
	clear(vm.localsStack[:min(vm.localsHigh, cap(vm.localsStack))])
	clear(vm.frames[:min(vm.framesHigh, cap(vm.frames))])
	vm.stackHigh, vm.localsHigh, vm.framesHigh = 0, 0, 0
	for _, actions := range vm.defers[:cap(vm.defers)] {
		clear(actions[:cap(actions)])
	}
	vm.stack = vm.stack[:0]
	vm.localsStack = vm.localsStack[:0]
	vm.frames = vm.frames[:0]
	if cap(vm.stack) > 4096 {
		vm.stack = make([]runtime.VMValue, 0, 256)
	}
	localLimit := max(4096, int(vm.chunk.TopLevelLocalCount)*4)
	if cap(vm.localsStack) > localLimit {
		vm.localsStack = make([]runtime.VMValue, 0, max(256, int(vm.chunk.TopLevelLocalCount)))
	}
	if cap(vm.frames) > 1024 {
		vm.frames = make([]callFrame, 0, 256)
	}
	if cap(vm.defers) > 1024 {
		vm.defers = make([][]deferredAction, 1, 64)
	}
	if cap(vm.defers) > 0 {
		vm.defers = vm.defers[:1]
		vm.defers[0] = vm.defers[0][:0]
	} else {
		vm.defers = make([][]deferredAction, 1, 64)
	}
	vm.clearDirtyGlobals()
	vm.globalsOwner = nil
	vm.writeBackChain = nil
	vm.hostsForeignBody = false
	vm.suspended, vm.suspension, vm.consumer, vm.consumerCall = false, nil, nil, consumerCall{}
	vm.globalsHome, vm.spareGlobals = nil, weak.Pointer[droppedGlobals]{}
	vm.stepCallers, vm.ownTargetsCache = nil, nil
	vm.stepOuter, vm.stepOuterKnown = nil, false
	vm.isolatedGlobals = false
	vm.retired = nil
	vm.EndActivation()
	vm.pendingThrow = nil
	vm.pendingExit, vm.pendingExitCode = false, 0
	vm.exceptionHandlers = vm.exceptionHandlers[:0]
	vm.constantsExtra, vm.wrapperTail = nil, nil
	vm.isolationScope = nil
	vm.runEntryIP = 0
	vm.runInlineExitDepth = -1
	vm.traceFrameBaseline = 0
	vm.traceHost, vm.pendingTraceHost, vm.traceHostLine, vm.traceHostOwned, vm.runBody = nil, nil, 0, false, 0
	vm.traceHostDecorated, vm.decoratedCall = "", ""
	vm.inDispatchLoop = false
	vm.ShareLifetime(nil)
	vm.typeArgHandoff = nil
	vm.pendingReturn = returnSite{}
	vm.pendingTypeBindings = nil
	vm.pendingCallTypeArgs = nil
	vm.forwardThis = nil
	vm.forwardOwner = receiverOwner{}
	vm.generatorExecution = false
	vm.generatorPipe = nil
	vm.generatorRoot = false
	vm.generatorOwner = nil
	vm.setCallDepth(callDepthState{})
	vm.openGenerators = nil
	// nil, not a fresh map: the loader path overwrites these via RestoreInterfaceFallbackState and the wrapper-callVM path only reads them; only class-definition (load) writes them, never a pooled worker.
	vm.interfaceFallbacks = nil
	vm.interfaceExtraFields = nil
	// Loads first: a plain atomic load is far cheaper than a store, and these are nearly always already clear.
	if vm.bridgeActive.Load() {
		vm.bridgeActive.Store(false)
	}
	if vm.escapedRefs.Load() != 0 {
		vm.escapedRefs.Store(0)
	}
	vm.unlink()
	vm.expected = nil
	vm.profileParent = nil
	vm.reentryActive = false
	vm.reentryDepth = 0
	vm.curMod.Chunk = vm.chunk
}

func (vm *VM) prepareFunctionTypeMetadata() {
	hasCallSitePolymorphism := false
	recordOwners(vm.chunk.Functions, vm.chunk.Classes)
	for i := range vm.chunk.Functions {
		function := &vm.chunk.Functions[i]
		function.typeParamSet = functionTypeParameterSetOrNil(*function)
		function.matchTypeParams = functionMatchTypeParams(*function)
		function.requiresParamValidation = functionRequiresParamValidation(*function)
		function.paramWiden = functionParamWiden(*function)
		function.constructorFlag = constructorFlagFor(function.Name)
		function.frameMeta = newFrameMeta(*function, vm.typeSpec)
		function.simpleEntry, function.thisReceiver = functionEntryShape(function)
		if function.Async || function.IsGenerator || len(function.Decorators) > 0 {
			hasCallSitePolymorphism = true
		}
		if len(function.ParamTypes) == 0 {
			continue
		}
		function.paramTypeSpecs = make([]vmTypeSpec, len(function.ParamTypes))
		for j, typ := range function.ParamTypes {
			if typ != "" {
				function.paramTypeSpecs[j] = vm.typeSpec(typ)
			}
		}
	}
	if !hasCallSitePolymorphism {
		for i := range vm.chunk.Classes {
			if vm.chunk.Classes[i].hasDecorators() {
				hasCallSitePolymorphism = true
				break
			}
		}
	}
	vm.requiresCallSitePolymorphism = hasCallSitePolymorphism
	vm.typeAssertSpecs = buildTypeAssertTable(vm.chunk, vm.typeSpec)
	for i := range vm.chunk.Functions {
		markLeanEntry(&vm.chunk.Functions[i], vm.chunk.Instructions)
	}
}

// takeCallArgsBuffer returns a []runtime.Value of length size, reusing
// a previously released slice from the per-VM free list when one with
// sufficient capacity is available. Pair every call with
// releaseCallArgsBuffer; the slice must not escape the call boundary.
func (vm *VM) takeCallArgsBuffer(size int) []runtime.Value {
	for i := len(vm.callArgsFree) - 1; i >= 0; i-- {
		buf := vm.callArgsFree[i]
		if cap(buf) < size {
			continue
		}
		vm.callArgsFree[i] = vm.callArgsFree[len(vm.callArgsFree)-1]
		vm.callArgsFree = vm.callArgsFree[:len(vm.callArgsFree)-1]
		return buf[:size]
	}
	return make([]runtime.Value, size)
}

func (vm *VM) releaseCallArgsBuffer(buf []runtime.Value) {
	if cap(buf) == 0 {
		return
	}
	clear(buf)
	vm.callArgsFree = append(vm.callArgsFree, buf[:0])
}

func (vm *VM) pushLocalsStackFrame(frame *callFrame, localCount int, shares bool) {
	vm.pushLocalsStackFrameSkip(frame, localCount, shares, 0)
}

// pushLocalsStackFrameSkip is pushLocalsStackFrame with the first
// skipLeading slots left unzeroed; the caller must overwrite them
// before any opcode runs (the fast call path's param copy).
func (vm *VM) pushLocalsStackFrameSkip(frame *callFrame, localCount int, shares bool, skipLeading int) {
	if shares {
		frame.basePointer = vm.currentFrameBP
	} else {
		frame.basePointer = len(vm.localsStack)
	}
	frame.localCount = localCount
	vm.currentFrameBP = frame.basePointer
	vm.ensureLocalsStackFrom(frame.basePointer+localCount, frame.basePointer+skipLeading)
}

func (vm *VM) ensureLocalsStack(end int) {
	vm.ensureLocalsStackFrom(end, 0)
}

func (vm *VM) ensureLocalsStackFrom(end, clearFrom int) {
	cur := len(vm.localsStack)
	if end <= cur {
		return
	}
	if end > vm.localsHigh {
		vm.localsHigh = end
	}
	if end > cap(vm.localsStack) {
		newCap := cap(vm.localsStack) * 2
		if newCap < end {
			newCap = end
		}
		grown := make([]runtime.VMValue, end, newCap)
		copy(grown, vm.localsStack)
		vm.localsStack = grown
		return
	}
	vm.localsStack = vm.localsStack[:end]
	if clearFrom < cur {
		clearFrom = cur
	}
	if clearFrom < end {
		clear(vm.localsStack[clearFrom:end])
	}
}

func (vm *VM) popLocalsStackFrame(frame *callFrame) {
	if !frame.shared && frame.basePointer < len(vm.localsStack) {
		releaseBoxed(vm.localsStack[frame.basePointer:])
		vm.localsStack = vm.localsStack[:frame.basePointer]
	}
	if len(vm.frames) > 1 {
		vm.currentFrameBP = vm.frames[len(vm.frames)-2].basePointer
	} else {
		vm.currentFrameBP = 0
	}
}

// SetHoldsLoadLock marks this VM as running a module body under its loader's load lock on the calling goroutine.
func (vm *VM) SetHoldsLoadLock(held bool) { vm.holdsLoadLock = held }

func (vm *VM) SetModuleName(name string) {
	if vm.moduleName != name {
		vm.moduleName, vm.moduleID = name, ModuleNumber(name)
		vm.guardSites, vm.planSites, vm.recentPlans = nil, nil, nil
	}
}

func (vm *VM) ModuleName() string {
	return vm.moduleName
}

func (vm *VM) SetReentryHost(h *VM)    { vm.linkBorrowed(h) }
func (vm *VM) SetReentryActive(b bool) { vm.reentryActive = b }

// IncReentryDepth re-enters a borrowed worker for caller, which carries the innermost decorated-call receiver.
func (vm *VM) IncReentryDepth(caller *VM) {
	vm.reentryDepth++
	entry := vm.pushEntry(caller)
	entry.this, entry.owner, entry.depth = vm.forwardThis, vm.forwardOwner, vm.savedCallDepth()
	vm.beginEntryTrace(caller, &entry.trace)
	if caller != nil && caller != vm && caller.forwardThis != nil {
		vm.forwardThis, vm.forwardOwner = caller.forwardThis, caller.forwardOwner
	}
	if caller != nil && caller != vm {
		vm.continueCallDepth(caller)
	}
}

func (vm *VM) DecReentryDepth() int {
	vm.reentryDepth--
	if saved := vm.topEntry(); saved != nil {
		vm.forwardThis, vm.forwardOwner = saved.this, saved.owner
		vm.restoreCallDepth(saved.depth)
		vm.endEntryTrace(&saved.trace)
		vm.popEntry()
	}
	return vm.reentryDepth
}

// activeReentryHost returns the nearest borrowed-active worker reachable from vm (vm itself when active), the host a bridged callback re-enters through.
func (vm *VM) activeReentryHost() *VM {
	for h := vm; h != nil; h = h.reentryHost {
		if h.reentryActive {
			return h
		}
	}
	return nil
}

// SetPersistGlobals enables dirty-slot tracking on the lock-free setGlobal path so a loader worker's module-global writes can be written back after the call.
func (vm *VM) SetPersistGlobals(on bool) {
	vm.persistGlobals = on
}

func (vm *VM) SetModulePaths(paths []string) {
	// A pooled worker is reconfigured every cross-module call, nearly always with the same paths.
	if slices.Equal(vm.modulePaths, paths) {
		return
	}
	vm.modulePaths = append([]string(nil), paths...)
}

func (vm *VM) SetStatefulNativeCaller(caller StatefulNativeCaller) {
	vm.statefulNative = caller
}

func (vm *VM) StatefulNative() StatefulNativeCaller {
	return vm.statefulNative
}

func (vm *VM) SetMaxCallDepth(limit int) {
	if limit <= 0 {
		limit = DefaultMaxCallDepth
	}
	vm.maxCallDepth.Store(int64(limit))
}
