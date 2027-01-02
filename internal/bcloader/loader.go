// Package bcloader is the production bytecode module loader, importing neither evaluator nor check (those two couplings are injected via Options).
package bcloader

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/analysis"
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
	// Compile turns module source into a chunk (production owns .gbc cache + cross-module analysis; harness is no-cache); modulePaths are the folders the module's imports search, its own first.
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
	// number is the module's bytecode.ModuleNumber.
	number uint32
	// module is replaced when the program first runs the body of a provisional module.
	module atomic.Pointer[runtime.Module]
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
	// failed marks what a load that threw left behind; the module is not importable.
	failed bool
	path   string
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
	lifetime *runtime.Lifetime
	stdout   io.Writer
	// basePaths are the entry file's search paths, its own folder first.
	basePaths []string
	// program holds the files this run's imports chose; importing is the module whose top level is running, set under loadLock.
	program   *modules.Program
	importing modules.Importer
	stateful  bytecode.StatefulNativeCaller
	opts      Options

	// records holds one *moduleRecord per canonical module; reads are lock-free, loads serialize on loadLock.
	records sync.Map
	// bodyChunks holds the chunk of each module whose top level is running, so calls back into it during its own import resolve.
	bodyChunks sync.Map
	// failed holds one *moduleRecord per module whose load threw, so objects it made keep their methods, destructors and module state.
	failed sync.Map
	// loadOrder lists source modules as they start loading, for reflect.classes().
	loadOrderMu sync.Mutex
	loadOrder   []string
	// sortedModules caches the record keys in order for bare-name class lookup; modulesGen invalidates it.
	sortedModules atomic.Pointer[sortedModuleNames]
	modulesGen    atomic.Uint64
	// runtimeClasses caches the built *runtime.Class per "module.Class" so a cross-module parent chain is materialised once (immutable).
	runtimeClasses sync.Map
	mainVM         *bytecode.VM
	sharing        bytecode.VarSharing
	// bodies lists the VMs running a module's top level for the program, whose variables no record holds yet.
	bodiesMu sync.Mutex
	bodies   []*bytecode.VM
	// loadLock serializes cross-goroutine loads (so the importing module and cycle set stay safe) while allowing nested same-goroutine loads.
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
	l := &Loader{
		stdout:   stdout,
		stateful: stateful,
		opts:     opts,
		loadLock: newReentrantMutex(),
		loading:  map[string]bool{},
		lifetime: runtime.NewProgramLifetime(),
	}
	l.SetEntry(modules.EntryImporter("", "", modulePaths))
	return l
}

// SetEntry names the program's entry file and the folders its imports search.
func (l *Loader) SetEntry(entry modules.Importer) {
	l.basePaths = entry.Paths
	l.importing = entry
	l.program = modules.NewProgram(entry)
}

// recordFor returns the code and state of module: as loaded, or as a load that threw left it.
func (l *Loader) recordFor(module string) (*moduleRecord, bool) {
	if v, ok := l.records.Load(module); ok {
		return v.(*moduleRecord), true
	}
	if v, ok := l.failed.Load(module); ok {
		return v.(*moduleRecord), true
	}
	return nil, false
}

