package bytecode

import (
	"sync"

	"geblang/internal/runtime"
)

// IsolationScope is one isolated request's private copy of module state: each module's globals and class statics are copied from the program on first access and dropped when the request ends.
type IsolationScope struct {
	mu         sync.Mutex
	cloner     *runtime.IsolatedCloner
	root       *VM
	rootModule string
	rootShared bool
	owners     map[string]*VM
	statics    map[*chunkSharedMeta]map[int64]runtime.Value
	decorated  map[decorationKey]runtime.Value
	loaded     map[string]*runtime.Module
	lifetime   *runtime.Lifetime
	// globalUse is set once sharing is on, for modules copied later.
	sharing   VarSharing
	globalUse func(module string) *GlobalUse
}

func newIsolationScope(program *runtime.Lifetime) *IsolationScope {
	scope := &IsolationScope{cloner: runtime.NewIsolatedCloner(), lifetime: program.ForEntry()}
	scope.cloner.DeferExports(scope)
	return scope
}

func (s *IsolationScope) Lifetime() *runtime.Lifetime { return s.lifetime }

// CopyLazy copies one program value into the request.
func (s *IsolationScope) CopyLazy(value runtime.Value) runtime.Value {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloner.CloneValue(value)
}

func (s *IsolationScope) setRoot(vm *VM) {
	s.mu.Lock()
	s.root, s.rootModule = vm, vm.moduleName
	s.mu.Unlock()
}

// end detaches the request's own VM; reports whether anything else adopted its globals, so it must not be pooled.
func (s *IsolationScope) end() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.root = nil
	return s.rootShared
}

// GlobalsSource hands the program's globals for a module to copy, under whatever lock guards them; false when the module has none.
type GlobalsSource func(copy func(globals []runtime.VMValue)) bool

// Owner returns the VM holding this request's copy of module's globals, taking program globals from source on first access; nil when source has none.
func (s *IsolationScope) Owner(module string, source GlobalsSource) *VM {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root != nil && module == s.rootModule {
		s.rootShared = true
		return s.root
	}
	if owner := s.owners[module]; owner != nil {
		return owner
	}
	var globals []runtime.VMValue
	if !source(func(program []runtime.VMValue) { globals = runtime.DeferVMValues(usedGlobals(program), s) }) {
		return nil
	}
	return s.addOwnerLocked(module, globals)
}

// AdoptLoaded records module as loaded inside this request, with globals as the request's copy.
func (s *IsolationScope) AdoptLoaded(canonical string, module *runtime.Module, globals []runtime.VMValue) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded == nil {
		s.loaded = map[string]*runtime.Module{}
	}
	s.loaded[canonical] = module
	s.addOwnerLocked(canonical, globals)
}

// Loaded returns a module this request loaded itself.
func (s *IsolationScope) Loaded(canonical string) (*runtime.Module, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	module, ok := s.loaded[canonical]
	return module, ok
}

// ownModule is the request's copy of an imported module; one this request loaded is already its own.
func (s *IsolationScope) ownModule(canonical string, module *runtime.Module) *runtime.Module {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loaded[canonical] == module {
		return module
	}
	return s.cloner.CloneValue(module).(*runtime.Module)
}

func (s *IsolationScope) addOwnerLocked(module string, globals []runtime.VMValue) *VM {
	owner := &VM{moduleName: module, moduleID: ModuleNumber(module), globals: globals, isolatedGlobals: true, requestCopy: true}
	if s.globalUse != nil {
		if use := s.globalUse(module); use != nil {
			owner.globals = NewModuleCells(use).Install(owner.globals)
		}
	}
	owner.curGlobals = owner.globals
	owner.signatureFits = owner.signatureCheck
	owner.bridgeActive.Store(true)
	if s.owners == nil {
		s.owners = map[string]*VM{}
	}
	s.owners[module] = owner
	return owner
}

func (s *IsolationScope) owns(vm *VM) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owners[vm.moduleName] == vm || s.root == vm
}

// shareVars also covers the copies the request makes from now on.
func (s *IsolationScope) shareVars(shared SharedModules, sharer varSharer) {
	if sharer == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.globalUse = sharer.ModuleGlobalUse
	for module, owner := range s.owners {
		if use := sharer.ModuleGlobalUse(module); use != nil {
			owner.ShareVars(shared.For(use))
		}
	}
	if s.root != nil {
		s.root.ShareVars(shared.For(s.root.GlobalUse()))
	}
}

// staticValue reads a class static from the request's copy, made on first access.
func (s *IsolationScope) staticValue(meta *chunkSharedMeta, constIdx int64, program func() runtime.Value) runtime.Value {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.statics[meta][constIdx]; ok {
		return v
	}
	v := s.cloner.CloneValue(program())
	s.setStaticLocked(meta, constIdx, v)
	return v
}

