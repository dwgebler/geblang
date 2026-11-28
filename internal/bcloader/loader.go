// Package bcloader is the production bytecode module loader, importing neither evaluator nor check (those two couplings are injected via Options).
package bcloader

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/embedfold"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

// Options injects the two dependencies bcloader must not import directly.
type Options struct {
	// Compile turns module source into a chunk (production owns .gbc cache + cross-module analysis; harness is no-cache); modulePaths is the loader's live path list at the call point.
	Compile func(canonical, sourcePath string, source []byte, program *ast.Program, modulePaths []string) (bytecode.Chunk, error)

	// LookupBuiltin resolves a native Go-side module by canonical/alias, or nil.
	LookupBuiltin func(canonical, alias string) *runtime.Module

	// Cached returns a still-valid cached chunk for module source before it is parsed; nil disables the shortcut.
	Cached func(canonical, sourcePath string, source []byte, modulePaths []string) (bytecode.Chunk, bool)
}

// moduleRecord is a loaded module's published state, stored once and read lock-free. globalsVM is mutated in place under globalsMu (cross-module global write-back); the record pointer is stable.
type moduleRecord struct {
	module *runtime.Module
	chunk  bytecode.Chunk
	// globalsMu guards globalsVM: restores share the read lock, so concurrent calls into one module never wait on each other; a write-back takes the write lock. Module-global writes persist with lost-update semantics under concurrency (use a thread-safe handle for shared state).
	globalsMu sync.RWMutex
	globalsVM []runtime.VMValue
	// globalsStamp names globalsVM's current contents; changed under globalsMu on every write-back.
	globalsStamp   uint64
	decorators     bytecode.FunctionDecoratorState
	ifaceFallbacks bytecode.InterfaceFallbackState
}

// reentrantMutex serializes module loads across goroutines but lets a load's own goroutine re-enter for nested imports; load-time only, so the goid lookup cost is irrelevant.
type reentrantMutex struct {
	sem   chan struct{}
	owner atomic.Int64
	count int
}

func newReentrantMutex() *reentrantMutex { return &reentrantMutex{sem: make(chan struct{}, 1)} }

func (m *reentrantMutex) Lock() {
	gid := native.GoroutineID()
	if m.owner.Load() == gid {
		m.count++
		return
	}
	m.sem <- struct{}{}
	m.owner.Store(gid)
	m.count = 1
}

func (m *reentrantMutex) Unlock() {
	m.count--
	if m.count == 0 {
		m.owner.Store(0)
		<-m.sem
	}
}

// Loader implements bytecode.ModuleLoader for a host VM.
type Loader struct {
	stdout io.Writer
	// modulePaths is augmented under loadLock during a load for nested resolution; basePaths is the stable list dispatch workers read without locking.
	modulePaths []string
	basePaths   []string
	stateful    bytecode.StatefulNativeCaller
	opts        Options

	// records holds one *moduleRecord per canonical module; reads are lock-free, loads serialize on loadLock.
	records sync.Map
	// sortedModules caches the record keys in order for bare-name class lookup; modulesGen invalidates it.
	sortedModules atomic.Pointer[sortedModuleNames]
	modulesGen    atomic.Uint64
	// runtimeClasses caches the built *runtime.Class per "module.Class" so a cross-module parent chain is materialised once (immutable).
	runtimeClasses sync.Map
	mainVM         *bytecode.VM
	// loadLock serializes cross-goroutine loads (so the shared modulePaths mutation and cycle set stay safe) while allowing nested same-goroutine loads.
	loadLock *reentrantMutex
	loading  map[string]bool
	vmPools  sync.Map
	// mainChunk is the entry chunk so cross-module reflect lookups resolve user-script classes.
	mainChunk    bytecode.Chunk
	hasMainChunk bool
}

// New builds a loader; stateful may be nil and supplied later via SetStateful.
func New(stdout io.Writer, modulePaths []string, stateful bytecode.StatefulNativeCaller, opts Options) *Loader {
	return &Loader{
		stdout:      stdout,
		modulePaths: append([]string(nil), modulePaths...),
		basePaths:   append([]string(nil), modulePaths...),
		stateful:    stateful,
		opts:        opts,
		loadLock:    newReentrantMutex(),
		loading:     map[string]bool{},
	}
}

func (l *Loader) recordFor(module string) (*moduleRecord, bool) {
	if v, ok := l.records.Load(module); ok {
		return v.(*moduleRecord), true
	}
	return nil, false
}

func (l *Loader) chunkValue(module string) (bytecode.Chunk, bool) {
	if rec, ok := l.recordFor(module); ok {
		return rec.chunk, true
	}
	return bytecode.Chunk{}, false
}

func (l *Loader) ModuleChunk(module string) (bytecode.Chunk, bool) {
	return l.chunkValue(module)
}

var _ bytecode.ModuleLoader = (*Loader)(nil)

// SetMainChunk registers the entry-point chunk for cross-module reflect lookups.
// SourceTypeAliasLookup resolves alias references written in program by reading the imported modules' sources.
func SourceTypeAliasLookup(program *ast.Program, canonical string, paths []string) typealias.Lookup {
	return SourceTypeAliasLookupRecording(program, canonical, paths, nil)
}

