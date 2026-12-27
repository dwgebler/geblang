package bytecode

import (
	"slices"
	"sync"
	"sync/atomic"

	"geblang/internal/runtime"
)

// VarSharing records that a program, or one isolated request, has started a task, so its variables are runtime.SharedVar cells.
type VarSharing struct {
	on atomic.Bool
	mu sync.Mutex
}

func (s *VarSharing) On() bool { return s.on.Load() }

// GlobalUse says which global slots of a module are assigned after their declaration.
type GlobalUse struct {
	count      int
	reassigned []bool
}

// assignsGlobal leaves out OpAppendGlobalList, which stores the list the slot already holds.
func assignsGlobal(instruction *Instruction) bool {
	switch instruction.Op {
	case OpDefineGlobal, OpAppendGlobalList:
		return false
	case OpDel:
		return len(instruction.Operands) > 1 && instruction.Operands[1] == 1
	}
	return writesGlobalSlot(instruction.Op)
}

func newGlobalUse(chunk *Chunk) *GlobalUse {
	use := &GlobalUse{count: int(chunk.GlobalCount)}
	use.reassigned = make([]bool, use.count)
	for i := range chunk.Instructions {
		instruction := &chunk.Instructions[i]
		if !assignsGlobal(instruction) || len(instruction.Operands) == 0 {
			continue
		}
		if slot := instruction.Operands[0]; slot >= 0 && slot < int64(use.count) {
			use.reassigned[slot] = true
		}
	}
	return use
}

func (c *Chunk) GlobalUse() *GlobalUse {
	meta := c.sharedMeta
	if meta == nil {
		return newGlobalUse(c)
	}
	meta.globalUseOnce.Do(func() { meta.globalUse = newGlobalUse(c) })
	return meta.globalUse
}

// ModuleCells is one module's shared variables while they are put into every copy of its globals.
type ModuleCells struct {
	use   *GlobalUse
	cells []*runtime.SharedVar
	fresh []runtime.SharedVar
}

func NewModuleCells(use *GlobalUse) *ModuleCells {
	return &ModuleCells{use: use, cells: make([]*runtime.SharedVar, use.count)}
}

// Install takes the values from the first globals given, whose lock the caller holds.
func (m *ModuleCells) Install(globals []runtime.VMValue) []runtime.VMValue {
	if missing := len(m.cells) - len(globals); missing > 0 {
		globals = append(slices.Clip(globals), make([]runtime.VMValue, missing)...)
	}
	if m.fresh == nil {
		m.choose(globals)
	}
	for slot, cell := range m.cells {
		if cell != nil {
			globals[slot] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: cell}
		}
	}
	return globals
}

func (m *ModuleCells) choose(globals []runtime.VMValue) {
	needed := 0
	for slot := range m.cells {
		if m.cells[slot] = sharedVarIn(globals[slot]); m.cells[slot] == nil && m.shares(slot, globals[slot]) {
			needed++
		}
	}
	m.fresh = runtime.NewSharedVars(needed)
	for slot := range m.cells {
		if m.cells[slot] != nil || !m.shares(slot, globals[slot]) {
			continue
		}
		needed--
		cell := &m.fresh[needed]
		cell.Init(undeferredGlobal(globals[slot]), !m.use.reassigned[slot])
		m.cells[slot] = cell
	}
}

func (m *ModuleCells) shares(slot int, value runtime.VMValue) bool {
	return m.use.reassigned[slot] || value.Kind == runtime.VMKindUnset
}

// undeferredGlobal materialises a string accumulator but leaves a request's deferred copy unmade.
func undeferredGlobal(value runtime.VMValue) runtime.VMValue {
	if _, lazy := value.Boxed.(*runtime.LazyCopy); lazy {
		return value
	}
	return detachedGlobal(value)
}

func sharedVarIn(value runtime.VMValue) *runtime.SharedVar {
	if value.Kind != runtime.VMKindBoxed {
		return nil
	}
	shared, _ := value.Boxed.(*runtime.SharedVar)
	return shared
}

// SharedModules is the cells of each module met during one switch-over.
type SharedModules map[*GlobalUse]*ModuleCells

func (m SharedModules) For(use *GlobalUse) *ModuleCells {
	cells := m[use]
	if cells == nil {
		cells = NewModuleCells(use)
		m[use] = cells
	}
	return cells
}

// varSharer is the loader side: it holds the program's module variables between calls.
type varSharer interface {
	VarSharing() *VarSharing
	// ShareProgramVars installs shared in every place the program keeps module variables.
	ShareProgramVars(shared SharedModules)
	// ModuleGlobalUse returns nil for a module that has no code loaded.
	ModuleGlobalUse(module string) *GlobalUse
}

func (vm *VM) varSharing() *VarSharing {
	if vm.isolationScope != nil {
		return &vm.isolationScope.sharing
	}
	if sharer, ok := vm.moduleLoader.(varSharer); ok {
		return sharer.VarSharing()
	}
	return vm.loaderlessSharing
}

// shareModuleVars must run on vm's goroutine, before another goroutine can run the program's code.
func (vm *VM) shareModuleVars() {
	state := vm.varSharing()
	if state != nil {
		if state.on.Load() {
			return
		}
		state.mu.Lock()
		defer state.mu.Unlock()
		if state.on.Load() {
			return
		}
	}
	shared := SharedModules{}
	vm.shareAlong(vm.ownTargets(), shared)
	for _, chain := range vm.outerCallerTargets() {
		vm.shareAlong(chain, shared)
	}
	sharer, _ := vm.moduleLoader.(varSharer)
	switch {
	case vm.isolationScope != nil:
		vm.isolationScope.shareVars(shared, sharer)
	case sharer != nil:
		sharer.ShareProgramVars(shared)
	}
	if state != nil {
		state.on.Store(true)
	}
}

