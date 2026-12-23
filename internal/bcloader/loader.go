// Package bcloader is the production bytecode module loader, importing neither evaluator nor check (those two couplings are injected via Options).
package bcloader

import (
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

	// Parsed returns a parse of source made earlier in the run that the loader may own; nil always parses.
	Parsed func(sourcePath string, source []byte) (*ast.Program, bool)
}

// moduleRecord is a loaded module's published state, stored once and read lock-free. globalsVM is mutated in place under globalsMu (cross-module global write-back); the record pointer is stable.
type moduleRecord struct {
	module *runtime.Module
	chunk  bytecode.Chunk
	// globalsMu guards globalsVM: restores share the read lock, so concurrent calls into one module never wait on each other; a write-back takes the write lock. Module-global writes persist with lost-update semantics under concurrency (use a thread-safe handle for shared state).
	globalsMu sync.RWMutex
	globalsVM []runtime.VMValue
	// globalsStamp names globalsVM's current contents; changed under globalsMu on every write-back.
	globalsStamp   atomic.Uint64
	decorators     bytecode.FunctionDecoratorState
	ifaceFallbacks bytecode.InterfaceFallbackState
	// provisional marks a module first loaded inside an isolated request: the program has not run its body yet.
	provisional atomic.Bool
	path        string
}

// reentrantMutex serializes module loads across goroutines but lets a load's own goroutine re-enter for nested imports.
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

// reenter takes a nested hold; only the goroutine already owning m may call it.
func (m *reentrantMutex) reenter() { m.count++ }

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
	// bodyChunks holds the chunk of each module whose top level is running, so calls back into it during its own import resolve.
	bodyChunks sync.Map
	// loadOrder lists source modules as they start loading, for reflect.classes().
	loadOrderMu sync.Mutex
	loadOrder   []string
	// sortedModules caches the record keys in order for bare-name class lookup; modulesGen invalidates it.
	sortedModules atomic.Pointer[sortedModuleNames]
	modulesGen    atomic.Uint64
	// runtimeClasses caches the built *runtime.Class per "module.Class" so a cross-module parent chain is materialised once (immutable).
	runtimeClasses sync.Map
	mainVM         *bytecode.VM
	// loadLock serializes cross-goroutine loads (so the shared modulePaths mutation and cycle set stay safe) while allowing nested same-goroutine loads.
	loadLock *reentrantMutex
	loading  map[string]bool
	// vmPools is copy-on-write (inserts under vmPoolsMu) so a cross-module call finds its pool with a plain map read.
	vmPools   atomic.Pointer[map[string]*vmPool]
	vmPoolsMu sync.Mutex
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

// chunkValue points at the record's chunk, which is never replaced once stored; callers must not mutate it.
func (l *Loader) chunkValue(module string) (*bytecode.Chunk, bool) {
	if rec, ok := l.recordFor(module); ok {
		return &rec.chunk, true
	}
	return l.bodyChunk(module)
}

func (l *Loader) bodyChunk(module string) (*bytecode.Chunk, bool) {
	if v, ok := l.bodyChunks.Load(module); ok {
		return v.(*bytecode.Chunk), true
	}
	return nil, false
}

func (l *Loader) ModuleChunk(module string) (*bytecode.Chunk, bool) {
	return l.chunkFor(module)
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
	return native.ScopedTypeLookup(program, canonical, source.Target)
}

// AliasSourcesFresh reports whether every module a cached chunk consulted for aliases still resolves to the same unchanged file.
func AliasSourcesFresh(chunk bytecode.Chunk, paths []string) bool {
	resolver := modules.NewSnapshotResolver(paths)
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
		sum, err := modules.FileHash(path)
		if err != nil || sum != src.Hash {
			return false
		}
	}
	return true
}

// AnalysisDepsFresh reports whether every module a cached chunk was analysed against still resolves to the same unchanged file.
func AnalysisDepsFresh(chunk bytecode.Chunk, root []string) bool {
	for _, dep := range chunk.AnalysisDeps {
		path, sum, ok := modules.ResolvedSourceHash(append(append([]string(nil), dep.Dirs...), root...), dep.Module)
		if !ok || path != dep.Path || sum != dep.Hash {
			return false
		}
	}
	return true
}

func (l *Loader) parseModule(canonical, path string, source []byte) (*ast.Program, error) {
	if l.opts.Parsed != nil {
		if program, ok := l.opts.Parsed(path, source); ok {
			return program, nil
		}
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse module %s: %s", canonical, p.ErrorsIn(path))
	}
	return program, nil
}