// SourceTypeAliasLookupRecording is SourceTypeAliasLookup that reports each module it consults to record.
func SourceTypeAliasLookupRecording(program *ast.Program, canonical string, paths []string, record typealias.SourceRecorder) typealias.Lookup {
	resolver := modules.NewResolver(paths)
	source := typealias.NewFileLookup(func(module string) (string, bool) {
		path, err := resolver.Resolve(module)
		return path, err == nil
	}, true, record)
	return typealias.ScopedLookup(program, canonical, source.Target)
}

// AliasSourcesFresh reports whether every module a cached chunk consulted for aliases still resolves to the same unchanged file.
func AliasSourcesFresh(chunk bytecode.Chunk, paths []string) bool {
	resolver := modules.NewResolver(paths)
	for _, src := range chunk.AliasSources {
		path, err := resolver.Resolve(src.Module)
		if src.Path == "" {
			if err == nil {
				return false
			}
			continue
		}
		if err != nil || path != src.Path {
			return false
		}
		data, err := os.ReadFile(path)
		if err != nil || sha256.Sum256(data) != src.Hash {
			return false
		}
	}
	return true
}

// moduleChunk returns a module's chunk and exported aliases, from the cache when it is still valid and otherwise by parsing and compiling the source.
func (l *Loader) moduleChunk(canonical, path string, source []byte) (bytecode.Chunk, map[string]string, error) {
	if l.opts.Cached != nil {
		if chunk, ok := l.opts.Cached(canonical, path, source, l.modulePaths); ok {
			return chunk, chunk.ExportedTypeAliases, nil
		}
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return bytecode.Chunk{}, nil, fmt.Errorf("parse module %s: %s", canonical, strings.Join(p.Errors(), "\n"))
	}
	if _, diags := embedfold.Fold(program, path, embedfold.Inline); len(diags) > 0 {
		d := diags[0]
		return bytecode.Chunk{}, nil, fmt.Errorf("module %s: %s:%d:%d: %s", canonical, path, d.Line, d.Column, d.Message)
	}
	if l.opts.Compile == nil {
		return bytecode.Chunk{}, nil, fmt.Errorf("module %s: loader has no Compile callback", canonical)
	}
	chunk, err := l.opts.Compile(canonical, path, source, program, l.modulePaths)
	if err != nil {
		return bytecode.Chunk{}, nil, fmt.Errorf("module %s: %w", canonical, err)
	}
	if chunk.ClassAliasesResolved {
		return chunk, chunk.ExportedTypeAliases, nil
	}
	bytecode.ResolveClassTypeAliases(&chunk, SourceTypeAliasLookup(program, canonical, append([]string{filepath.Dir(path)}, l.modulePaths...)))
	return chunk, typealias.ExportedFromProgram(program, canonical), nil
}

// ModuleTypeAlias returns an already-loaded module's exported type alias target.
func (l *Loader) ModuleTypeAlias(module, name string) (string, bool) {
	rec, ok := l.recordFor(module)
	if !ok || rec.module == nil {
		return "", false
	}
	target, ok := rec.module.TypeAliases[name]
	return target, ok
}

func (l *Loader) SetMainChunk(chunk bytecode.Chunk) { l.mainChunk = chunk; l.hasMainChunk = true }

// SetMainVM connects the running entry VM so its globals/interface-defaults read live.
func (l *Loader) SetMainVM(vm *bytecode.VM) {
	l.mainVM = vm
	// The entry VM owns program-lifetime destructibles a caller==nil path may adopt from another goroutine; guard its list.
	vm.EnableDestructibleLocking()
}

// SetStateful injects the stateful native caller after construction.
func (l *Loader) SetStateful(s bytecode.StatefulNativeCaller) { l.stateful = s }

// SetModulePaths replaces the module search paths used to resolve imports.
func (l *Loader) SetModulePaths(paths []string) {
	l.modulePaths = append([]string(nil), paths...)
	l.basePaths = append([]string(nil), paths...)
}

func (l *Loader) lookupBuiltin(canonical, alias string) *runtime.Module {
	if l.opts.LookupBuiltin == nil {
		return nil
	}
	return l.opts.LookupBuiltin(canonical, alias)
}

