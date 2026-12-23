package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

type vmCapacities struct {
	stack, frames, locals, defers int
}

// Pooled loader workers start small: up to maxPooledVMs of them stay resident per module, and the buffers grow on demand.
var mainVMCapacities = vmCapacities{stack: 1024, frames: 256, locals: 256, defers: 64}
var workerVMCapacities = vmCapacities{stack: 16, frames: 4, locals: 8, defers: 2}

func NewVM(chunk Chunk, stdout io.Writer) *VM {
	return newVMWithCapacities(chunk, stdout, mainVMCapacities)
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
		vm := &VM{chunk: chunk, stdout: stdout, globals: make([]runtime.VMValue, globalSize), dirtyGlobals: make([]bool, globalSize), localsStack: make([]runtime.VMValue, 0, localsCap), stack: initialStack, frames: make([]callFrame, 0, caps.frames), defers: initialDefers, classIndex: meta.classIndex, natives: native.NewBuiltinRegistry(), nativeCache: make([]native.Function, len(chunk.Constants)), decoratedFuncs: map[int64]runtime.Value{}, decoratedClasses: map[int64]runtime.Value{}, rawFunctionCalls: map[int64]bool{}, methodReceiverFuncs: map[int64]bool{}, interfaceFallbacks: map[int64]map[string]crossModuleDefault{}, interfaceExtraFields: map[int64][]extraField{}, typeSpecCache: map[string]vmTypeSpec{}, runInlineExitDepth: -1}
		vm.maxCallDepth.Store(DefaultMaxCallDepth)
		vm.typeAssertSpecs = meta.typeAssertSpecs
		vm.requiresCallSitePolymorphism = meta.requiresCallSitePolymorphism
		vm.curMod = &ModuleContext{Chunk: chunk, classIndex: meta.classIndex, overloads: meta.overloads}
		vm.curGlobals = vm.globals
		vm.instanceInvokerFn = vm.invokeInstanceMethod
		vm.signatureFits = vm.signatureCheck
		vm.classDeserializerFn = vm.deserializeIntoClass
		vm.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: vm.instanceInvokerFn, ClassDeserializer: vm.classDeserializerFn, ClassFields: vm.classFieldsForConversion, ResolveType: vm.resolveConversionType, StreamWriter: vm.writeJSONBytes, CopyHooks: vm.copyHooks()})
		return vm
	}
	// Detach Functions so per-VM metadata mutations don't race concurrent VMs sharing the chunk.
	chunk.Functions = append([]FunctionInfo(nil), chunk.Functions...)
	vm := &VM{chunk: chunk, stdout: stdout, globals: make([]runtime.VMValue, globalSize), dirtyGlobals: make([]bool, globalSize), localsStack: make([]runtime.VMValue, 0, localsCap), stack: initialStack, frames: make([]callFrame, 0, caps.frames), defers: initialDefers, classIndex: classIndex, natives: native.NewBuiltinRegistry(), nativeCache: make([]native.Function, len(chunk.Constants)), decoratedFuncs: map[int64]runtime.Value{}, decoratedClasses: map[int64]runtime.Value{}, rawFunctionCalls: map[int64]bool{}, methodReceiverFuncs: map[int64]bool{}, interfaceFallbacks: map[int64]map[string]crossModuleDefault{}, interfaceExtraFields: map[int64][]extraField{}, typeSpecCache: map[string]vmTypeSpec{}, runInlineExitDepth: -1}
	vm.maxCallDepth.Store(DefaultMaxCallDepth)
	vm.curMod = &ModuleContext{Chunk: chunk, classIndex: classIndex, overloads: buildOverloadTable(chunk.Classes, chunk.Functions)}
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
		return vm.moduleLoader.DeserializeModuleClass(class, value, typeArgs, budget)
	}
	return vm.DeserializeIntoChunkClass(class, value, typeArgs, budget)
}