func (s *IsolationScope) writeStatic(meta *chunkSharedMeta, constIdx int64, value runtime.Value) {
	s.mu.Lock()
	s.setStaticLocked(meta, constIdx, value)
	s.mu.Unlock()
}

func (s *IsolationScope) setStaticLocked(meta *chunkSharedMeta, constIdx int64, value runtime.Value) {
	if s.statics == nil {
		s.statics = map[*chunkSharedMeta]map[int64]runtime.Value{}
	}
	slots := s.statics[meta]
	if slots == nil {
		slots = map[int64]runtime.Value{}
		s.statics[meta] = slots
	}
	slots[constIdx] = value
}

// usedGlobals drops the unset tail of a globals slice; an unset slot reads the same whether present or not.
func usedGlobals(globals []runtime.VMValue) []runtime.VMValue {
	n := len(globals)
	for n > 0 && globals[n-1].Kind == runtime.VMKindUnset {
		n--
	}
	return globals[:n]
}

// IsolationScope returns the isolated request this VM runs inside, or nil.
func (vm *VM) IsolationScope() *IsolationScope { return vm.isolationScope }

// SetIsolationScope places this VM inside an isolated request (nil leaves it running against program state).
func (vm *VM) SetIsolationScope(scope *IsolationScope) { vm.isolationScope = scope }

// StaticValueIn reads a static of this chunk as code running in scope sees it.
func (c Chunk) StaticValueIn(constIdx int64, scope *IsolationScope) runtime.Value {
	if scope == nil || c.sharedMeta == nil {
		return c.StaticValueAt(constIdx)
	}
	return scope.staticValue(c.sharedMeta, constIdx, func() runtime.Value { return c.StaticValueAt(constIdx) })
}

// WriteStaticValueIn stores a static of this chunk for code running in scope.
func (c Chunk) WriteStaticValueIn(constIdx int64, value runtime.Value, scope *IsolationScope) {
	if scope == nil || c.sharedMeta == nil {
		c.WriteStaticValue(constIdx, value)
		return
	}
	scope.writeStatic(c.sharedMeta, constIdx, value)
}

// GlobalsSource lets a request copy this VM's globals under its lock.
func (vm *VM) GlobalsSource(copy func(globals []runtime.VMValue)) bool {
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	copy(vm.globals)
	return true
}

// requestOwnerLoader resolves the VM holding a request's copy of a module's globals.
type requestOwnerLoader interface {
	RequestGlobalsOwner(module string, caller *VM) *VM
}

// requestGlobalsOwner finds the request's copy of this VM's module globals for a call made from host inside scope.
func (vm *VM) requestGlobalsOwner(scope *IsolationScope, host *VM) *VM {
	if resolver, ok := vm.moduleLoader.(requestOwnerLoader); ok && host != nil {
		return resolver.RequestGlobalsOwner(vm.moduleName, host)
	}
	if host != nil {
		if owner := host.GlobalsOwnerFor(vm.moduleName); owner != nil {
			return owner
		}
	}
	return scope.Owner(vm.moduleName, vm.GlobalsSource)
}

type scopedStaticLoader interface {
	StaticValueForModuleClassIn(module, className, name string, scope *IsolationScope) (runtime.Value, bool)
	SetStaticValueForModuleClassIn(module, className, name string, value runtime.Value, scope *IsolationScope) bool
}

func (vm *VM) moduleStaticValue(module, className, name string) (runtime.Value, bool) {
	if scoped, ok := vm.moduleLoader.(scopedStaticLoader); ok && vm.isolationScope != nil {
		return scoped.StaticValueForModuleClassIn(module, className, name, vm.isolationScope)
	}
	return vm.moduleLoader.StaticValueForModuleClass(module, className, name)
}

func (vm *VM) setModuleStaticValue(writer moduleStaticWriter, module, className, name string, value runtime.Value) bool {
	if scoped, ok := vm.moduleLoader.(scopedStaticLoader); ok && vm.isolationScope != nil {
		return scoped.SetStaticValueForModuleClassIn(module, className, name, value, vm.isolationScope)
	}
	return writer.SetStaticValueForModuleClass(module, className, name, value)
}

// scopedImportLoader runs an import statement for a VM, which may be inside an isolated request.
type scopedImportLoader interface {
	LoadModuleIn(canonical string, alias string, caller *VM, held bool) (*runtime.Module, error)
}

// RequestCopy reports whether this VM only holds an isolated request's copy of a module's globals.
func (vm *VM) RequestCopy() bool { return vm.requestCopy }