func (l *Loader) LoadModule(canonical string, alias string) (*runtime.Module, error) {
	if rec, ok := l.recordFor(canonical); ok {
		return rec.module, nil
	}
	// Serialize cross-goroutine loads (keeps the shared modulePaths mutation + cycle set safe); nested same-goroutine loads re-enter.
	l.loadLock.Lock()
	defer l.loadLock.Unlock()
	if rec, ok := l.recordFor(canonical); ok {
		return rec.module, nil
	}
	path, err := modules.NewResolver(l.modulePaths).Resolve(canonical)
	if err != nil {
		if native := l.lookupBuiltin(canonical, alias); native != nil {
			l.records.Store(canonical, &moduleRecord{module: native})
			l.modulesGen.Add(1)
			return native, nil
		}
		return nil, err
	}
	if l.loading[path] {
		if native := l.lookupBuiltin(canonical, alias); native != nil {
			l.records.Store(canonical, &moduleRecord{module: native})
			l.modulesGen.Add(1)
			return native, nil
		}
		return nil, fmt.Errorf("circular import detected for %s", canonical)
	}
	l.loading[path] = true
	defer delete(l.loading, path)

	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read module %s: %w", canonical, err)
	}
	chunk, exportedAliases, err := l.moduleChunk(canonical, path, source)
	if err != nil {
		return nil, err
	}
	previousPaths := l.modulePaths
	l.modulePaths = append([]string{filepath.Dir(path)}, l.modulePaths...)
	vm := bytecode.NewVMWithModuleLoader(chunk, l.stdout, l)
	vm.SetModuleName(canonical)
	vm.SetModulePaths(l.modulePaths)
	vm.SetStatefulNativeCaller(l.stateful)
	err = vm.Run()
	l.modulePaths = previousPaths
	if err != nil {
		if thrown := bytecode.ModuleImportError(canonical, err); thrown != nil {
			return nil, thrown
		}
		return nil, fmt.Errorf("evaluate module %s: %w", canonical, err)
	}
	exports, err := vm.Exports()
	if err != nil {
		return nil, fmt.Errorf("export module %s: %w", canonical, err)
	}
	module := &runtime.Module{Name: alias, Canonical: canonical, Exports: exports, TypeAliases: exportedAliases}
	for name, value := range module.Exports {
		if function, ok := value.(runtime.BytecodeFunction); ok {
			if function.Module == "" {
				function.Module = canonical
			}
			module.Exports[name] = function
		}
		if class, ok := value.(runtime.BytecodeClass); ok {
			if class.Module == "" {
				class.Module = canonical
			}
			module.Exports[name] = class
		}
		if overloaded, ok := value.(runtime.OverloadedFunction); ok {
			if overloaded.Module == "" {
				overloaded.Module = canonical
			}
			module.Exports[name] = overloaded
		}
	}
	l.exportAliasedTypes(canonical, module)
	l.records.Store(canonical, &moduleRecord{
		module:         module,
		chunk:          chunk,
		globalsVM:      vm.GlobalsSnapshotVM(),
		globalsStamp:   bytecode.NewGlobalsStamp(),
		decorators:     vm.FunctionDecoratorState(),
		ifaceFallbacks: vm.InterfaceFallbackState(),
	})
	l.modulesGen.Add(1)

	return module, nil
}

// An alias naming a class, interface or enum is exported as that type so it can be constructed and imported.
func (l *Loader) exportAliasedTypes(canonical string, module *runtime.Module) {
	for name, target := range module.TypeAliases {
		if _, taken := module.Exports[name]; taken || strings.ContainsAny(target, "<>|&?") {
			continue
		}
		dot := strings.LastIndexByte(target, '.')
		if dot <= 0 {
			continue
		}
		prefix, member := target[:dot], target[dot+1:]
		var value runtime.Value
		var found bool
		if prefix == canonical {
			value, found = module.Exports[member]
		} else if other, err := l.LoadModule(prefix, prefix); err == nil && other != nil {
			value, found = other.Exports[member]
		}
		if !found {
			continue
		}
		switch value.(type) {
		case runtime.BytecodeClass, *runtime.Class, *runtime.Interface, *runtime.EnumDef:
			module.Exports[name] = value
		}
	}
}

// moved verbatim from cmd/geblang/main.go (receiver renamed)
func (l *Loader) ifaceFallbackStateFor(module string) bytecode.InterfaceFallbackState {
	if module == "" && l.mainVM != nil {
		return l.mainVM.InterfaceFallbackState()
	}
	if rec, ok := l.recordFor(module); ok {
		return rec.ifaceFallbacks
	}
	return bytecode.InterfaceFallbackState{}
}

// restoreModuleGlobals loads a worker's globals: the entry chunk reads live from the main VM; a sub-module restores its live module globals (mutations persist via releaseModuleVM's write-back).
// globalsOwner picks the live VM whose globals a worker for module must share: the nearest same-module VM on the call chain, else the entry VM for its own module.
func (l *Loader) globalsOwner(module string, caller *bytecode.VM) *bytecode.VM {
	if caller != nil {
		if owner := caller.GlobalsOwnerFor(module); owner != nil {
			return owner
		}
	}
	if l.mainVM != nil && (module == "" || l.mainVM.ModuleName() == module) {
		return l.mainVM
	}
	return nil
}

func (l *Loader) restoreModuleGlobals(vm *bytecode.VM, module string, rec *moduleRecord) {
	if module == "" && l.mainVM != nil {
		l.mainVM.CopyGlobalsTo(vm)
		return
	}
	if rec == nil {
		vm.ClearGlobals()
		return
	}
	vm.SetPersistGlobals(true)
	rec.globalsMu.RLock()
	vm.AdoptGlobalsVM(rec.globalsVM, rec.globalsStamp)
	rec.globalsMu.RUnlock()
}

// persistModuleGlobals writes a worker's reassigned module globals back to the module's record; a run that reassigned none takes no lock.
func persistModuleGlobals(vm *bytecode.VM, rec *moduleRecord) {
	if !vm.HasDirtyGlobals() {
		return
	}
	rec.globalsMu.Lock()
	vm.PersistDirtyGlobals(rec.globalsVM)
	rec.globalsStamp = bytecode.NewGlobalsStamp()
	rec.globalsMu.Unlock()
}

// maxPooledVMs bounds the idle workers kept for one module.
const maxPooledVMs = 256

// vmPool keeps a module's idle worker VMs for reuse. Unlike sync.Pool it is
// not emptied at every garbage collection: that made a busy program rebuild
// a worker for most cross-module calls, and the discarded workers made it
// collect more often still.
type vmPool struct {
	mu   sync.Mutex
	free []*bytecode.VM
}

