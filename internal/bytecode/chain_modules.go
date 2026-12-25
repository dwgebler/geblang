package bytecode

import (
	"maps"
	"sync"
	"sync/atomic"
)

// moduleSet is a set of module numbers modulo its size: a module outside it is certainly not on the chain, one inside it has to be looked for.
type moduleSet [8]uint64

func (s *moduleSet) add(id uint32)      { s[id>>6&7] |= 1 << (id & 63) }
func (s *moduleSet) has(id uint32) bool { return s[id>>6&7]&(1<<(id&63)) != 0 }

func (s *moduleSet) join(other *moduleSet) {
	for i := range s {
		s[i] |= other[i]
	}
}

// chainLinks is a VM's place on the call chain. Only the methods in this file write it, so above and root always agree with the links.
type chainLinks struct {
	// reentryHost is the worker that borrowed this one, nil for the first VM of a goroutine.
	reentryHost *VM
	// wrapperHost is the VM suspended while this wrapper VM runs a call for it, or while this generator takes a step for it; nil when the call may be on another goroutine.
	wrapperHost *VM
	// reentrySaved holds what each further entry of this borrowed worker replaced.
	reentrySaved []forwardState
	// callerTargets holds, for a task or generator worker, the calls of other modules its start was nested in.
	callerTargets map[string]*targetChain
	// above holds at least every module a walk from this VM can meet on its own goroutine, its own left out.
	above moduleSet
	// beyond holds, for a generator taking a step, at least every module a walk can meet from its stepper on.
	beyond moduleSet
	// first is the VM the calling goroutine started on; nil when that is this one.
	first *VM
}

// root is the VM the goroutine running vm started on.
func (vm *VM) root() *VM {
	if vm.first != nil {
		return vm.first
	}
	return vm
}

func (vm *VM) joinAbove(host *VM) {
	vm.above.join(&host.above)
	vm.above.add(host.moduleID)
}

// linkBorrowed puts vm on host's call chain as a borrowed worker; a nil host takes it off.
func (vm *VM) linkBorrowed(host *VM) {
	vm.reentryHost, vm.wrapperHost, vm.first = host, nil, nil
	if host == nil {
		return
	}
	vm.first = host.root()
	vm.above = host.above
	vm.above.add(host.moduleID)
	vm.joinCallerTargets()
}

// linkCall puts wrapper vm on the chain of the worker its call re-enters through, if any, and of launcher, suspended on this goroutine for it, if any.
func (vm *VM) linkCall(host, launcher *VM) {
	vm.linkBorrowed(host)
	if vm.wrapperHost = launcher; launcher == nil || launcher == host {
		return
	}
	if host == nil {
		vm.above, vm.first = moduleSet{}, launcher.root()
	}
	vm.joinAbove(launcher)
	vm.joinCallerTargets()
}

// endWrapperCall takes a wrapper VM off its launcher's chain; its host stays readable for what still runs through it.
func (vm *VM) endWrapperCall() { vm.wrapperHost, vm.first = nil, nil }

// linkStart records the calls of other modules a new task or generator worker's start was nested in.
func (vm *VM) linkStart(callers map[string]*targetChain) {
	vm.callerTargets = callers
	vm.joinCallerTargets()
}

func (vm *VM) joinCallerTargets() {
	if vm.callerTargets == nil {
		return
	}
	for module := range vm.callerTargets {
		vm.above.add(ModuleNumber(module))
	}
}

// linkStep puts generator vm on the chain of stepper for one step, and nil takes it off.
func (vm *VM) linkStep(stepper *VM) {
	vm.wrapperHost, vm.beyond = stepper, moduleSet{}
	if stepper != nil {
		vm.beyond = stepper.above
		vm.beyond.join(&stepper.root().beyond)
		vm.beyond.add(stepper.moduleID)
	}
}

// pushEntry puts vm, already on the chain, on it once more for caller; the entry returned is for the caller to fill and good until the next one.
func (vm *VM) pushEntry(caller *VM) *forwardState {
	if n := len(vm.reentrySaved); n < cap(vm.reentrySaved) {
		vm.reentrySaved = vm.reentrySaved[:n+1]
	} else {
		vm.reentrySaved = append(vm.reentrySaved, forwardState{})
	}
	entry := &vm.reentrySaved[len(vm.reentrySaved)-1]
	entry.caller, entry.above = caller, vm.above
	if caller != nil && caller != vm {
		vm.joinAbove(caller)
	}
	return entry
}

// topEntry is the entry popEntry ends, or nil.
func (vm *VM) topEntry() *forwardState {
	if n := len(vm.reentrySaved); n > 0 {
		return &vm.reentrySaved[n-1]
	}
	return nil
}

func (vm *VM) popEntry() {
	entry := vm.topEntry()
	vm.above = entry.above
	*entry = forwardState{}
	vm.reentrySaved = vm.reentrySaved[:len(vm.reentrySaved)-1]
}

func (vm *VM) dropCallerTargets() { vm.callerTargets = nil }

func (vm *VM) unlink() { vm.chainLinks = chainLinks{reentrySaved: vm.reentrySaved[:0]} }

// MayReachModule reports whether a walk from vm could meet module; false is certain and needs no walk.
func (vm *VM) MayReachModule(module string) bool {
	id, known := (*moduleNumbers.Load())[module]
	return known && vm.MayReach(id)
}

// MayReach is MayReachModule for the module with this ModuleNumber.
func (vm *VM) MayReach(id uint32) bool {
	return vm != nil && (id == vm.moduleID || vm.above.has(id) || vm.root().beyond.has(id))
}

var (
	// moduleNumbers numbers every module name a VM has run; it is replaced, never changed.
	moduleNumbers   atomic.Pointer[map[string]uint32]
	moduleNumbersMu sync.Mutex
)

func init() { moduleNumbers.Store(&map[string]uint32{"": 0}) }

// ModuleNumber returns the number a module name has for as long as the process runs.
func ModuleNumber(name string) uint32 {
	if id, ok := (*moduleNumbers.Load())[name]; ok {
		return id
	}
	moduleNumbersMu.Lock()
	defer moduleNumbersMu.Unlock()
	numbers := *moduleNumbers.Load()
	if id, ok := numbers[name]; ok {
		return id
	}
	grown := maps.Clone(numbers)
	id := uint32(len(grown))
	grown[name] = id
	moduleNumbers.Store(&grown)
	return id
}

// chainWalks counts walks of the call chain while a test sets it.
var chainWalks atomic.Pointer[atomic.Int64]

func countChainWalk() {
	if n := chainWalks.Load(); n != nil {
		n.Add(1)
	}
}