// loadedRecord returns module's record once an import of it has succeeded.
func (l *Loader) loadedRecord(module string) (*moduleRecord, bool) {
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
// SourceTypeAliasLookup resolves alias references written in program by reading the imported modules' sources; paths are the folders its imports search, its own first.
func SourceTypeAliasLookup(program *ast.Program, canonical string, paths []string) typealias.Lookup {
	return SourceTypeAliasLookupRecording(program, canonical, paths, nil)
}

// ChunkTypeAliasLookup is SourceTypeAliasLookup for a program compiled to chunk, whose recorded analysis already says which files its imports chose.
func ChunkTypeAliasLookup(chunk bytecode.Chunk, program *ast.Program, canonical string, paths []string) typealias.Lookup {
	if len(chunk.AnalysisDeps) == 0 {
		return SourceTypeAliasLookup(program, canonical, paths)
	}
	return aliasLookup(program, canonical, modules.Importer{Paths: paths}.Resolver().Choosing(program, ChosenFiles(chunk.AnalysisDeps)), nil)
}

// SourceTypeAliasLookupRecording is SourceTypeAliasLookup that reports each module it consults to record.
func SourceTypeAliasLookupRecording(program *ast.Program, canonical string, paths []string, record typealias.SourceRecorder) typealias.Lookup {
	return aliasLookup(program, canonical, modules.Importer{Paths: paths}.Resolver().FollowingFiles(program), record)
}

func aliasLookup(program *ast.Program, canonical string, resolver *modules.Resolver, record typealias.SourceRecorder) typealias.Lookup {
	return analysis.TypeLookup(program, analysis.Modules{Canonical: canonical, Resolve: found(resolver.Resolve), Aliases: typealias.NewFileLookup(found(resolver.Chosen), true, record).Target, Record: record})
}

func found(resolve func(string) (string, error)) func(string) (string, bool) {
	return func(module string) (string, bool) {
		path, err := resolve(module)
		return path, err == nil
	}
}

// ChosenFiles maps each module that deps records to the file its importer chose, nearest importer first.
func ChosenFiles(deps []bytecode.AnalysisDep) map[string]string {
	chosen := make(map[string]string, len(deps))
	for _, dep := range deps {
		if _, ok := chosen[dep.Module]; !ok {
			chosen[dep.Module] = dep.Path
		}
	}
	return chosen
}

// AliasSourcesFresh reports whether every module a cached chunk consulted for aliases still resolves to the same unchanged file, once AnalysisDepsFresh has confirmed the files its imports chose.
func AliasSourcesFresh(chunk bytecode.Chunk, paths []string) bool {
	resolver := modules.Importer{Paths: paths}.SnapshotResolver()
	chosen := ChosenFiles(chunk.AnalysisDeps)
	for _, src := range chunk.AliasSources {
		path, ok := chosen[src.Module]
		if !ok || src.Path == "" {
			var err error
			path, err = resolver.Resolve(src.Module)
			ok = err == nil
		}
		if src.Path == "" {
			if ok {
				return false
			}
			continue
		}
		if !ok || path != src.Path {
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
func (l *Loader) moduleChunk(canonical, path string, source []byte, paths []string) (bytecode.Chunk, map[string]string, error) {
	if l.opts.Cached != nil {
		if chunk, ok := l.opts.Cached(canonical, path, source, paths); ok {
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
	chunk, err := l.opts.Compile(canonical, path, source, program, paths)
	if err != nil {
		return bytecode.Chunk{}, nil, fmt.Errorf("module %s: %w", canonical, err)
	}
	if chunk.ClassAliasesResolved {
		return chunk, chunk.ExportedTypeAliases, nil
	}
	bytecode.ResolveClassTypeAliases(&chunk, ChunkTypeAliasLookup(chunk, program, canonical, paths))
	return chunk, typealias.ExportedFromProgram(program, canonical), nil
}

// ModuleTypeAlias returns an already-loaded module's exported type alias target.
func (l *Loader) ModuleTypeAlias(module, name string) (string, bool) {
	rec, ok := l.recordFor(module)
	if !ok || rec.module.Load() == nil {
		return "", false
	}
	target, ok := rec.module.Load().TypeAliases[name]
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
	l.lifetime = vm.Lifetime()
}

// SetStateful injects the stateful native caller after construction.
func (l *Loader) SetStateful(s bytecode.StatefulNativeCaller) { l.stateful = s }

// SetModulePaths replaces the module search paths used to resolve imports.
func (l *Loader) SetModulePaths(paths []string) {
	entry := l.program.Entry()
	entry.Paths = append([]string(nil), paths...)
	l.SetEntry(entry)
}

func (l *Loader) lookupBuiltin(canonical, alias string) *runtime.Module {
	if l.opts.LookupBuiltin == nil {
		return nil
	}
	return l.opts.LookupBuiltin(canonical, alias)
}

func (l *Loader) LoadModule(canonical string, alias string) (*runtime.Module, error) {
	if rec, ok := l.loadedRecord(canonical); ok {
		return rec.module.Load(), nil
	}
	// Serialize cross-goroutine loads (keeps the importing module + cycle set safe); nested same-goroutine loads re-enter.
	l.loadLock.Lock()
	defer l.loadLock.Unlock()
	return l.loadIn(l.importing, canonical, alias, nil)
}

// LoadModuleHeld is LoadModule for an import made by a module body this goroutine is loading, so the lock is already ours.
func (l *Loader) LoadModuleHeld(canonical string, alias string) (*runtime.Module, error) {
	if rec, ok := l.loadedRecord(canonical); ok {
		return rec.module.Load(), nil
	}
	l.loadLock.reenter()
	defer l.loadLock.Unlock()
	return l.loadIn(l.importing, canonical, alias, nil)
}

// LoadModuleIn runs an import statement for caller: inside an isolated request a module the program has not loaded is loaded for that request only, and the program's own first import runs the module body again.
func (l *Loader) LoadModuleIn(canonical string, alias string, caller *bytecode.VM, held bool) (*runtime.Module, error) {
	scope := scopeOf(caller)
	if err := l.checkImport(canonical, caller); err != nil {
		return nil, err
	}
	if rec, ok := l.loadedRecord(canonical); ok && !rec.provisional.Load() {
		return rec.module.Load(), nil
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
	rec, ok := l.loadedRecord(canonical)
	if !ok {
		return l.loadIn(l.importerOf(caller), canonical, alias, scope)
	}
	if !rec.provisional.Load() {
		return rec.module.Load(), nil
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
	module, err := l.exportedModule(canonical, alias, vm, rec.chunk, rec.module.Load().TypeAliases)
	if err != nil {
		return nil, err
	}
	if scope != nil {
		scope.AdoptLoaded(canonical, module, vm.GlobalsSnapshotVM())
		return module, nil
	}
	rec.globalsMu.Lock()
	rec.globalsVM = l.recordGlobals(vm, scope)
	rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
	rec.globalsMu.Unlock()
	rec.module.Store(module)
	rec.provisional.Store(false)
	finishModuleBody(vm, rec)
	return module, nil
}

// ModuleBundled reports whether a loaded module is the stdlib's own source.
func (l *Loader) ModuleBundled(module string) bool { return l.program.Bundled(module) }

// importerOf is the module whose code caller runs, or the entry file.
func (l *Loader) importerOf(caller *bytecode.VM) modules.Importer {
	if caller == nil {
		return l.importing
	}
	return l.program.Importer(caller.ModuleName())
}

// checkImport refuses caller's import of a module already loaded from a file other than the one the import names.
func (l *Loader) checkImport(canonical string, caller *bytecode.VM) error {
	rec, ok := l.loadedRecord(canonical)
	if !ok || rec.path == "" || caller == nil {
		return nil
	}
	return l.program.Check(caller.ModuleName(), canonical)
}

// runModuleBody runs a module's top level and init blocks on a fresh VM, inside scope when given; the VM is returned with the error when the body throws.
func (l *Loader) runModuleBody(canonical, path string, chunk bytecode.Chunk, scope *bytecode.IsolationScope) (*bytecode.VM, error) {
	previous := l.importing
	l.importing = l.program.Importer(canonical)
	vm := bytecode.NewVMWithModuleLoader(chunk, l.stdout, l)
	vm.SetModuleName(canonical)
	vm.SetModulePaths(l.importing.Paths)
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetIsolationScope(scope)
	vm.ShareLifetime(l.lifetimeIn(scope))
	vm.SetHoldsLoadLock(true)
	leave := l.enterBody(vm, scope)
	err := vm.Run()
	leave()
	vm.SetHoldsLoadLock(false)
	l.importing = previous
	if err != nil {
		if thrown := bytecode.ModuleImportError(canonical, path, err); thrown != nil {
			return vm, thrown
		}
		return vm, fmt.Errorf("evaluate module %s: %w", canonical, err)
	}
	return vm, nil
}

// dropFailed forgets an earlier failed load of a module being imported again, with the workers built from it.
func (l *Loader) dropFailed(canonical string) {
	if _, ok := l.failed.LoadAndDelete(canonical); !ok {
		return
	}
	l.vmPoolsMu.Lock()
	defer l.vmPoolsMu.Unlock()
	old := l.vmPools.Load()
	if old == nil || (*old)[canonical] == nil {
		return
	}
	next := maps.Clone(*old)
	delete(next, canonical)
	l.vmPools.Store(&next)
}

// keepFailed publishes what a load that threw left behind, as the evaluator's module environment outlives a failed import.
func (l *Loader) keepFailed(canonical, path string, chunk bytecode.Chunk, vm *bytecode.VM, scope *bytecode.IsolationScope) {
	rec := &moduleRecord{
		number:         bytecode.ModuleNumber(canonical),
		chunk:          chunk,
		globalsVM:      l.recordGlobals(vm, scope),
		decorators:     vm.FunctionDecoratorState().ForProgram(),
		ifaceFallbacks: vm.InterfaceFallbackState(),
		failed:         true,
		path:           path,
	}
	rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
	l.failed.Store(canonical, rec)
	if scope == nil {
		finishModuleBody(vm, rec)
	}
}

// loadIn loads the module that from imports as canonical.
func (l *Loader) loadIn(from modules.Importer, canonical string, alias string, scope *bytecode.IsolationScope) (*runtime.Module, error) {
	if rec, ok := l.loadedRecord(canonical); ok {
		return rec.module.Load(), nil
	}
	path, err := l.program.Resolve(from, canonical)
	if clash := (*modules.ClashError)(nil); errors.As(err, &clash) {
		return nil, err
	}
	if err != nil {
		if module := l.lookupBuiltin(canonical, alias); module != nil {
			return l.adoptBuiltin(canonical, module)
		}
		return nil, err
	}
	if l.loading[path] {
		if module := l.lookupBuiltin(canonical, alias); module != nil {
			return l.adoptBuiltin(canonical, module)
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
	loading := l.program.Loading(from, canonical, path)
	chunk, exportedAliases, err := l.moduleChunk(canonical, path, source, loading.Paths)
	if err != nil {
		return nil, err
	}
	chunk.SetTraceSource(canonical, path)
	l.dropFailed(canonical)
	l.bodyChunks.Store(canonical, &chunk)
	vm, err := l.runModuleBody(canonical, path, chunk, scope)
	if err != nil {
		l.keepFailed(canonical, path, chunk, vm, scope)
		l.bodyChunks.Delete(canonical)
		return nil, err
	}
	l.bodyChunks.Delete(canonical)
	module, err := l.exportedModule(canonical, alias, vm, chunk, exportedAliases)
	if err != nil {
		return nil, err
	}
	rec := &moduleRecord{
		number:         bytecode.ModuleNumber(canonical),
		chunk:          chunk,
		globalsVM:      l.recordGlobals(vm, scope),
		decorators:     vm.FunctionDecoratorState().ForProgram(),
		ifaceFallbacks: vm.InterfaceFallbackState(),
		path:           path,
	}
	rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
	rec.module.Store(module)
	if scope != nil {
		rec.provisional.Store(true)
		scope.AdoptLoaded(canonical, module, vm.GlobalsSnapshotVM())
	}
	l.records.Store(canonical, rec)
	l.modulesGen.Add(1)
	if scope == nil {
		finishModuleBody(vm, rec)
	}

	return module, nil
}

// exportedModule is the module value of a body that ran on vm.
func (l *Loader) exportedModule(canonical, alias string, vm *bytecode.VM, chunk bytecode.Chunk, aliases map[string]string) (*runtime.Module, error) {
	exports, err := vm.Exports()
	if err != nil {
		return nil, fmt.Errorf("export module %s: %w", canonical, err)
	}
	module := &runtime.Module{Name: alias, Canonical: canonical, Exports: exports, TypeAliases: aliases, Vars: bytecode.ModuleVars(chunk)}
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
	l.exportAliasedTypes(canonical, module, vm)
	module.MarkShared()
	return module, nil
}

func (l *Loader) adoptBuiltin(canonical string, module *runtime.Module) (*runtime.Module, error) {
	if err := native.RestrictedImport(canonical); err != nil {
		return nil, err
	}
	l.storeNative(canonical, module)
	l.modulesGen.Add(1)
	return module, nil
}

func (l *Loader) storeNative(canonical string, module *runtime.Module) {
	rec := &moduleRecord{}
	rec.module.Store(module)
	l.records.Store(canonical, rec)
}

// An alias naming a class, interface, enum or native constructor is exported as that value so it can be constructed and imported.
func (l *Loader) exportAliasedTypes(canonical string, module *runtime.Module, vm *bytecode.VM) {
	for name, target := range module.TypeAliases {
		if _, taken := module.Exports[name]; taken || strings.ContainsAny(target, "<>|&?") {
			continue
		}
		dot := strings.LastIndexByte(target, '.')
		if dot <= 0 {
			if class, ok := runtime.BuiltinErrorClass(target); ok {
				module.Exports[name] = class
			}
			continue
		}
		prefix, member := target[:dot], target[dot+1:]
		var value runtime.Value
		var found bool
		if prefix == canonical {
			value, found = module.Exports[member]
		} else if other, err := l.loadIn(l.program.Importer(canonical), prefix, prefix, nil); err == nil && other != nil {
			value, found = other.Exports[member]
		}
		if !found {
			if constructor, ok := vm.NativeConstructor(prefix, member); ok {
				module.Exports[name] = constructor
			}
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
	return l.ownerOrScoped(caller.GlobalsOwnerFor(module), module, scope)
}

// ownerOrScoped is globalsOwnerIn once the call chain's own holder is known.
func (l *Loader) ownerOrScoped(holder *bytecode.VM, module string, scope *bytecode.IsolationScope) *bytecode.VM {
	if holder != nil {
		return holder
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

// chainOf returns caller when its call chain may hold a VM running module, else nil, which holds none; the module's record may be nil.
func (rec *moduleRecord) chainOf(caller *bytecode.VM, module string) *bytecode.VM {
	if rec != nil && caller.MayReach(rec.number) || rec == nil && caller.MayReachModule(module) {
		return caller
	}
	return nil
}

// persistModuleGlobals writes a worker's reassigned module globals back to the module's record; a run that reassigned none takes no lock.
// finishModuleBody hands a loaded module's variables over to rec, with any write a task made since they were copied.
func finishModuleBody(vm *bytecode.VM, rec *moduleRecord) {
	vm.Retire()
	vm.EndActivation()
	persistModuleGlobals(vm, rec)
}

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
	pool, _ := l.poolFor(module)
	return l.hostedModuleVM(pool, module, chunk, caller)
}

// hostedModuleVM is moduleVM for a caller that already resolved pool and chunk via hostChunk; a nil pool marks the borrowed re-entry reuse.
func (l *Loader) hostedModuleVM(pool *vmPool, module string, chunk *bytecode.Chunk, caller *bytecode.VM) (*bytecode.VM, *vmPool) {
	rec := pool.rec.Load()
	if host := rec.chainOf(caller, module).ReentryWorker(module); host != nil {
		return host, nil
	}
	vm := l.checkoutWorker(pool, rec, module, chunk, caller, scopeOf(caller))
	vm.SetTraceCaller(caller)
	return vm, pool
}

// lifetimeIn is the owner of instances made in scope, or by the program when it is nil.
func (l *Loader) lifetimeIn(scope *bytecode.IsolationScope) *runtime.Lifetime {
	if scope != nil {
		return scope.Lifetime()
	}
	return l.lifetime
}

func (l *Loader) checkoutWorker(pool *vmPool, rec *moduleRecord, module string, chunk *bytecode.Chunk, caller *bytecode.VM, scope *bytecode.IsolationScope) *bytecode.VM {
	vm := pool.Get()
	if vm == nil {
		vm = bytecode.NewWorkerVMWithModuleLoader(*chunk, l.stdout, l)
	}
	return l.prepareWorker(vm, rec, module, caller, scope)
}

func (l *Loader) prepareWorker(vm *bytecode.VM, rec *moduleRecord, module string, caller *bytecode.VM, scope *bytecode.IsolationScope) *bytecode.VM {
	vm.SetModuleName(module)
	vm.SetModulePaths(l.basePaths)
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetIsolationScope(scope)
	if caller != nil && caller.IsolationScope() == scope {
		vm.ShareLifetime(caller.Lifetime())
	} else {
		vm.ShareLifetime(l.lifetimeIn(scope))
	}
	if caller != nil {
		if native := caller.StatefulNative(); native != nil {
			vm.SetStatefulNativeCaller(native)
		}
	}
	var decorators bytecode.FunctionDecoratorState
	holder, callers := rec.chainOf(caller, module).ModuleHolder(module)
	if owner := l.ownerOrScoped(holder, module, scope); owner != nil && owner != vm {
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
	if callers != nil {
		vm.SetPersistGlobals(true)
		vm.JoinCallers(callers)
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
	if pool == nil { // borrowed reuse; the owner release persists + recycles.
		vm.SetTraceCaller(nil)
		vm.DecReentryDepth()
		return
	}
	if l.finishWorker(pool, vm, err) {
		pool.Put(vm)
	}
}

// finishWorker ends vm's work for its caller and reports whether it can work for another.
func (l *Loader) finishWorker(pool *vmPool, vm *bytecode.VM, err error) bool {
	vm.SetTraceCaller(nil)
	vm.Retire()
	vm.EndActivation()
	// Persist module-global writes even when the call threw: the evaluator mutates its live environment immediately, so a write before a throw must survive (the dirty slots already hold only the pre-throw writes).
	if vm.HasGlobalsOwner() {
		vm.MergeGlobalsToOwner()
	} else if vm.HasDirtyGlobals() && vm.MergeIntoCallers() {
		// The calls that led here keep the module's variables.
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
		return true
	}
	vm.EndActivation()
	vm.SetReentryActive(false)
	vm.SetReentryHost(nil)
	vm.SetProfileParent(nil)
	return false
}

// workerLease is the loader side of a worker leased to one calling VM: the per-call globals protocol of checkoutWorker and releaseModuleVM.
type workerLease struct {
	loader *Loader
	pool   *vmPool
	rec    *moduleRecord
}

// LeaseModuleWorker checks out a worker for module that caller keeps across calls; only a loaded, non-entry module with no VM for it on caller's chain qualifies.
func (l *Loader) LeaseModuleWorker(module string, caller *bytecode.VM) (*bytecode.VM, bytecode.ModuleLeaseHost, bool) {
	if module == "" || caller == nil || (l.mainVM != nil && l.mainVM.ModuleName() == module) || caller.IsolationScope() != nil || caller.OnCallChain(module) {
		return nil, nil, false
	}
	pool, rec := l.poolFor(module)
	if rec == nil || rec.failed || len(rec.chunk.Functions) == 0 {
		return nil, nil, false
	}
	vm := l.checkoutWorker(pool, rec, module, &rec.chunk, caller, nil)
	l.idleLease(vm)
	return vm, &workerLease{loader: l, pool: pool, rec: rec}, true
}

func (l *Loader) idleLease(vm *bytecode.VM) {
	vm.SetStatefulNativeCaller(l.stateful)
	vm.SetReentryActive(false)
	vm.SetReentryHost(nil)
	vm.SetProfileParent(nil)
	vm.ClearForwardThis()
}

func (w *workerLease) KeepLease(worker *bytecode.VM) bool {
	return w.loader.finishWorker(w.pool, worker, nil)
}

func (w *workerLease) RenewLease(worker, caller *bytecode.VM) bool {
	module := worker.ModuleName()
	if caller.IsolationScope() != nil || caller.OnCallChain(module) {
		return false
	}
	w.loader.prepareWorker(worker, w.rec, module, caller, nil)
	w.loader.idleLease(worker)
	return true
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
	return l.CallModuleHandlerIsolatedScoped(fn, module, args, caller, nil)
}

// CallModuleHandlerIsolatedScoped is CallModuleHandlerIsolated for the server entry native is the scope of, which ends the run's lifetime.
func (l *Loader) CallModuleHandlerIsolatedScoped(fn runtime.Value, module string, args []runtime.Value, caller *bytecode.VM, native bytecode.StatefulNativeCaller) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(module)
	if !ok {
		if module == "" {
			return nil, fmt.Errorf("entry-script handler invoked without a main chunk")
		}
		return nil, fmt.Errorf("module %s is not loaded", module)
	}
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	if native != nil && pool != nil {
		vm.SetStatefulNativeCaller(native)
	}
	result, err := vm.CallIsolatedHandlerScoped(fn, args, native)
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
	l.releaseModuleVM(pool, vm, err)
	return result, err
}

func (l *Loader) RunModuleTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string, caller *bytecode.VM) (*native.TestRun, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("test.run %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, caller)
	result, err := vm.RunTestClassAt(caller, class.Index, tagFilter, methodFilter, nameFilter)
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
	vm.AdoptLiteralArgs(caller)
	result, err := vm.ConstructClassFastNamed(class.Index, args, names, typeArgs)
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
func (l *Loader) DeserializeModuleClass(class runtime.BytecodeClass, value runtime.Value, typeArgs []string, budget *runtime.ExponentBudget, caller *bytecode.VM) (runtime.Value, error) {
	host, chunk, ok := l.hostChunk(class.Module)
	if !ok {
		if class.Module == "" {
			return nil, fmt.Errorf("deserialize %s: main chunk is not registered", class.Name)
		}
		return nil, fmt.Errorf("module %s is not loaded", class.Module)
	}
	vm, pool := l.hostedModuleVM(host, class.Module, chunk, caller)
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
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) nativeClassFor(module, name string) (*runtime.Class, bool) {
	if !native.IsNativeModule(module) {
		return nil, false
	}
	var value *runtime.Module
	if record, ok := l.loadedRecord(module); ok {
		value = record.module.Load()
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
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 && methodName != className {
		result, err = vm.CallMethodTypedAs(className, instance, methodName, args, nil, types)
	} else {
		result, err = vm.CallMethodAs(className, instance, methodName, args)
	}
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
	vm.AdoptLiteralArgs(caller)
	result, err := vm.CallOverloadedSpread(indices, name, args, names, fromSpread)
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

func (l *Loader) CallParentInModuleNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, fromSpread []bool, caller *bytecode.VM) (runtime.Value, error) {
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
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 && methodName != className && !slices.Contains(fromSpread, true) {
		result, err = vm.CallMethodTypedAs(className, instance, methodName, args, names, types)
	} else {
		result, err = vm.CallMethodAsNamed(className, instance, methodName, args, names, fromSpread)
	}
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
			if len(chunk.Classes[i].ConstructorIndices) == 0 {
				return nil
			}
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

// WithModuleVM runs a read-only query on a VM of module's chunk.
func (l *Loader) WithModuleVM(module string, run func(*bytecode.VM)) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	run(vm)
	l.releaseModuleVM(pool, vm, nil)
}

// NamedOverloadApplies is MethodOverloadApplies for a call with named arguments.
func (l *Loader) NamedOverloadApplies(module, className, methodName string, static bool, args []runtime.Value, names []string, fromSpread []bool, widen bool) bool {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return false
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	applies := vm.NamedOverloadApplies(className, methodName, static, args, names, fromSpread, widen)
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

// VisitMethodOverloads visits the distinct overloads of a method of a class in module.
func (l *Loader) VisitMethodOverloads(module, className, methodName string, static bool, visit func(key string, info *bytecode.FunctionInfo)) {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return
	}
	vm, pool := l.moduleVM(module, chunk, nil)
	vm.VisitOverloads(className, methodName, static, visit)
	l.releaseModuleVM(pool, vm, nil)
}

func (l *Loader) CallModuleStaticMethodByName(module, className, methodName string, args []runtime.Value, caller *bytecode.VM) (runtime.Value, bool, error) {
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
				result, err := vm.CallStaticMethodFast(int64(i), methodName, args)
				l.releaseModuleVM(pool, vm, err)
				return result, true, err
			}
			if ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(chunk.Classes) {
				ci = chunk.Classes[ci.ParentIndex]
				continue
			}
			if dot := strings.LastIndex(ci.ParentName, "."); dot >= 0 {
				return l.CallModuleStaticMethodByName(ci.ParentName[:dot], ci.ParentName[dot+1:], methodName, args, caller)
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
				if types := caller.CallTypeArguments(); len(types) > 0 {
					result, err = vm.CallStaticMethodTyped(int64(i), methodName, args, names, types)
				} else if len(names) > 0 {
					result, err = vm.CallStaticMethodNamed(int64(i), methodName, args, names)
				} else {
					result, err = vm.CallStaticMethodFast(int64(i), methodName, args)
				}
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
	vm, pool := l.hostedModuleVM(host, module, chunk, caller)
	vm.AdoptLiteralArgs(caller)
	var result runtime.Value
	var err error
	if types := caller.CallTypeArguments(); len(types) > 0 {
		result, err = vm.CallMethodTyped(instance, methodName, args, nil, types)
	} else {
		result, err = vm.CallMethodFast(instance, methodName, args)
	}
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
	l.releaseModuleVM(pool, vm, err)
	return caller.OwnBridgedValue(result), err
}

// CallModuleDestructors runs instance's destructors from module's class className upwards on a home worker.
func (l *Loader) CallModuleDestructors(module string, className string, instance *runtime.Instance, caller *bytecode.VM) runtime.DestructorFailures {
	chunk, ok := l.chunkFor(module)
	if !ok {
		return runtime.DestructorFailures{{Class: className, Err: fmt.Errorf("module %s is not loaded", module)}}
	}
	for i := range chunk.Classes {
		if !strings.EqualFold(chunk.Classes[i].Name, className) {
			continue
		}
		vm, pool := l.moduleVM(module, chunk, caller)
		failures := vm.RunDestructors(&chunk.Classes[i], instance, 0)
		var err error
		if len(failures) > 0 {
			err = failures[0].Err
		}
		l.releaseModuleVM(pool, vm, err)
		return failures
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
		module := v.(*moduleRecord).module.Load()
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

// ModuleVariable reads a module global's current value: from a VM running the module on caller's chain or among the calls that led to its task, else the persisted globals.
func (l *Loader) ModuleVariable(module string, slot int64, caller *bytecode.VM) (runtime.Value, bool) {
	rec, ok := l.recordFor(module)
	holder, callers := rec.chainOf(caller, module).ModuleHolder(module)
	if callers != nil {
		if value, ok := bytecode.CallerVariable(callers, slot); ok {
			return value, true
		}
	}
	if owner := l.ownerOrScoped(holder, module, scopeOf(caller)); owner != nil {
		return owner.GlobalValue(slot)
	}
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