func (p *vmPool) Get() *bytecode.VM {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := len(p.free)
	if n == 0 {
		return nil
	}
	vm := p.free[n-1]
	p.free[n-1] = nil
	p.free = p.free[:n-1]
	return vm
}

func (p *vmPool) Put(vm *bytecode.VM) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.free) < maxPooledVMs {
		p.free = append(p.free, vm)
	}
}

// moduleVM returns a pooled (or fresh) host VM bound to the module's
// chunk and configured with the module's canonical state. Hosts carry
// per-call configuration only; pooling them avoids a full VM
// construction per cross-module call.
func (l *Loader) moduleVM(module string, chunk bytecode.Chunk, caller *bytecode.VM) (*bytecode.VM, *vmPool) {
	// Re-entry: a still-active ancestor worker for this module on the same call chain (hence same goroutine) is reused so the nested call shares its live globals (nil pool marks the borrowed reuse).
	steps := 0
	for h := caller; h != nil; h = h.ReentryHost() {
		if h.ReentryActive() && h.ModuleName() == module {
			h.IncReentryDepth()
			return h, nil
		}
		if steps++; steps > 4096 { // defensive: never loop on a malformed/cyclic host chain
			break
		}
	}
	var pool *vmPool
	if p, ok := l.vmPools.Load(module); ok {
		pool = p.(*vmPool)
	} else {
		p, _ := l.vmPools.LoadOrStore(module, &vmPool{})
		pool = p.(*vmPool)
	}
	vm := pool.Get()
	if vm == nil {
		vm = bytecode.NewWorkerVMWithModuleLoader(chunk, l.stdout, l)
	}
	vm.SetModuleName(module)
	vm.SetModulePaths(l.basePaths)
	vm.SetStatefulNativeCaller(l.stateful)
	if caller != nil {
		if native := caller.StatefulNative(); native != nil {
			vm.SetStatefulNativeCaller(native)
		}
	}
	rec, _ := l.recordFor(module)
	if owner := l.globalsOwner(module, caller); owner != nil && owner != vm {
		vm.AdoptGlobalsFrom(owner)
	} else {
		l.restoreModuleGlobals(vm, module, rec)
	}
	var decorators bytecode.FunctionDecoratorState
	if rec != nil {
		decorators = rec.decorators
	}
	vm.RestoreFunctionDecoratorState(decorators)
	vm.RestoreInterfaceFallbackState(l.ifaceFallbackStateFor(module))
	// A worker must never be its own re-entry host (a reacquired-from-pool worker passed as its own caller would otherwise form a self-loop).
	if caller == vm {
		caller = nil
	}
	vm.SetReentryHost(caller)
	vm.SetProfileParent(caller)
	vm.InheritForwardThis(caller)
	vm.SetReentryActive(true)
	return vm, pool
}

func (l *Loader) releaseModuleVM(pool *vmPool, vm *bytecode.VM, err error) {
	if pool == nil { // borrowed reuse; the owner release persists + recycles.
		vm.DecReentryDepth()
		return
	}
	// Persist module-global writes even when the call threw: the evaluator mutates its live environment immediately, so a write before a throw must survive (the dirty slots already hold only the pre-throw writes).
	if vm.HasGlobalsOwner() {
		vm.MergeGlobalsToOwner()
	} else if module := vm.ModuleName(); module != "" {
		if rec, ok := l.recordFor(module); ok {
			persistModuleGlobals(vm, rec)
		}
	}
	vm.EndActivation()
	vm.SetReentryActive(false)
	vm.SetReentryHost(nil)
	vm.SetProfileParent(nil)
	if err == nil && vm.Recyclable() {
		vm.ResetForReuse()
		pool.Put(vm)
	}
}

// adoptDestructibles hands a transient worker's destructor lifetimes up to the caller (or the entry VM when caller==nil), so they fire at that owner's exit sweep, not on worker recycle. A borrowed reuse (pool==nil) keeps them with the in-flight owner.
func (l *Loader) adoptDestructibles(pool *vmPool, worker, caller *bytecode.VM) {
	if pool == nil {
		return
	}
	target := caller
	if target == nil {
		target = l.mainVM
	}
	if target == nil || target == worker {
		return
	}
	target.AdoptDestructibles(worker.TakeDestructibles())
}