// moduleChunk returns a module's chunk and exported aliases, from the cache when it is still valid and otherwise by parsing and compiling the source.
func (l *Loader) moduleChunk(canonical, path string, source []byte) (bytecode.Chunk, map[string]string, error) {
	if l.opts.Cached != nil {
		if chunk, ok := l.opts.Cached(canonical, path, source, l.modulePaths); ok {
			return chunk, chunk.ExportedTypeAliases, nil
		}
	}
	program, err := l.parseModule(canonical, path, source)
	if err != nil {
		return bytecode.Chunk{}, nil, err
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

func (l *Loader) EntryDeclaredModule() (string, bool) {
	return l.mainChunk.DeclaredModule, l.hasMainChunk
}

func (l *Loader) AdoptEntryChunk(chunk bytecode.Chunk) {
	if !l.hasMainChunk {
		l.SetMainChunk(chunk)
	}
}

// SetMainVM connects the running entry VM so its globals/interface-defaults read live.
func (l *Loader) SetMainVM(vm *bytecode.VM) {
	l.mainVM = vm
	vm.MarkTraceRoot()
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
	return l.loadLocked(canonical, alias)
}

// LoadModuleHeld is LoadModule for an import made by a module body this goroutine is loading, so the lock is already ours.
func (l *Loader) LoadModuleHeld(canonical string, alias string) (*runtime.Module, error) {
	if rec, ok := l.recordFor(canonical); ok {
		return rec.module, nil
	}
	l.loadLock.reenter()
	defer l.loadLock.Unlock()
	return l.loadLocked(canonical, alias)
}

// LoadModuleIn runs an import statement for caller: inside an isolated request a module the program has not loaded is loaded for that request only, and the program's own first import runs the module body again.
func (l *Loader) LoadModuleIn(canonical string, alias string, caller *bytecode.VM, held bool) (*runtime.Module, error) {
	scope := scopeOf(caller)
	if rec, ok := l.recordFor(canonical); ok && !rec.provisional.Load() {
		return rec.module, nil
	}
	if scope != nil {
		if module, ok := scope.Loaded(canonical); ok {
			return module, nil
		}
	}
	if held {
		l.loadLock.reenter()
	} else {
		l.loadLock.Lock()
	}
	defer l.loadLock.Unlock()
	rec, ok := l.recordFor(canonical)
	if !ok {
		return l.loadIn(canonical, alias, scope)
	}
	if !rec.provisional.Load() {
		return rec.module, nil
	}
	if scope != nil {
		if module, ok := scope.Loaded(canonical); ok {
			return module, nil
		}
	}
	vm, err := l.runModuleBody(canonical, rec.path, rec.chunk, scope)
	if err != nil {
		return nil, err
	}
	if scope != nil {
		scope.AdoptLoaded(canonical, rec.module, vm.GlobalsSnapshotVM())
		return rec.module, nil
	}
	rec.globalsMu.Lock()
	rec.globalsVM = vm.GlobalsSnapshotVM()
	rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
	rec.globalsMu.Unlock()
	rec.provisional.Store(false)
	vm.Retire()
	return rec.module, nil
}

// runModuleBody runs a module's top level and init blocks on a fresh VM, inside scope when given.
func (l *Loader) runModuleBody(canonical, path string, chunk bytecode.Chunk, scope *bytecode.IsolationScope) (*bytecode.VM, error) {
	previousPaths := l.modulePaths
	l.modulePaths = append([]string{filepath.Dir(path)}, l.modulePaths...)
	vm := bytecode.NewVMWithModuleLoader(chunk, l.stdout, l)
	vm.SetModuleName(canonical)
	vm.SetModulePaths(l.modulePaths)
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetIsolationScope(scope)
	vm.SetHoldsLoadLock(true)
	err := vm.Run()
	vm.SetHoldsLoadLock(false)
	l.modulePaths = previousPaths
	if err != nil {
		if thrown := bytecode.ModuleImportError(canonical, path, err); thrown != nil {
			return nil, thrown
		}
		return nil, fmt.Errorf("evaluate module %s: %w", canonical, err)
	}
	return vm, nil
}

func (l *Loader) loadLocked(canonical string, alias string) (*runtime.Module, error) {
	return l.loadIn(canonical, alias, nil)
}

func (l *Loader) loadIn(canonical string, alias string, scope *bytecode.IsolationScope) (*runtime.Module, error) {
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
	l.loadOrderMu.Lock()
	l.loadOrder = append(l.loadOrder, canonical)
	l.loadOrderMu.Unlock()

	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read module %s: %w", canonical, err)
	}
	chunk, exportedAliases, err := l.moduleChunk(canonical, path, source)
	if err != nil {
		return nil, err
	}
	chunk.SetTraceSource(canonical, path)
	l.bodyChunks.Store(canonical, &chunk)
	vm, err := l.runModuleBody(canonical, path, chunk, scope)
	l.bodyChunks.Delete(canonical)
	if err != nil {
		return nil, err
	}
	exports, err := vm.Exports()
	if err != nil {
		return nil, fmt.Errorf("export module %s: %w", canonical, err)
	}
	module := &runtime.Module{Name: alias, Canonical: canonical, Exports: exports, TypeAliases: exportedAliases, Vars: bytecode.ModuleVars(chunk)}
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
	module.MarkShared()
	rec := &moduleRecord{
		module:         module,
		chunk:          chunk,
		globalsVM:      vm.GlobalsSnapshotVM(),
		decorators:     vm.FunctionDecoratorState(),
		ifaceFallbacks: vm.InterfaceFallbackState(),
		path:           path,
	}
	rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
	if scope != nil {
		rec.provisional.Store(true)
		rec.globalsVM = runtime.CloneVMValues(rec.globalsVM)
		scope.AdoptLoaded(canonical, module, vm.GlobalsSnapshotVM())
	}
	l.records.Store(canonical, rec)
	l.modulesGen.Add(1)
	if scope == nil {
		vm.Retire()
	}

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
func (l *Loader) ifaceFallbackStateOf(module string, rec *moduleRecord) bytecode.InterfaceFallbackState {
	if module == "" && l.mainVM != nil {
		return l.mainVM.LiveInterfaceFallbackState()
	}
	if rec != nil {
		return rec.ifaceFallbacks
	}
	return bytecode.InterfaceFallbackState{}
}

// restoreModuleGlobals loads a worker's globals: the entry chunk reads live from the main VM; a sub-module restores its live module globals (mutations persist via releaseModuleVM's write-back).
// globalsOwner picks the live VM whose globals a worker for module must share: the nearest same-module VM on the call chain, else the caller's isolated request copy, else the entry VM for its own module.
func (l *Loader) globalsOwner(module string, caller *bytecode.VM) *bytecode.VM {
	return l.globalsOwnerIn(module, caller, scopeOf(caller))
}

func (l *Loader) globalsOwnerIn(module string, caller *bytecode.VM, scope *bytecode.IsolationScope) *bytecode.VM {
	if caller != nil {
		if owner := caller.GlobalsOwnerFor(module); owner != nil {
			return owner
		}
	}
	if scope != nil {
		return l.requestOwner(scope, module)
	}
	if l.isEntry(module) {
		return l.mainVM
	}
	return nil
}

func scopeOf(caller *bytecode.VM) *bytecode.IsolationScope {
	if caller == nil {
		return nil
	}
	return caller.IsolationScope()
}

func (l *Loader) isEntry(module string) bool {
	return l.mainVM != nil && (module == "" || l.mainVM.ModuleName() == module)
}

// requestOwner returns the request's copy of module's globals, copying the program's on the request's first access.
func (l *Loader) requestOwner(scope *bytecode.IsolationScope, module string) *bytecode.VM {
	if l.isEntry(module) {
		return scope.Owner(l.mainVM.ModuleName(), l.mainVM.GlobalsSource)
	}
	return scope.Owner(module, func(copy func([]runtime.VMValue)) bool {
		rec, ok := l.recordFor(module)
		if !ok {
			return false
		}
		rec.globalsMu.RLock()
		defer rec.globalsMu.RUnlock()
		copy(rec.globalsVM)
		return true
	})
}

// RequestGlobalsOwner resolves where a program VM's callable, run from caller inside an isolated request, reads and writes module globals.
func (l *Loader) RequestGlobalsOwner(module string, caller *bytecode.VM) *bytecode.VM {
	return l.globalsOwner(module, caller)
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
	// A stamp read outside the lock is safe: a stale match only orders this call before a concurrent write-back.
	if vm.AdoptStampedGlobals(rec.globalsStamp.Load()) {
		return
	}
	rec.globalsMu.RLock()
	vm.AdoptGlobalsVM(rec.globalsVM, rec.globalsStamp.Load())
	rec.globalsMu.RUnlock()
}

// persistModuleGlobals writes a worker's reassigned module globals back to the module's record; a run that reassigned none takes no lock.
func persistModuleGlobals(vm *bytecode.VM, rec *moduleRecord) {
	if !vm.HasDirtyGlobals() {
		return
	}
	rec.globalsMu.Lock()
	next := bytecode.NewGlobalsStamp()
	vm.PersistDirtyGlobalsKeeping(rec.globalsVM, rec.globalsStamp.Load(), next)
	rec.globalsStamp.Store(next)
	rec.globalsMu.Unlock()
}

const (
	maxPooledVMs   = 128
	pooledVMsFloor = 2
)

// vmPool keeps a module's idle worker VMs for reuse. Unlike sync.Pool it is
// not emptied at every garbage collection: that made a busy program rebuild
// a worker for most cross-module calls, and the discarded workers made it
// collect more often still.
type vmPool struct {
	idle bytecode.IdleVMPool
	// rec is the module's record once published; a pool can exist before its module finishes loading.
	rec atomic.Pointer[moduleRecord]
}

// poolFor returns module's worker pool and its record, if published.
func (l *Loader) poolFor(module string) (*vmPool, *moduleRecord) {
	var pool *vmPool
	if pools := l.vmPools.Load(); pools != nil {
		pool = (*pools)[module]
	}
	if pool == nil {
		pool = l.addPool(module)
	}
	rec := pool.rec.Load()
	if rec == nil && module != "" {
		if found, ok := l.recordFor(module); ok {
			pool.rec.Store(found)
			rec = found
		}
	}
	return pool, rec
}

func (l *Loader) addPool(module string) *vmPool {
	l.vmPoolsMu.Lock()
	defer l.vmPoolsMu.Unlock()
	old := l.vmPools.Load()
	if old != nil {
		if pool := (*old)[module]; pool != nil {
			return pool
		}
	}
	next := make(map[string]*vmPool, 1)
	if old != nil {
		for k, v := range *old {
			next[k] = v
		}
	}
	pool := &vmPool{}
	pool.idle.Init(maxPooledVMs, pooledVMsFloor)
	next[module] = pool
	l.vmPools.Store(&next)
	return pool
}

// hostChunk resolves module's chunk and worker pool with one table read on the warm path.
func (l *Loader) hostChunk(module string) (*vmPool, *bytecode.Chunk, bool) {
	pool, rec := l.poolFor(module)
	if module == "" {
		if !l.hasMainChunk {
			return pool, nil, false
		}
		return pool, &l.mainChunk, true
	}
	if rec == nil {
		chunk, ok := l.bodyChunk(module)
		return pool, chunk, ok
	}
	return pool, &rec.chunk, true
}

func (p *vmPool) Get() *bytecode.VM { return p.idle.Get() }

func (p *vmPool) Put(vm *bytecode.VM) { p.idle.Put(vm) }

// moduleVM returns a pooled (or fresh) host VM bound to the module's
// chunk and configured with the module's canonical state. Hosts carry
// per-call configuration only; pooling them avoids a full VM
// construction per cross-module call.
func (l *Loader) moduleVM(module string, chunk *bytecode.Chunk, caller *bytecode.VM) (*bytecode.VM, *vmPool) {
	if host := reentryWorker(module, caller); host != nil {
		return host, nil
	}
	pool, rec := l.poolFor(module)
	vm := l.checkoutWorker(pool, rec, module, chunk, caller, scopeOf(caller))
	vm.SetTraceCaller(caller)
	return vm, pool
}

// reentryWorker returns a still-active ancestor worker for module on caller's chain (hence same goroutine), so a nested call shares its live globals.
func reentryWorker(module string, caller *bytecode.VM) *bytecode.VM {
	steps := 0
	for h := caller; h != nil; h = h.ReentryHost() {
		if h.ReentryActive() && h.ModuleName() == module {
			h.IncReentryDepth(caller)
			return h
		}
		if steps++; steps > 4096 { // defensive: never loop on a malformed/cyclic host chain
			break
		}
	}
	return nil
}

// hostedModuleVM is moduleVM for a caller that already resolved pool and chunk via hostChunk; a nil pool marks the borrowed re-entry reuse.
func (l *Loader) hostedModuleVM(pool *vmPool, module string, chunk *bytecode.Chunk, caller *bytecode.VM) (*bytecode.VM, *vmPool) {
	return l.hostedModuleVMIn(pool, module, chunk, caller, scopeOf(caller))
}

// hostedModuleVMIn is hostedModuleVM for a call made inside scope, which a callerless call names separately.
func (l *Loader) hostedModuleVMIn(pool *vmPool, module string, chunk *bytecode.Chunk, caller *bytecode.VM, scope *bytecode.IsolationScope) (*bytecode.VM, *vmPool) {
	if host := reentryWorker(module, caller); host != nil {
		return host, nil
	}
	vm := l.checkoutWorker(pool, pool.rec.Load(), module, chunk, caller, scope)
	vm.SetTraceCaller(caller)
	return vm, pool
}

func (l *Loader) checkoutWorker(pool *vmPool, rec *moduleRecord, module string, chunk *bytecode.Chunk, caller *bytecode.VM, scope *bytecode.IsolationScope) *bytecode.VM {
	vm := pool.Get()
	if vm == nil {
		vm = bytecode.NewWorkerVMWithModuleLoader(*chunk, l.stdout, l)
	}
	vm.SetModuleName(module)
	vm.SetModulePaths(l.basePaths)
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetIsolationScope(scope)
	if caller != nil {
		if native := caller.StatefulNative(); native != nil {
			vm.SetStatefulNativeCaller(native)
		}
	}
	var decorators bytecode.FunctionDecoratorState
	if owner := l.globalsOwnerIn(module, caller, scope); owner != nil && owner != vm {
		vm.AdoptGlobalsFrom(owner)
		switch {
		case !owner.RequestCopy():
			decorators = owner.LiveFunctionDecoratorState()
		case rec != nil:
			decorators = rec.decorators
		case l.isEntry(module):
			decorators = l.mainVM.LiveFunctionDecoratorState()
		}
	} else {
		l.restoreModuleGlobals(vm, module, rec)
		if rec != nil {
			decorators = rec.decorators
		} else if module == "" && l.mainVM != nil {
			decorators = l.mainVM.LiveFunctionDecoratorState()
		}
	}
	// Decorators run once, on the VM running the module's top level; a worker only ever reuses their results.
	decorators = decorators.AsApplied()
	vm.RestoreFunctionDecoratorState(decorators)
	vm.RestoreInterfaceFallbackState(l.ifaceFallbackStateOf(module, rec))
	// A worker must never be its own re-entry host (a reacquired-from-pool worker passed as its own caller would otherwise form a self-loop).
	if caller == vm {
		caller = nil
	}
	vm.SetReentryHost(caller)
	vm.SetProfileParent(caller)
	vm.InheritForwardThis(caller)
	vm.SetReentryActive(true)
	return vm
}

func (l *Loader) releaseModuleVM(pool *vmPool, vm *bytecode.VM, err error) {
	vm.SetTraceCaller(nil)
	if pool == nil { // borrowed reuse; the owner release persists + recycles.
		vm.DecReentryDepth()
		return
	}
	vm.Retire()
	// Persist module-global writes even when the call threw: the evaluator mutates its live environment immediately, so a write before a throw must survive (the dirty slots already hold only the pre-throw writes).
	if vm.HasGlobalsOwner() {
		vm.MergeGlobalsToOwner()
	} else if module := vm.ModuleName(); module != "" {
		rec := pool.rec.Load()
		if rec == nil {
			rec, _ = l.recordFor(module)
		}
		if rec != nil {
			persistModuleGlobals(vm, rec)
		}
	}
	// ResetForReuse ends the activation itself.
	if err == nil && vm.Recyclable() {
		vm.ResetForReuse()
		pool.Put(vm)
		return
	}
	vm.EndActivation()
	vm.SetReentryActive(false)
	vm.SetReentryHost(nil)
	vm.SetProfileParent(nil)
}

// workerLease is the loader side of a worker leased to one calling VM: the per-call globals protocol of checkoutWorker and releaseModuleVM.
type workerLease struct {
	loader *Loader
	pool   *vmPool
	rec    *moduleRecord
}

// LeaseModuleWorker checks out a worker for module that caller keeps across calls; only a loaded, non-entry module with no VM for it on caller's chain qualifies.
func (l *Loader) LeaseModuleWorker(module string, caller *bytecode.VM) (*bytecode.VM, bytecode.ModuleLeaseHost, bool) {
	if module == "" || caller == nil || (l.mainVM != nil && l.mainVM.ModuleName() == module) || caller.IsolationScope() != nil || caller.GlobalsOwnerFor(module) != nil {
		return nil, nil, false
	}
	pool, rec := l.poolFor(module)
	if rec == nil || len(rec.chunk.Functions) == 0 {
		return nil, nil, false
	}
	vm := l.checkoutWorker(pool, rec, module, &rec.chunk, caller, nil)
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetReentryActive(false)
	vm.SetReentryHost(nil)
	vm.SetProfileParent(nil)
	vm.ClearForwardThis()
	return vm, &workerLease{loader: l, pool: pool, rec: rec}, true
}

func (w *workerLease) BeginLeasedCall(worker *bytecode.VM) {
	w.loader.restoreModuleGlobals(worker, worker.ModuleName(), w.rec)
}

func (w *workerLease) EndLeasedCall(worker *bytecode.VM) {
	persistModuleGlobals(worker, w.rec)
}

func (w *workerLease) ReleaseLease(worker *bytecode.VM, err error) {
	w.loader.releaseModuleVM(w.pool, worker, err)
}

func (w *workerLease) AdoptDestructibles(worker, caller *bytecode.VM) {
	w.loader.adoptDestructibles(w.pool, worker, caller)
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
	host, chunk, ok := l.hostChunk(function.Module)
	if !ok {
		if function.Module == "" {
			return nil, fmt.Errorf("entry-script function invoked without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", function.Module)
	}
	vm, pool := l.hostedModuleVM(host, function.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if function.ParameterOnly {
		result, err = vm.PrepareCollectionParameters(function, args)
	} else if function.Raw {
		result, err = vm.CallRawFunctionValue(function, args)
	} else {
		restore := vm.LabelFunction(function.Index, function.ReceiverClass)
		result, err = vm.CallFunctionBound(function.Index, args, function.TypeBindings, false)
		restore()
	}
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

// CallModuleMethodValue dispatches a bound method/static value pinned to funcIndex on its home module worker; instance is the receiver (nil for a static). Applies the method's decorator wrapper with the receiver bound, matching a bound-method value's semantics.
func (l *Loader) CallModuleMethodValue(module string, funcIndex int64, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	return l.CallModuleMethodValueAs(module, funcIndex, "", instance, args, names, caller)
}

func (l *Loader) CallModuleMethodValueAs(module string, funcIndex int64, receiverClass string, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script method value invoked without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	restore := vm.LabelFunction(funcIndex, receiverClass)
	result, err := vm.CallBoundMethodValue(instance, funcIndex, args, names, caller.CallTypeArguments())
	restore()
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) ResolveMethodValue(module, className, name string, caller *bytecode.VM) (runtime.BytecodeFunction, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return runtime.BytecodeFunction{}, false
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	fn, found := vm.ResolveMethodValue(className, name)
	l.releaseModuleVM(pool, vm, nil)
	return fn, found
}

// CallModuleHandlerIsolated runs a cross-module server handler on its home module's VM. There the handler is same-module, so the VM's per-request isolation applies (a fresh callVM with cloned globals and, for a closure, cloned upvalues); the home VM's own globals are read but never mutated, so nothing persists back and handler state stays per-request.
func (l *Loader) CallModuleHandlerIsolated(fn runtime.Value, module string, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script handler invoked without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	result, err := vm.CallIsolatedHandler(fn, args)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

// CallModuleHandlerIsolatedScoped is CallModuleHandlerIsolated with the request scope's native caller on the home module's worker.
func (l *Loader) CallModuleHandlerIsolatedScoped(fn runtime.Value, module string, args []runtime.Value, caller *bytecode.VM, native bytecode.StatefulNativeCaller) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script handler invoked without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.SetStatefulNativeCaller(native)
	result, err := vm.CallIsolatedHandler(fn, args)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallModuleClosure(closure runtime.BytecodeClosure, args []runtime.Value, caller *bytecode.VM) (runtime.Value, error) {
	var chunk *bytecode.Chunk
	if closure.Module == "" {
		// Closures created in the entry script carry Module="".
		// Dispatch against the main chunk so the FunctionIndex
		// resolves to the closure's body rather than whatever
		// happens to live at that index in some sub-VM's chunk.
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script closure invoked without a main chunk")
		}
		chunk = &l.mainChunk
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
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) ConstructModuleClass(class runtime.BytecodeClass, args []runtime.Value, typeArgs []string, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("construct %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.ConstructClassFast(class.Index, args, typeArgs)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) RunModuleTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("test.run %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, caller)
	result, err := vm.RunTestClassAt(class.Index, tagFilter, methodFilter, nameFilter)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) ConstructModuleClassNamed(class runtime.BytecodeClass, args []runtime.Value, names []string, typeArgs []string, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("construct %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, caller)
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
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallModuleReceiverOverloaded(module string, indices []int64, label, name string, receiver runtime.Value, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallReceiverOverloaded(indices, label, name, receiver, args, names, caller)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallModuleOverloadedNamed(module string, indices []int64, displayName string, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	chunk, ok := l.overloadChunk(module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallOverloadedFastNamed(indices, displayName, args, names, caller, caller.CallTypeArguments())
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) overloadChunk(module string) (*bytecode.Chunk, bool) {
	if module == "" {
		if !l.hasMainChunk {
			return nil, false
		}
		return &l.mainChunk, true
	}
	return l.chunkValue(module)
}

// ConstructorsForModuleClass evaluates `reflect.constructors(class)`
// against the chunk that declared the class.
func (l *Loader) ConstructorsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("reflect.constructors %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, nil)
	result, err := vm.ReflectConstructorsForChunkClass(class)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) FieldsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("reflect.fields %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, nil)
	result, err := vm.ReflectFieldsForChunkClass(class)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// DeserializeModuleClass picks the right chunk for a class returned
// from another module (or the main program) and runs the local
// deserialize path on a sub-VM bound to that chunk.
func (l *Loader) DeserializeModuleClass(class runtime.BytecodeClass, value runtime.Value, typeArgs []string, budget *runtime.ExponentBudget) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("deserialize %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, nil)
	result, err := vm.DeserializeIntoChunkClass(class, value, typeArgs, budget)
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

// RowMapFieldsForModuleClass computes row-mapping metadata on a worker so concurrent callers never touch a running VM.
func (l *Loader) RowMapFieldsForModuleClass(class runtime.BytecodeClass) ([]native.RowMapField, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("db row mapping %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, nil)
	result, err := vm.RowMapFieldsForChunkClass(class)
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
	return caller.OwnBridgedValue(result), err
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
	return caller.OwnBridgedValue(result), err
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
			if len(class.Constructors) == 0 {
				return runtime.Null{}, nativeParentWithoutConstructor(className, len(args))
			}
			methods = class.Constructors
		}
		if len(methods) == 1 && methods[0].Native != nil {
			return methods[0].Native(instance, args)
		}
		if len(methods) == 0 && instance != nil && instance.Class != nil {
			return nil, &runtime.MethodNotFoundError{Class: instance.Class.Name, Method: methodName}
		}
	}
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script parent dispatch called without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallMethodAs(className, instance, methodName, args)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallModuleOverloadedSpread(module string, indices []int64, name string, args []runtime.Value, names []string, fromSpread []bool, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script overload %s called without a main chunk", name)
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	result, err := vm.CallOverloadedSpread(indices, name, args, names, fromSpread)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallParentInModuleNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	if class, ok := l.nativeClassFor(module, className); ok {
		if methodName == className && len(class.Constructors) == 0 {
			return runtime.Null{}, nativeParentWithoutConstructor(className, len(args))
		}
		if len(class.Methods[strings.ToLower(methodName)]) == 0 && methodName != className && instance != nil && instance.Class != nil {
			return nil, &runtime.MethodNotFoundError{Class: instance.Class.Name, Method: methodName}
		}
		return nil, errors.New(runtime.NamedArgsUnsupported)
	}
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script parent dispatch called without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallMethodAsNamed(className, instance, methodName, args, names)
	l.adoptDestructibles(pool, vm, caller)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

// nativeParentWithoutConstructor makes parent() on a constructorless native class a no-op, as the evaluator does.
func nativeParentWithoutConstructor(className string, argc int) error {
	if argc != 0 {
		return fmt.Errorf("%s constructor expects no arguments", className)
	}
	return nil
}

// CallInheritedConstructorInModule runs the zero-argument constructor a class inherits, on its home module's worker.
func (l *Loader) CallInheritedConstructorInModule(module string, className string, instance *runtime.Instance, caller *bytecode.VM) error {
	if class, ok := l.nativeClassFor(module, className); ok {
		if len(class.Constructors) == 1 && class.Constructors[0].Native != nil {
			_, err := class.Constructors[0].Native(instance, nil)
			return err
		}
		if len(class.Constructors) == 0 {
			return nil
		}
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
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil
		}
		chunk = &l.mainChunk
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

func (l *Loader) chunkFor(module string) (*bytecode.Chunk, bool) {
	if module == "" {
		if !l.hasMainChunk {
			return nil, false
		}
		return &l.mainChunk, true
	}
	return l.chunkValue(module)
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
			if runtime.TypeNamesMatch(ci.Name, targetSimpleName) {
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
	return l.StaticValueForModuleClassIn(module, className, name, nil)
}

// StaticValueForModuleClassIn reads a module class static as code inside scope sees it.
func (l *Loader) StaticValueForModuleClassIn(module, className, name string, scope *bytecode.IsolationScope) (runtime.Value, bool) {
	chunk, idx, _, _, ok := l.staticSlot(module, className, name)
	if !ok {
		return nil, false
	}
	return chunk.StaticValueIn(idx, scope), true
}

// StaticSlotForModuleClass reports a module class static's declared type and owning class, for checked writes.
func (l *Loader) StaticSlotForModuleClass(module, className, name string) (string, string, bool) {
	_, _, declared, owner, ok := l.staticSlot(module, className, name)
	return declared, owner, ok
}

// SetStaticValueForModuleClass writes a module class static where the module's own code reads it.
func (l *Loader) SetStaticValueForModuleClass(module, className, name string, value runtime.Value) bool {
	return l.SetStaticValueForModuleClassIn(module, className, name, value, nil)
}

// SetStaticValueForModuleClassIn writes a module class static for code inside scope.
func (l *Loader) SetStaticValueForModuleClassIn(module, className, name string, value runtime.Value, scope *bytecode.IsolationScope) bool {
	chunk, idx, _, _, ok := l.staticSlot(module, className, name)
	if ok {
		chunk.WriteStaticValueIn(idx, value, scope)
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
				return *chunk, idx, ci.StaticTypes[name], ci.Name, true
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

func (l *Loader) MethodOverloadApplies(module, className, methodName string, static bool, args []runtime.Value, widen bool) bool {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return false
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	applies := vm.OverloadApplies(className, methodName, static, args, widen)
	l.releaseModuleVM(pool, vm, nil)
	return applies
}

// StaticNamedOverloadApplies is MethodOverloadApplies for a static call with named arguments.
func (l *Loader) StaticNamedOverloadApplies(module, className, methodName string, args []runtime.Value, names []string) bool {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return false
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	applies := vm.StaticNamedOverloadApplies(className, methodName, args, names)
	l.releaseModuleVM(pool, vm, nil)
	return applies
}

// MethodLiteralOverloadCost is MethodOverloadApplies for a call whose int literals may convert, reporting the fewest conversions or -1.
func (l *Loader) MethodLiteralOverloadCost(module, className, methodName string, static bool, args []runtime.Value, literals []bool) int {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return -1
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	cost := vm.LiteralOverloadCost(className, methodName, static, args, literals)
	l.releaseModuleVM(pool, vm, nil)
	return cost
}

func (l *Loader) MethodOverloadSignatures(module, className, methodName string, static bool) []string {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	keys := vm.OverloadSignatures(className, methodName, static)
	l.releaseModuleVM(pool, vm, nil)
	return keys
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

// CallModuleStaticMethodAs is CallModuleStaticMethodByName run for caller, so the call carries its literal and receiver-label handoffs.
func (l *Loader) CallModuleStaticMethodAs(module, className, methodName string, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, bool, error) {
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
				vm, pool := l.moduleVM(module, chunk, caller)
				vm.AdoptLiteralArgs(caller)
				var result runtime.Value
				var err error
				if len(names) > 0 {
					result, err = vm.CallStaticMethodNamed(int64(i), methodName, args, names)
				} else {
					result, err = vm.CallStaticMethodFast(int64(i), methodName, args)
				}
				l.adoptDestructibles(pool, vm, caller)
				l.releaseModuleVM(pool, vm, err)
				return caller.OwnBridgedValue(result), true, err
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.CallModuleStaticMethodAs(ci.ParentName[:dot], ci.ParentName[dot+1:], methodName, args, names, caller)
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
	methods, _ := l.UnimplementedAbstractMethodsSettled(module, className)
	return methods
}

// UnimplementedAbstractMethodsSettled also reports whether every ancestor module was loaded, so the answer can no longer change.
func (l *Loader) UnimplementedAbstractMethodsSettled(module, className string) (map[string]string, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return nil, false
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
			settled := true
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				var inherited map[string]string
				inherited, settled = l.UnimplementedAbstractMethodsSettled(ci.ParentName[:dot], ci.ParentName[dot+1:])
				for method, owner := range inherited {
					if !overridden[method] {
						if _, seen := abstractDecl[method]; !seen {
							abstractDecl[method] = owner
						}
					}
				}
			}
			return abstractDecl, settled
		}
	}
	return nil, false
}

func (l *Loader) ModuleMethodParamNames(module string, className string, methodName string) ([]string, error) {
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script class %s referenced without a main chunk", className)
		}
		chunk = &l.mainChunk
	} else {
		c, ok := l.chunkValue(module)
		if !ok {
			return nil, fmt.Errorf("module %s is not loaded", module)
		}
		chunk = c
	}
	return chunk.MethodParamNames(className, methodName)
}

func (l *Loader) ModuleOwnMethodInfos(module string, className string, methodName string) ([]bytecode.FunctionInfo, error) {
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script class %s referenced without a main chunk", className)
		}
		return l.mainChunk.OwnMethodInfos(className, methodName), nil
	}
	chunk, ok := l.chunkValue(module)
	if !ok {
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	return chunk.OwnMethodInfos(className, methodName), nil
}

func (l *Loader) ModuleConstructorParamNames(module string, className string) ([]string, error) {
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script class %s referenced without a main chunk", className)
		}
		chunk = &l.mainChunk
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
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script function referenced without a main chunk")
		}
		chunk = &l.mainChunk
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
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script function referenced without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	ordered, err := vm.OrderNamedArgs(index, paramOffset, args, names)
	l.releaseModuleVM(pool, vm, err)
	return ordered, err
}

func (l *Loader) DecoratedLocation(module string, line, column int64, caller *bytecode.VM) (string, int64, int64, bool) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return "", 0, 0, false
	}
	vm, pool := l.moduleVM(module, chunk, caller)
	m, ln, col, found := vm.DecoratedLocation(line, column)
	l.releaseModuleVM(pool, vm, nil)
	return m, ln, col, found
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
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		// Main-chunk classes carry Module="" (e.g. a user class passed to streams.copy).
		if module == "" {
			return nil, fmt.Errorf("entry-script instance method %s.%s called without a main chunk", className, methodName)
		}
		// A native module has no chunk, so its unresolved method is unknown (matching the evaluator).
		if native.IsNativeModule(module) {
			return nil, &runtime.MethodNotFoundError{Class: className, Method: methodName}
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	scope := scopeOf(caller)
	if scope == nil {
		scope = scopeOf(invoker)
	}
	vm, pool := l.hostedModuleVMIn(host, module, chunk, caller, scope)
	vm.AdoptLiteralArgs(caller)
	if invoker != nil && pool != nil {
		vm.SetProfileParent(invoker)
		vm.SetTraceCaller(invoker)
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
	return caller.OwnBridgedValue(result), err
}

// CallModuleMethodNamed dispatches a cross-module instance method with named-argument metadata, binding names in the home chunk so declared defaults engage (including for an omitted middle parameter).
func (l *Loader) CallModuleMethodNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *bytecode.VM) (runtime.Value, error) {
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return nil, fmt.Errorf("entry-script instance method %s.%s called without a main chunk", className, methodName)
		}
		chunk = &l.mainChunk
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
	return caller.OwnBridgedValue(result), err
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
		_, err := vm.CallDestructor(di, instance, false)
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
	if l.hasMainChunk {
		appendChunkClasses("", l.mainChunk)
	}
	l.loadOrderMu.Lock()
	order := append([]string(nil), l.loadOrder...)
	l.loadOrderMu.Unlock()
	for _, module := range order {
		if v, ok := l.records.Load(module); ok {
			appendChunkClasses(module, v.(*moduleRecord).chunk)
		}
	}
	return out
}

func (l *Loader) LookupModuleInterface(module, name string) (bytecode.InterfaceInfo, bool) {
	var chunk *bytecode.Chunk
	if module == "" {
		if !l.hasMainChunk {
			return bytecode.InterfaceInfo{}, false
		}
		chunk = &l.mainChunk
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

// FindFunctionByName finds a loaded module's exported function by name; the alphabetically first module wins, as for classes.
func (l *Loader) FindFunctionByName(name string) (runtime.Value, bool) {
	for _, canonical := range l.moduleNamesSorted() {
		v, ok := l.records.Load(canonical)
		if !ok {
			continue
		}
		module := v.(*moduleRecord).module
		if module == nil {
			continue
		}
		if value, has := module.Exports[name]; has {
			switch fn := value.(type) {
			case runtime.Function, runtime.OverloadedFunction, runtime.BytecodeFunction, runtime.DecoratorTarget:
				return fn, true
			}
		}
	}
	return nil, false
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

// FindInterfaceByName finds an interface by exact name in the entry chunk, then in loaded modules alphabetically, as FindClassByName does.
func (l *Loader) FindInterfaceByName(name string) (string, bytecode.InterfaceInfo, bool) {
	find := func(chunk *bytecode.Chunk) (bytecode.InterfaceInfo, bool) {
		for _, iface := range chunk.Interfaces {
			if iface.Name == name {
				return iface, true
			}
		}
		return bytecode.InterfaceInfo{}, false
	}
	if l.hasMainChunk {
		if info, ok := find(&l.mainChunk); ok {
			return "", info, true
		}
	}
	for _, module := range l.moduleNamesSorted() {
		v, ok := l.records.Load(module)
		if !ok {
			continue
		}
		if info, ok := find(&v.(*moduleRecord).chunk); ok {
			return module, info, true
		}
	}
	return "", bytecode.InterfaceInfo{}, false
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
	return classFromChunk(*chunk, module, className, strings.ToLower(className))
}

// ModuleVariable reads a module global's current value: from a VM running the module on caller's chain, else the persisted globals.
func (l *Loader) ModuleVariable(module string, slot int64, caller *bytecode.VM) (runtime.Value, bool) {
	if owner := l.globalsOwner(module, caller); owner != nil {
		return owner.GlobalValue(slot)
	}
	rec, ok := l.recordFor(module)
	if !ok {
		return nil, false
	}
	rec.globalsMu.RLock()
	defer rec.globalsMu.RUnlock()
	if slot < 0 || int(slot) >= len(rec.globalsVM) {
		return nil, false
	}
	return bytecode.GlobalSlotValue(rec.globalsVM[slot])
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

// DeferModuleGlobals copies a loaded module's live variables, each through via on first use.
func (l *Loader) DeferModuleGlobals(module string, via runtime.LazyCopier) ([]runtime.VMValue, bool) {
	if l.isEntry(module) {
		return l.mainVM.DeferGlobals(via), true
	}
	rec, ok := l.recordFor(module)
	if !ok {
		return nil, false
	}
	rec.globalsMu.RLock()
	defer rec.globalsMu.RUnlock()
	return runtime.DeferVMValues(rec.globalsVM, via), true
}

func (l *Loader) RefreshModuleGlobals(vm *bytecode.VM) {
	module := vm.ModuleName()
	if l.isEntry(module) {
		vm.RefreshGlobalsFrom(l.mainVM)
		return
	}
	if rec, ok := l.recordFor(module); ok {
		rec.globalsMu.RLock()
		vm.RefreshGlobalsVM(rec.globalsVM, rec.globalsStamp.Load())
		rec.globalsMu.RUnlock()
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