// deserializeViaInheritedFactory runs a static __deserialize factory inherited from a cross-module ancestor (same-chunk ancestors handled by lookupStaticDunder); found is false when none declares it.
func (vm *VM) deserializeViaInheritedFactory(class runtime.BytecodeClass, value runtime.Value) (runtime.Value, bool, error) {
	if vm.moduleLoader == nil {
		return nil, false, nil
	}
	for _, dunder := range [2]string{"__deserialize", "__deserialize__"} {
		result, found, err := vm.moduleLoader.CallModuleStaticMethodByName(class.Module, class.Name, dunder, []runtime.Value{value})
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
	return newLoaderVM(newVMWithCapacities(chunk, stdout, mainVMCapacities), loader)
}

func NewWorkerVMWithModuleLoader(chunk Chunk, stdout io.Writer, loader ModuleLoader) *VM {
	return newLoaderVM(newVMWithCapacities(chunk, stdout, workerVMCapacities), loader)
}

func newLoaderVM(vm *VM, loader ModuleLoader) *VM {
	vm.moduleLoader = loader
	// Conversion context set on this VM's own registry after moduleLoader is assigned; serialize/deserialize routes through the loader (a fresh exclusive worker per call) with no process-global, so no partially built VM is ever published.
	vm.instanceInvokerFn = loaderInstanceInvoker(loader)
	vm.classDeserializerFn = loaderClassDeserializer(loader)
	vm.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: vm.instanceInvokerFn, ClassDeserializer: vm.classDeserializerFn, ClassFields: vm.classFieldsForConversion, ResolveType: vm.resolveConversionType, StreamWriter: vm.writeJSONBytes, CopyHooks: vm.copyHooks()})
	return vm
}