func (l *Loader) CallModuleFunction(function runtime.BytecodeFunction, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if function.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script function invoked without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(function.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", function.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(function.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if function.ParameterOnly {
		result, err = vm.PrepareCollectionParameters(function, args)
	} else if function.Raw {
		result, err = vm.CallRawFunctionValue(function, args)
	} else {
		result, err = vm.CallFunctionBound(function.Index, args, function.TypeBindings, false)
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallModuleMethodValue dispatches a bound method/static value pinned to funcIndex on its home module worker; instance is the receiver (nil for a static). Applies the method's decorator wrapper with the receiver bound, matching a bound-method value's semantics.
func (l *Loader) CallModuleMethodValue(module string, funcIndex int64, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script method value invoked without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallBoundMethodValue(instance, funcIndex, args, names, caller.CallTypeArguments())
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallModuleHandlerIsolated runs a cross-module server handler on its home module's VM. There the handler is same-module, so the VM's per-request isolation applies (a fresh callVM with cloned globals and, for a closure, cloned upvalues); the home VM's own globals are read but never mutated, so nothing persists back and handler state stays per-request.
func (l *Loader) CallModuleHandlerIsolated(fn runtime.Value, module string, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script handler invoked without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	result, err := vm.CallIsolatedHandler(fn, args)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallModuleHandlerIsolatedScoped is CallModuleHandlerIsolated with the request scope's native caller on the home module's worker.
func (l *Loader) CallModuleHandlerIsolatedScoped(fn runtime.Value, module string, args []runtime.Value, caller *bytecode.VM, native bytecode.StatefulNativeCaller) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script handler invoked without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.SetStatefulNativeCaller(native)
	result, err := vm.CallIsolatedHandler(fn, args)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleClosure(closure runtime.BytecodeClosure, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if closure.Module == "" {
		// Closures created in the entry script carry Module="".
		// Dispatch against the main chunk so the FunctionIndex
		// resolves to the closure's body rather than whatever
		// happens to live at that index in some sub-VM's chunk.
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script closure invoked without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(closure.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", closure.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(closure.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallClosureFast(closure, args)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) ConstructModuleClass(class runtime.BytecodeClass, args []runtime.Value, typeArgs []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("construct %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.ConstructClassFast(class.Index, args, typeArgs)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) RunModuleTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("test.run %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, caller)
	result, err := vm.RunTestClassAt(class.Index, tagFilter, methodFilter)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) ConstructModuleClassNamed(class runtime.BytecodeClass, args []runtime.Value, names []string, typeArgs []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("construct %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, caller)
	result, err := vm.ConstructClassFastNamed(class.Index, args, names, typeArgs)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleOverloaded(module string, indices []int64, displayName string, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.overloadChunk(module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallOverloadedFast(indices, displayName, args, caller, caller.CallTypeArguments())
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleOverloadedNamed(module string, indices []int64, displayName string, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.overloadChunk(module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	result, err := vm.CallOverloadedFastNamed(indices, displayName, args, names, caller, caller.CallTypeArguments())
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) overloadChunk(module string) (bytecode.Chunk, bool) {
	if module == "" {
		if !l.hasMainChunk {
			return bytecode.Chunk{}, false
		}
		return l.mainChunk, true
	}
	return l.chunkValue(module)
}

// ConstructorsForModuleClass evaluates `reflect.constructors(class)`
// against the chunk that declared the class.
func (l *Loader) ConstructorsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("reflect.constructors %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, nil)
	result, err := vm.ReflectConstructorsForChunkClass(class)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) FieldsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("reflect.fields %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, nil)
	result, err := vm.ReflectFieldsForChunkClass(class)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// DeserializeModuleClass picks the right chunk for a class returned
// from another module (or the main program) and runs the local
// deserialize path on a sub-VM bound to that chunk.
func (l *Loader) DeserializeModuleClass(class runtime.BytecodeClass, value runtime.Value, typeArgs []string) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if class.Module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("deserialize %s: main chunk is not registered", class.Name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(class.Module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", class.Module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(class.Module, chunk, nil)
	result, err := vm.DeserializeIntoChunkClass(class, value, typeArgs)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleStaticMethod(class runtime.BytecodeClass, methodName string, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.chunkFor(class.Module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.moduleVM(class.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 {
		result, err = vm.CallStaticMethodTyped(class.Index, methodName, args, nil, types)
	} else {
		result, err = vm.CallStaticMethodFast(class.Index, methodName, args)
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleStaticMethodNamed(class runtime.BytecodeClass, methodName string, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.chunkFor(class.Module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.moduleVM(class.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 {
		result, err = vm.CallStaticMethodTyped(class.Index, methodName, args, names, types)
	} else {
		result, err = vm.CallStaticMethodNamed(class.Index, methodName, args, names)
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) nativeClassFor(module, name string) (*runtime.Class, bool) {
	if !native.IsNativeModule(module) {
		return nil, false
	}
	var value *runtime.Module
	if record, ok := l.recordFor(module); ok {
		value = record.module
	} else {
		value = l.lookupBuiltin(module, module)
	}
	if value == nil {
		return nil, false
	}
	class, ok := value.Exports[name].(*runtime.Class)
	return class, ok
}

func (l *Loader) CallParentInModule(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	if class, ok := l.nativeClassFor(module, className); ok {
		methods := class.Methods[strings.ToLower(methodName)]
		if methodName == className {
			methods = class.Constructors
		}
		if len(methods) == 1 && methods[0].Native != nil {
			return methods[0].Native(instance, args)
		}
	}
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script parent dispatch called without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallMethodAs(className, instance, methodName, args)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallModuleOverloadedSpread(module string, indices []int64, name string, args []runtime.Value, names []string, fromSpread []bool, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script overload %s called without a main chunk", name)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	result, err := vm.CallOverloadedSpread(indices, name, args, names, fromSpread)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) CallParentInModuleNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	if _, ok := l.nativeClassFor(module, className); ok {
		return nil, errors.New(runtime.NamedArgsUnsupported)
	}
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script parent dispatch called without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallMethodAsNamed(className, instance, methodName, args, names)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallInheritedConstructorInModule runs the zero-argument constructor a class inherits, on its home module's worker.
func (l *Loader) CallInheritedConstructorInModule(module string, className string, instance *runtime.Instance, caller *bytecode.VM) error {
	if class, ok := l.nativeClassFor(module, className); ok && len(class.Constructors) == 1 && class.Constructors[0].Native != nil {
		_, err := class.Constructors[0].Native(instance, nil)
		return err
	}
	chunk, ok := l.chunkValue(module)
	if !ok {
		return fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	err := vm.ConstructInheritedFrom(className, instance)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return err
}

func (l *Loader) ImmutableFieldsForModuleClass(module string, className string) []string {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil
		}
		chunk = c
	}
	for i := range chunk.Classes {
		if chunk.Classes[i].Name == className {
			return chunk.Classes[i].ImmutableFields
		}
	}
	return nil
}

func (l *Loader) chunkFor(module string) (bytecode.Chunk, bool) {
	if module == "" {
		if !l.hasMainChunk {
			return bytecode.Chunk{}, false
		}
		return l.mainChunk, true
	}
	c, ok := l.chunkValue(module)
	return c, ok
}

func (l *Loader) ModuleClassDescendsFrom(module, className, targetSimpleName string) bool {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return false
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		for ci := chunk.Classes[i]; ; {
			if strings.EqualFold(ci.Name, targetSimpleName) {
				return true
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.ModuleClassDescendsFrom(ci.ParentName[:dot], ci.ParentName[dot+1:], targetSimpleName)
			}
			return false
		}
	}
	return false
}

func (l *Loader) StaticValueForModuleClass(module, className, name string) (runtime.Value, bool) {
	chunk, idx, _, _, ok := l.staticSlot(module, className, name)
	if !ok {
		return nil, false
	}
	return chunk.StaticValueAt(idx), true
}

// StaticSlotForModuleClass reports a module class static's declared type and owning class, for checked writes.
func (l *Loader) StaticSlotForModuleClass(module, className, name string) (string, string, bool) {
	_, _, declared, owner, ok := l.staticSlot(module, className, name)
	return declared, owner, ok
}

// SetStaticValueForModuleClass writes a module class static where the module's own code reads it.
func (l *Loader) SetStaticValueForModuleClass(module, className, name string, value runtime.Value) bool {
	chunk, idx, _, _, ok := l.staticSlot(module, className, name)
	if ok {
		chunk.WriteStaticValue(idx, value)
	}
	return ok
}

func (l *Loader) staticSlot(module, className, name string) (bytecode.Chunk, int64, string, string, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return bytecode.Chunk{}, 0, "", "", false
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		for ci := chunk.Classes[i]; ; {
			if idx, present := ci.StaticValues[name]; present && idx >= 0 && int(idx) < len(chunk.Constants) {
				return chunk, idx, ci.StaticTypes[name], ci.Name, true
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.staticSlot(ci.ParentName[:dot], ci.ParentName[dot+1:], name)
			}
			return bytecode.Chunk{}, 0, "", "", false
		}
	}
	return bytecode.Chunk{}, 0, "", "", false
}

func (l *Loader) CallModuleStaticMethodByName(module, className, methodName string, args []runtime.Value) (runtime.Value, bool, error) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil, false, nil
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		for ci := chunk.Classes[i]; ; {
			if _, present := ci.StaticMethods[strings.ToLower(methodName)]; present {
				vm, pool := l.moduleVM(module, chunk, nil)
				result, err := vm.CallStaticMethodFast(int64(i), methodName, args)
				l.releaseModuleVM(pool, vm, err)
				return result, true, err
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.CallModuleStaticMethodByName(ci.ParentName[:dot], ci.ParentName[dot+1:], methodName, args)
			}
			return nil, false, nil
		}
	}
	return nil, false, nil
}

func (l *Loader) StaticMethodValueForModuleClass(module, className, name string) (runtime.Value, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil, false
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		for ci := chunk.Classes[i]; ; {
			if _, present := ci.StaticMethods[strings.ToLower(name)]; present {
				vm, pool := l.moduleVM(module, chunk, nil)
				value, found := vm.StaticMethodValueFast(int64(i), name)
				l.releaseModuleVM(pool, vm, nil)
				return value, found
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.StaticMethodValueForModuleClass(ci.ParentName[:dot], ci.ParentName[dot+1:], name)
			}
			return nil, false
		}
	}
	return nil, false
}

func (l *Loader) MethodFirstOverload(module, className, name string) (string, int64, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return "", 0, false
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		for ci := chunk.Classes[i]; ; {
			if indices, present := ci.Methods[strings.ToLower(name)]; present && len(indices) > 0 {
				return module, indices[0], true
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.MethodFirstOverload(ci.ParentName[:dot], ci.ParentName[dot+1:], name)
			}
			return "", 0, false
		}
	}
	return "", 0, false
}

func (l *Loader) UnimplementedAbstractMethods(module, className string) map[string]string {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		overridden := map[string]bool{}
		abstractDecl := map[string]string{}
		for ci := chunk.Classes[i]; ; {
			for method := range ci.Methods {
				isAbstract := false
				for _, dec := range ci.MethodDecorators[method] {
					if strings.EqualFold(dec.Name, "abstract") {
						isAbstract = true
						break
					}
				}
				if isAbstract {
					if !overridden[method] {
						if _, seen := abstractDecl[method]; !seen {
							abstractDecl[method] = ci.Name
						}
					}
				} else {
					overridden[method] = true
					delete(abstractDecl, method)
				}
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				for method, owner := range l.UnimplementedAbstractMethods(ci.ParentName[:dot], ci.ParentName[dot+1:]) {
					if !overridden[method] {
						if _, seen := abstractDecl[method]; !seen {
							abstractDecl[method] = owner
						}
					}
				}
			}
			break
		}
		return abstractDecl
	}
	return nil
}

func (l *Loader) ModuleMethodParamNames(module string, className string, methodName string) ([]string, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script class %s referenced without a main chunk", className)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	return chunk.MethodParamNames(className, methodName)
}

func (l *Loader) ModuleConstructorParamNames(module string, className string) ([]string, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script class %s referenced without a main chunk", className)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	return chunk.ConstructorParamNames(className)
}

func (l *Loader) ModuleFunctionParamNames(module string, index int64) ([]string, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script function referenced without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	return chunk.FunctionParamNames(index)
}

func (l *Loader) OrderModuleFunctionNamedArgs(module string, index int64, paramOffset int, args []runtime.Value, names []string, caller *bytecode.VM) ([]runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script function referenced without a main chunk")
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	ordered, err := vm.OrderNamedArgs(index, paramOffset, args, names)
	l.releaseModuleVM(pool, vm, err)
	return ordered, err
}

func (l *Loader) ApplyModuleFieldDecorators(module string, className string, field string, value runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return value, nil
	}
	for idx := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[idx].Name, className) {
			continue
		}
		vm, pool := l.moduleVM(module, chunk, caller)
		result, err := vm.ApplyFieldDecoratorsForClass(int64(idx), field, value)
		l.releaseModuleVM(pool, vm, err)
		return result, err
	}
	return value, nil
}

func (l *Loader) ModuleFunctionInfo(module string, index int64) (bytecode.FunctionInfo, error) {
	if module == "" {
		if !l.hasMainChunk {
			return bytecode.FunctionInfo{}, fmt.Errorf("entry-script function referenced without a main chunk")
		}
		return l.mainChunk.FunctionInfoAt(index)
	}
	chunk, ok := l.chunkValue(module)
	if !ok {
		return bytecode.FunctionInfo{}, fmt.Errorf("module %s is not loaded", module)
	}
	return chunk.FunctionInfoAt(index)
}

func (l *Loader) CallModuleMethod(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	return l.callModuleMethod(module, className, methodName, instance, args, caller, nil)
}

// CallModuleMethodFrom is CallModuleMethod with no caller (a data-only method wrapper), recording invoker as the worker's profile parent only.
func (l *Loader) CallModuleMethodFrom(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, invoker *bytecode.VM) (runtime.Value, error) {
	return l.callModuleMethod(module, className, methodName, instance, args, nil, invoker)
}

func (l *Loader) callModuleMethod(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, caller *bytecode.VM, invoker *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		// Main-chunk classes carry Module="". Sub-VMs running stdlib
		// modules dispatch into the entry chunk through this branch
		// when invoking a method on a user instance (e.g. the F3
		// dunder protocol: streams.copy(src, ...) calls
		// src.__read(n) where src is a main-chunk class).
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script instance method %s.%s called without a main chunk", className, methodName)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			// Native modules (http, process, ...) carry no Geblang chunk, so an
			// unresolved method on one of their class instances is simply
			// undefined, not an unloaded module; report it as such so the VM
			// matches the evaluator's "unknown method" error.
			if native.IsNativeModule(module) {
				return nil, &runtime.MethodNotFoundError{Class: className, Method: methodName}
			}
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	if invoker != nil && pool != nil {
		vm.SetProfileParent(invoker)
	}
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 {
		result, err = vm.CallMethodTyped(instance, methodName, args, nil, types)
	} else {
		result, err = vm.CallMethodFast(instance, methodName, args)
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallModuleMethodNamed dispatches a cross-module instance method with named-argument metadata, binding names in the home chunk so declared defaults engage (including for an omitted middle parameter).
func (l *Loader) CallModuleMethodNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script instance method %s.%s called without a main chunk", className, methodName)
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			if native.IsNativeModule(module) {
				return nil, &runtime.MethodNotFoundError{Class: className, Method: methodName}
			}
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 {
		result, err = vm.CallMethodTyped(instance, methodName, args, names, types)
	} else {
		result, err = vm.CallMethodFastNamed(instance, methodName, args, names)
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// CallModuleDestructor fires a cross-module instance's `func ~Class()` in its home chunk on a home worker. The worker suppresses its own cleanup, so a destructor that builds more destructibles hands them up to caller for the re-drain.
func (l *Loader) CallModuleDestructor(module string, className string, instance *runtime.Instance, caller *bytecode.VM) error {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		di := chunk.Classes[i].DestructorIndex
		if di < 0 {
			return nil
		}
		vm, pool := l.moduleVM(module, chunk, caller)
		_, err := vm.CallFunctionRaw(di, []runtime.Value{instance})
		l.adoptDestructibles(pool, vm, caller)
		l.releaseModuleVM(pool, vm, err)
		return err
	}
	return nil
}

func (l *Loader) ListAllClasses() []runtime.Value {
	out := []runtime.Value{}
	appendChunkClasses := func(module string, chunk bytecode.Chunk) {
		for i, classInfo := range chunk.Classes {
			out = append(out, bytecode.BuildBytecodeClass(chunk, classInfo, int64(i), module))
		}
	}
	l.records.Range(func(k, v any) bool {
		appendChunkClasses(k.(string), v.(*moduleRecord).chunk)
		return true
	})
	// Entry chunk too, so reflect.classes() from an imported module sees it.
	if l.hasMainChunk {
		appendChunkClasses("", l.mainChunk)
	}
	return out
}

func (l *Loader) LookupModuleInterface(module, name string) (bytecode.InterfaceInfo, bool) {
	var chunk bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return bytecode.InterfaceInfo{}, false
		}
		chunk = l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return bytecode.InterfaceInfo{}, false
		}
		chunk = c
	}
	for _, iface := range chunk.Interfaces {
		if strings.EqualFold(iface.Name, name) {
			return iface, true
		}
	}
	return bytecode.InterfaceInfo{}, false
}

// FindFunctionByName scans every loaded module's chunk for an
// exported function by name. Returns nil when no match.
func (l *Loader) FindFunctionByName(name string) (runtime.Value, bool) {
	var found runtime.Value
	var ok bool
	l.records.Range(func(_, v any) bool {
		module := v.(*moduleRecord).module
		if module == nil {
			return true
		}
		if value, has := module.Exports[name]; has {
			switch fn := value.(type) {
			case runtime.Function, runtime.OverloadedFunction, runtime.BytecodeFunction, runtime.DecoratorTarget:
				found, ok = fn, true
				return false
			}
		}
		return true
	})
	return found, ok
}

// FindClassByName scans every loaded module's chunk for a class with
// the given bare name and returns a BytecodeClass value bound to that
// chunk. Used by reflect.class(name) so framework helpers can resolve
// a user class without needing the originating module on import.
func classFromChunk(chunk bytecode.Chunk, module, name, key string) (runtime.Value, bool) {
	for idx, classInfo := range chunk.Classes {
		if strings.EqualFold(classInfo.Name, name) || strings.ToLower(classInfo.Name) == key {
			return bytecode.BuildBytecodeClass(chunk, classInfo, int64(idx), module), true
		}
	}
	return nil, false
}

func (l *Loader) FindClassByName(name string) (runtime.Value, bool) {
	key := strings.ToLower(name)
	// Prefer the entry chunk so a bare-name lookup resolves the user's class over a same-named stdlib/module class, matching the evaluator's scope-chain resolution.
	if l.hasMainChunk {
		if r, found := classFromChunk(l.mainChunk, "", name, key); found {
			return r, true
		}
	}
	// Several modules may declare the name; the alphabetically first module wins so every lookup agrees.
	for _, module := range l.moduleNamesSorted() {
		v, ok := l.records.Load(module)
		if !ok {
			continue
		}
		if r, found := classFromChunk(v.(*moduleRecord).chunk, module, name, key); found {
			return r, true
		}
	}
	return nil, false
}

type sortedModuleNames struct {
	gen   uint64
	names []string
}

func (l *Loader) moduleNamesSorted() []string {
	gen := l.modulesGen.Load()
	if cached := l.sortedModules.Load(); cached != nil && cached.gen == gen {
		return cached.names
	}
	var modules []string
	l.records.Range(func(k, _ any) bool {
		modules = append(modules, k.(string))
		return true
	})
	sort.Strings(modules)
	l.sortedModules.Store(&sortedModuleNames{gen: gen, names: modules})
	return modules
}

func (l *Loader) ClassValueInModule(module, className string) (runtime.Value, bool) {
	if class, ok := l.nativeClassFor(module, className); ok {
		return class, true
	}
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil, false
	}
	return classFromChunk(chunk, module, className, strings.ToLower(className))
}

func (l *Loader) PersistModuleGlobals(vm *bytecode.VM) {
	module := vm.ModuleName()
	if module == "" {
		return
	}
	if rec, ok := l.recordFor(module); ok {
		persistModuleGlobals(vm, rec)
	}
}

func (l *Loader) RuntimeClassFor(module string, className string) (*runtime.Class, bool) {
	if class, ok := l.nativeClassFor(module, className); ok {
		return class, true
	}
	cacheKey := module + "." + className
	if v, ok := l.runtimeClasses.Load(cacheKey); ok {
		rc, _ := v.(*runtime.Class)
		return rc, rc != nil
	}
	chunk, ok := l.chunkFor(module)
	if !ok {
		l.runtimeClasses.Store(cacheKey, (*runtime.Class)(nil))
		return nil, false
	}
	idx := -1
	for i := range chunk.Classes {
		if strings.EqualFold(chunk.Classes[i].Name, className) {
			idx = i
			break
		}
	}
	if idx < 0 {
		l.runtimeClasses.Store(cacheKey, (*runtime.Class)(nil))
		return nil, false
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	rc := vm.RuntimeClassValue(int64(idx))
	l.releaseModuleVM(pool, vm, nil)
	l.runtimeClasses.Store(cacheKey, rc)
	return rc, rc != nil
}

// ModuleAliasesFor returns the import aliases a module's own source uses, to resolve its qualified types.
func (l *Loader) ModuleAliasesFor(module string) map[string]string {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil
	}
	return chunk.ModuleAliases
}

func (l *Loader) FromImportsFor(module string) map[string]string {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil
	}
	return chunk.FromImports
}
