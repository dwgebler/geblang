package bcloader

import (
	"slices"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

func (l *Loader) VarSharing() *bytecode.VarSharing { return &l.sharing }

// ShareProgramVars puts shared cells in every place that keeps the program's module variables between calls.
func (l *Loader) ShareProgramVars(shared bytecode.SharedModules) {
	if l.mainVM != nil {
		l.mainVM.ShareVars(shared.For(l.mainVM.GlobalUse()))
	}
	l.bodiesMu.Lock()
	bodies := slices.Clone(l.bodies)
	l.bodiesMu.Unlock()
	for _, vm := range bodies {
		vm.ShareVars(shared.For(vm.GlobalUse()))
	}
	share := func(_, record any) bool {
		rec := record.(*moduleRecord)
		if rec.globalsVM == nil || rec.provisional.Load() {
			return true
		}
		rec.globalsMu.Lock()
		rec.globalsVM = shared.For(rec.chunk.GlobalUse()).Install(rec.globalsVM)
		rec.globalsStamp.Store(bytecode.NewGlobalsStamp())
		rec.globalsMu.Unlock()
		return true
	}
	l.records.Range(share)
	l.failed.Range(share)
}

// ModuleGlobalUse describes how module's code uses its variables; nil when it has none.
func (l *Loader) ModuleGlobalUse(module string) *bytecode.GlobalUse {
	if l.isEntry(module) {
		return l.mainVM.GlobalUse()
	}
	if chunk, ok := l.chunkFor(module); ok {
		return chunk.GlobalUse()
	}
	return nil
}

// recordGlobals copies out of scope before sharing, so a request's variables never reach the program.
func (l *Loader) recordGlobals(vm *bytecode.VM, scope *bytecode.IsolationScope) []runtime.VMValue {
	globals := vm.GlobalsSnapshotVM()
	if scope != nil {
		globals = runtime.CloneVMValues(globals)
	}
	if !l.sharing.On() {
		return globals
	}
	return bytecode.NewModuleCells(vm.GlobalUse()).Install(globals)
}

// enterBody lists vm until the returned function runs, as no record holds its variables yet.
func (l *Loader) enterBody(vm *bytecode.VM, scope *bytecode.IsolationScope) func() {
	vm.ShareNewModuleVars()
	if scope != nil {
		return func() {}
	}
	l.bodiesMu.Lock()
	l.bodies = append(l.bodies, vm)
	l.bodiesMu.Unlock()
	return func() {
		l.bodiesMu.Lock()
		l.bodies = slices.DeleteFunc(l.bodies, func(body *bytecode.VM) bool { return body == vm })
		l.bodiesMu.Unlock()
	}
}