// shareAlong goes from the nearest VM outwards, as that one has the newest values.
func (vm *VM) shareAlong(chain *targetChain, shared SharedModules) {
	walk := targetWalk{at: chain}
	for target := walk.next(); target != nil; target = walk.next() {
		holder := target.call.vm.Load()
		if holder == nil || holder.globals == nil || !holder.sharesVarsWith(vm) {
			continue
		}
		use := holder.globalUse(vm)
		if use == nil {
			continue
		}
		holder.ShareVars(shared.For(use))
	}
}

// sharesVarsWith keeps the variables of the program and of each request apart.
func (holder *VM) sharesVarsWith(vm *VM) bool {
	if vm.isolationScope == nil {
		return holder.isolationScope == nil && !holder.requestCopy
	}
	return holder.isolationScope == vm.isolationScope || vm.isolationScope.owns(holder)
}

func (holder *VM) globalUse(vm *VM) *GlobalUse {
	if !holder.requestCopy {
		return holder.chunk.GlobalUse()
	}
	if sharer, ok := vm.moduleLoader.(varSharer); ok {
		return sharer.ModuleGlobalUse(holder.moduleName)
	}
	return nil
}

func (vm *VM) ShareVars(cells *ModuleCells) {
	vm.globalsMu.Lock()
	vm.globals = cells.Install(vm.globals)
	vm.curGlobals = vm.globals
	vm.globalsStamp = 0
	vm.globalsMu.Unlock()
}

// ShareNewModuleVars is for a module body that starts after its program or request began to share variables.
func (vm *VM) ShareNewModuleVars() {
	if state := vm.varSharing(); state != nil && state.On() {
		vm.ShareVars(NewModuleCells(vm.chunk.GlobalUse()))
	}
}

// readShared also puts a variable that can no longer change back into vm's own slot, for the fast paths.
func (vm *VM) readShared(slot int64, cell *runtime.SharedVar) (runtime.VMValue, error) {
	value := cell.Load()
	if cell.Once() && value.Kind != runtime.VMKindUnset {
		vm.replaceShared(slot, value)
	}
	switch value.Kind {
	case runtime.VMKindUnset:
		return runtime.VMValueNull, vm.undefinedGlobalError(slot)
	case runtime.VMKindBoxed:
		switch held := value.Boxed.(type) {
		case *runtime.ImportedVar:
			return runtime.VMValueFromValue(vm.importedVarValue(held)), nil
		case *runtime.LazyCopy:
			return cell.Settle(), nil
		case runtime.DeletedVariable:
			return runtime.VMValueNull, undeclaredError(held.Name)
		}
	}
	return value, nil
}

// replaceShared keeps the stamp: the slot reads the same as before.
func (vm *VM) replaceShared(slot int64, value runtime.VMValue) {
	vm.globalsMu.Lock()
	vm.curGlobals[slot] = value
	vm.globalsMu.Unlock()
}

// defineGlobal stores what a global's declaration gives it; a shared one may have been deleted before.
func (vm *VM) defineGlobal(slot int64, value runtime.Value) error {
	if int(slot) >= len(vm.curGlobals) {
		return vm.setGlobal(slot, value)
	}
	cell := sharedVarIn(vm.curGlobals[slot])
	if cell == nil {
		return vm.setGlobal(slot, value)
	}
	declared := runtime.VMValueFromValue(value)
	cell.Define(declared)
	if cell.Once() {
		vm.replaceShared(slot, declared)
	}
	return nil
}

func settledOnce(value runtime.VMValue) runtime.VMValue {
	if cell := sharedVarIn(value); cell != nil && cell.Once() {
		if held := cell.Load(); held.Kind != runtime.VMKindUnset {
			return held
		}
	}
	return value
}

// mergeGlobal writes a finished worker's src into dst; a shared cell already has every assignment.
func mergeGlobal(dst *runtime.VMValue, src runtime.VMValue) {
	cell := sharedVarIn(*dst)
	if cell == nil {
		*dst = detachedGlobal(src)
		return
	}
	if from := sharedVarIn(src); from != cell {
		cell.Define(detachedGlobal(src))
	}
}

func (vm *VM) globalDeclared(slot int64) bool {
	if int(slot) >= len(vm.curGlobals) {
		return false
	}
	value := vm.curGlobals[slot]
	if cell := sharedVarIn(value); cell != nil {
		value = cell.Load()
	}
	return value.Kind != runtime.VMKindUnset
}

func (vm *VM) globalDeleted(slot int64) bool {
	if int(slot) >= len(vm.curGlobals) {
		return false
	}
	return isDeletedGlobal(settledGlobal(vm.curGlobals[slot]))
}

// slotKeepsList reports a slot that may hold another list by now, so an in-place append must not store its own.
func (vm *VM) slotKeepsList(slot int64) bool {
	if slot < 0 || int(slot) >= len(vm.curGlobals) || vm.curGlobals[slot].Kind != runtime.VMKindBoxed {
		return false
	}
	switch held := vm.curGlobals[slot].Boxed.(type) {
	case *runtime.SharedVar, *runtime.ImportedVar:
		return true
	case *runtime.LazyCopy:
		_, imported := held.Settle().(*runtime.ImportedVar)
		return imported
	}
	return false
}

func (vm *VM) GlobalUse() *GlobalUse { return vm.chunk.GlobalUse() }