// loaderInstanceInvoker dispatches an instance method (e.g. __serialize) through the loader; the existence check reads only immutable class and chunk metadata so a value without the method never acquires a worker.
func loaderInstanceInvoker(loader ModuleLoader) native.InstanceInvokerFunc {
	return func(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error) {
		if instance == nil || instance.Class == nil {
			return nil, false, nil
		}
		if !classOrDefaultHasMethod(loader, nil, "", instance.Class, method) {
			return nil, false, nil
		}
		result, err := loader.CallModuleMethod(instance.Class.Module, instance.Class.Name, method, instance, args, nil)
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
func loaderClassDeserializer(loader ModuleLoader) native.ClassDeserializerFunc {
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
		result, err := loader.DeserializeModuleClass(class, value, typeArgs, budget)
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
	vm.sweepDestructors(false)
	return nil
}

// sweepDestructors runs the destructor sweep; with captureExit a destructor's sys.exit is returned (the last one wins) instead of reported.
func (vm *VM) sweepDestructors(captureExit bool) (exit ExitError, exited bool) {
	report := func(inst *runtime.Instance, err error) {
		if code, ok := runtime.SysExitCode(err); ok && captureExit {
			exit, exited = ExitError{Code: code, Destructor: inst.Class.Name}, true
			return
		}
		fmt.Fprintln(vm.destructorStderr(), runtime.RenderDestructorFailure(inst.Class.Name, destructorFailure(err)))
	}
	const maxDepth = 4
	for depth := 0; depth < maxDepth; depth++ {
		batch := vm.TakeDestructibles()
		if len(batch) == 0 {
			return exit, exited
		}
		for i := len(batch) - 1; i >= 0; i-- {
			inst := batch[i]
			if inst == nil || inst.Destroyed || inst.Class == nil {
				continue
			}
			if inst.Class.Module != vm.moduleName && vm.moduleLoader != nil {
				inst.Destroyed = true
				if err := vm.moduleLoader.CallModuleDestructor(inst.Class.Module, inst.Class.Name, inst, vm); err != nil {
					report(inst, err)
				}
				continue
			}
			classInfo, ok := vm.classInfo(inst.Class.Name)
			if !ok || classInfo.DestructorIndex < 0 {
				continue
			}
			inst.Destroyed = true
			if _, err := vm.CallDestructor(classInfo.DestructorIndex, inst, false); err != nil {
				report(inst, err)
			}
		}
	}
	return exit, exited
}

// CallDestructor runs a class destructor on instance, through its decorators when it has any.
func (vm *VM) CallDestructor(index int64, instance *runtime.Instance, inline bool) (runtime.Value, error) {
	if index >= 0 && int(index) < len(vm.curMod.Chunk.Functions) && len(vm.curMod.Chunk.Functions[index].Decorators) > 0 {
		if err := vm.ensureCallableDecorators(); err != nil {
			return nil, err
		}
		if decorated, ok := vm.decoratedFuncs[index]; ok {
			return vm.callDecoratedMethod(index, decorated, nil, instance)
		}
	}
	if inline {
		return vm.callBytecodeInline(index, []runtime.Value{instance})
	}
	return vm.CallFunctionRaw(index, []runtime.Value{instance})
}

// EnableDestructibleLocking guards this VM's destructible list so a caller==nil cross-module adoption from another goroutine is race-free; used on the entry VM.
func (vm *VM) EnableDestructibleLocking() { vm.destructMu = &sync.Mutex{} }

func (vm *VM) lockDestruct() {
	if vm.destructMu != nil {
		vm.destructMu.Lock()
	}
}

func (vm *VM) unlockDestruct() {
	if vm.destructMu != nil {
		vm.destructMu.Unlock()
	}
}

// TakeDestructibles returns and clears the tracked destructibles so a transient worker hands its destructor lifetimes up to a non-transient owner.
func (vm *VM) TakeDestructibles() []*runtime.Instance {
	vm.lockDestruct()
	defer vm.unlockDestruct()
	list := vm.destructibleInstances
	vm.destructibleInstances = nil
	return list
}

func (vm *VM) hasDestructibles() bool {
	vm.lockDestruct()
	n := len(vm.destructibleInstances)
	vm.unlockDestruct()
	return n > 0
}

// AdoptDestructibles appends destructibles handed up from a transient worker so they fire at this VM's program-exit sweep.
func (vm *VM) AdoptDestructibles(list []*runtime.Instance) {
	if len(list) == 0 {
		return
	}
	vm.lockDestruct()
	defer vm.unlockDestruct()
	vm.destructibleInstances = append(vm.destructibleInstances, list...)
}

// trackDestructible registers a freshly constructed destructor-bearing instance under the destructible-list guard.
func (vm *VM) trackDestructible(inst *runtime.Instance) {
	vm.lockDestruct()
	vm.destructibleInstances = append(vm.destructibleInstances, inst)
	vm.unlockDestruct()
}

// removeDestructible unregisters an instance from the exit sweep so `del` does not double-fire it.
func (vm *VM) removeDestructible(instance *runtime.Instance) {
	vm.lockDestruct()
	defer vm.unlockDestruct()
	for i, tracked := range vm.destructibleInstances {
		if tracked == instance {
			vm.destructibleInstances = append(vm.destructibleInstances[:i], vm.destructibleInstances[i+1:]...)
			return
		}
	}
}

func (vm *VM) destructorStderr() io.Writer {
	if vm.stderr != nil {
		return vm.stderr
	}
	return os.Stderr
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
			dst[i] = detachedGlobal(vm.globals[i])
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
		vm.globals[i] = detachedGlobal(worker.globals[i])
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

type globalsTarget struct {
	vm         *VM
	activation uint64
}

// EndActivation marks this VM's current call as over, so writes still in flight for it go further up the chain.
func (vm *VM) EndActivation() {
	// Targets are captured only after MarkBridgeActive, so without it no write-back can be merging into this activation.
	if !vm.bridgeActive.Load() {
		vm.activation.Add(1)
		return
	}
	vm.globalsMu.Lock()
	vm.activation.Add(1)
	vm.globalsMu.Unlock()
}

type writeBackTargets struct {
	chain    []globalsTarget
	isolated bool
}

// writeBackTargets lists where a task or generator started from vm should merge its global writes; it runs on vm's goroutine while vm's call is live.
func (vm *VM) writeBackTargets() writeBackTargets {
	var out writeBackTargets
	for h, steps := vm, 0; h != nil && steps < 64; h, steps = h.globalsOwner, steps+1 {
		h.MarkBridgeActive()
		h.globalsMu.Lock()
		if h.retired != nil {
			out.chain = append(out.chain, h.retired.chain...)
			h.globalsMu.Unlock()
			break
		}
		out.chain = append(out.chain, globalsTarget{vm: h, activation: h.activation.Load()})
		h.globalsMu.Unlock()
		if h.isolatedGlobals {
			out.isolated = true
			break
		}
		if h.globalsOwner == nil {
			// A task's worker has no owner; its writes go up its own chain.
			out.chain = append(out.chain, h.writeBackChain...)
		}
	}
	return out
}

func (worker *VM) applyWriteBack(targets writeBackTargets) {
	worker.SetPersistGlobals(true)
	worker.writeBackChain = targets.chain
	worker.isolatedGlobals = targets.isolated
}

// refreshGlobalsFromChain reloads globals from the first write-back target still running its call, else the module's live state.
func (worker *VM) refreshGlobalsFromChain() {
	for _, t := range worker.writeBackChain {
		t.vm.globalsMu.Lock()
		if t.vm.activation.Load() == t.activation {
			worker.RefreshGlobalsVM(t.vm.globals, t.vm.stampGlobalsLocked())
			t.vm.globalsMu.Unlock()
			return
		}
		t.vm.globalsMu.Unlock()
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

// loadGeneratorGlobals reloads a generator's module globals as its consumer sees them, else as its creator's chain does.
func (root *VM) loadGeneratorGlobals(fromConsumer bool) {
	root.generatorOwner = nil
	if consumer, ok := root.generatorPipe.Consumer().(*VM); fromConsumer && ok && consumer != root && consumer.isolationScope == root.isolationScope {
		root.generatorOwner = consumer.GlobalsOwnerFor(root.moduleName)
	}
	if owner := root.generatorOwner; owner != nil {
		root.RefreshGlobalsFrom(owner)
		return
	}
	root.refreshGlobalsFromChain()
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

// syncGeneratorGlobalsOut hands vm's global writes to its generator root and on to the consumer before a yield.
func (vm *VM) syncGeneratorGlobalsOut(root *VM) {
	if vm != root && vm.HasDirtyGlobals() {
		root.MergeDirtyGlobalsFrom(vm)
		vm.clearDirtyGlobals()
	}
	root.storeGeneratorGlobals()
}

// syncGeneratorGlobalsIn reloads live module globals when a generator resumes.
func (vm *VM) syncGeneratorGlobalsIn(root *VM, resumed bool) {
	root.loadGeneratorGlobals(resumed)
	if vm != root {
		vm.RefreshGlobalsFrom(root)
	}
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
	for _, t := range worker.writeBackChain {
		t.vm.globalsMu.Lock()
		if t.vm.activation.Load() == t.activation {
			t.vm.mergeDirtyGlobalsLocked(worker)
			t.vm.globalsMu.Unlock()
			return
		}
		t.vm.globalsMu.Unlock()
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
		vm.applyWriteBack(*retired)
		vm.writeBackGlobals()
	}
}

// Retire marks a finishing worker whose callbacks may still run, so they use live module state instead of the worker's.
func (vm *VM) Retire() {
	if vm.escapedRefs.Load() == 0 || vm.isolatedGlobals {
		return
	}
	targets := writeBackTargets{chain: append([]globalsTarget{}, vm.writeBackChain...)}
	if vm.globalsOwner != nil && vm.globalsOwner != vm {
		targets = vm.globalsOwner.writeBackTargets()
		if targets.chain == nil {
			targets.chain = []globalsTarget{}
		}
	} else if vm.isolationScope != nil {
		return
	}
	if targets.isolated {
		return
	}
	vm.globalsMu.Lock()
	vm.retired = &targets
	vm.globalsMu.Unlock()
}

// GlobalsOwnerFor returns the nearest VM on vm's call chain running module, or nil.
func (vm *VM) GlobalsOwnerFor(module string) *VM {
	steps := 0
	for h := vm; h != nil && steps < 4096; h = h.reentryHost {
		if h.moduleName == module {
			return h
		}
		steps++
	}
	return nil
}

// HasGlobalsOwner reports whether this worker merges its globals into another VM rather than a module record.
func (vm *VM) HasGlobalsOwner() bool { return vm.globalsOwner != nil }

// MarkBridgeActive makes this VM's global writes take the locked path, since a worker may merge into its globals.
func (vm *VM) MarkBridgeActive() { vm.bridgeActive.Store(true) }

// GlobalsSnapshotVM returns a copy of the raw VM globals, avoiding the VMValue<->Value round-trip a loader pays restoring an immutable module snapshot every cross-module call.
func (vm *VM) GlobalsSnapshotVM() []runtime.VMValue {
	out := make([]runtime.VMValue, len(vm.globals))
	copy(out, vm.globals)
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
	vm.destructibleInstances = nil
	vm.typeArgHandoff = nil
	vm.pendingTypeBindings = nil
	vm.pendingCallTypeArgs = nil
	vm.forwardThis = nil
	vm.forwardOwner = receiverOwner{}
	vm.generatorExecution = false
	vm.generatorPipe = nil
	vm.generatorRoot = false
	vm.generatorOwner = nil
	vm.depthBase.Store(0)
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
	vm.reentryHost = nil
	vm.profileParent = nil
	vm.reentryActive = false
	vm.reentryDepth = 0
	vm.reentrySaved = vm.reentrySaved[:0]
	vm.curMod.Chunk = vm.chunk
}

func (vm *VM) prepareFunctionTypeMetadata() {
	hasCallSitePolymorphism := false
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
	vm.moduleName = name
	vm.guardSites = nil
}

func (vm *VM) ModuleName() string {
	return vm.moduleName
}

func (vm *VM) ReentryHost() *VM        { return vm.reentryHost }
func (vm *VM) SetReentryHost(h *VM)    { vm.reentryHost = h }
func (vm *VM) ReentryActive() bool     { return vm.reentryActive }
func (vm *VM) SetReentryActive(b bool) { vm.reentryActive = b }

// IncReentryDepth re-enters a borrowed worker for caller, which carries the innermost decorated-call receiver.
func (vm *VM) IncReentryDepth(caller *VM) {
	vm.reentryDepth++
	vm.reentrySaved = append(vm.reentrySaved, forwardState{this: vm.forwardThis, owner: vm.forwardOwner, depthBase: int(vm.depthBase.Load())})
	if caller != nil && caller != vm && caller.forwardThis != nil {
		vm.forwardThis, vm.forwardOwner = caller.forwardThis, caller.forwardOwner
	}
	if caller != nil && caller != vm {
		vm.depthBase.Store(int64(caller.callDepth() - len(vm.frames)))
		vm.maxCallDepth.Store(caller.maxCallDepth.Load())
	}
}

func (vm *VM) DecReentryDepth() int {
	vm.reentryDepth--
	if n := len(vm.reentrySaved); n > 0 {
		saved := vm.reentrySaved[n-1]
		vm.reentrySaved = vm.reentrySaved[:n-1]
		vm.forwardThis, vm.forwardOwner = saved.this, saved.owner
		vm.depthBase.Store(int64(saved.depthBase))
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
