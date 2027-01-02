package bytecode

import (
	"unsafe"

	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

type entryOutcome uint8

const (
	entryDeclined entryOutcome = iota // nothing happened
	entryReturned
	entryFailed // with the error in the VM's native state
)

// compiledEntry returns the compiled form of fn, which belongs to this VM's chunk.
func (vm *VM) compiledEntry(fn *FunctionInfo) CompiledEntry {
	meta := vm.chunk.sharedMeta
	if meta == nil || meta.compiled == nil || len(meta.compiled.entries) != len(vm.curMod.Chunk.Functions) {
		return nil
	}
	functions := vm.curMod.Chunk.Functions
	index := (uintptr(unsafe.Pointer(fn)) - uintptr(unsafe.Pointer(unsafe.SliceData(functions)))) / unsafe.Sizeof(*fn)
	if index >= uintptr(len(functions)) || fn != &functions[index] {
		return nil
	}
	return meta.compiled.entries[index]
}

// callCompiled runs fn as a callback that native code called from line, when it has compiled code.
func (vm *VM) callCompiled(fn *FunctionInfo, line int, args []runtime.VMValue) (runtime.VMValue, entryOutcome) {
	entry := vm.compiledEntry(fn)
	if entry == nil || len(args) != len(fn.ParamSlots) || profiling.Active.Load() {
		return runtime.VMValueNull, entryDeclined
	}
	native, site := vm.nativeState(), line
	if site == 0 {
		site = vm.callSiteLine
	}
	mark := vm.mark(true, site)
	vm.hofCallLine = 0
	result, outcome := vm.runEntry(entry, vm.CompiledCallBudget(), args)
	vm.hofCallLine = line
	native.unmark(mark)
	return result, outcome
}

func (vm *VM) runEntry(entry CompiledEntry, budget int, args []runtime.VMValue) (runtime.VMValue, entryOutcome) {
	if budget <= 0 {
		return runtime.VMValueNull, entryDeclined
	}
	native := vm.nativeState()
	result, ok := entry(vm, budget-1, args)
	switch {
	case ok:
		return result, entryReturned
	case native.err != nil:
		return runtime.VMValueNull, entryFailed
	case native.odd:
		return native.takeOdd(), entryReturned
	}
	return runtime.VMValueNull, entryDeclined
}

func (n *nativeState) takeError() error {
	err := n.err
	n.err = nil
	return err
}

// runEntryForCaller runs a function for another VM, outside this VM's own loop.
func (vm *VM) runEntryForCaller(entry CompiledEntry, budget int, args []runtime.VMValue) (runtime.VMValue, entryOutcome) {
	running := vm.inDispatchLoop
	vm.inDispatchLoop = true
	result, outcome := vm.runEntry(entry, budget, args)
	vm.inDispatchLoop = running
	if !running {
		// A VM that declined its first entry has no native state.
		if vm.native != nil && vm.native.family != nil {
			vm.leaveFamily()
		}
		if len(vm.leases) > 0 {
			vm.releaseLeases()
		}
	}
	return result, outcome
}
