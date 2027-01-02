package bytecode

import (
	"sync/atomic"

	"geblang/internal/runtime"
)

// callSite is a call in a module's compiled code, shared by every VM that runs the module.
type callSite struct {
	last, before atomic.Pointer[linkedCall]
	// member is where the callee's module was among a family's members.
	member atomic.Int32
}

// linkedCall is what a call reaches for one module or class; it does not change once kept.
type linkedCall struct {
	module      *runtime.Module
	class       *runtime.Class
	owner       string // the module of the function at index
	index       int64
	linked      bool
	literalSafe bool // an int literal never widens to a parameter's type
	overloads   *overloadSite
}

func (s *callSite) keep(known *linkedCall) {
	s.before.Store(s.last.Load())
	s.last.Store(known)
}

func (s *callSite) ofClass(class *runtime.Class) *linkedCall {
	if known := s.last.Load(); known != nil && known.class == class {
		return known
	}
	if known := s.before.Load(); known != nil && known.class == class {
		return known
	}
	return nil
}

const sitePage = 32

// siteTable holds the call sites that generated code numbers from 0, in pages made when first used.
type siteTable []atomic.Pointer[[sitePage]callSite]

func newSiteTable(instructions int) siteTable { return make(siteTable, instructions/sitePage+1) }

func (vm *VM) site(number int) *callSite {
	page := &vm.chunk.sharedMeta.compiled.sites[number/sitePage]
	sites := page.Load()
	if sites == nil {
		page.CompareAndSwap(nil, new([sitePage]callSite))
		sites = page.Load()
	}
	return &sites[number%sitePage]
}

// What functions records about each function of a chunk.
const (
	functionKnown uint32 = 1 << iota
	functionDirect
	functionLiteralSafe
)

// entryFor returns the code of function index, or nil when it must be called another way; safe tells that int literals never widen to its parameters' types.
func (vm *VM) entryFor(index int64) (entry CompiledEntry, safe bool) {
	meta := vm.chunk.sharedMeta
	if meta == nil || meta.compiled == nil || index < 0 || int(index) >= len(meta.compiled.entries) || meta.compiled.entries[index] == nil {
		return nil, false
	}
	known := meta.compiled.functions[index].Load()
	if known == 0 {
		known = functionKnown
		if vm.directEntryEligible(index) {
			known |= functionDirect
			if _, safe := vm.leasedEntryEligible(index); safe {
				known |= functionLiteralSafe
			}
		}
		meta.compiled.functions[index].Store(known)
	}
	if known&functionDirect == 0 {
		return nil, false
	}
	return meta.compiled.entries[index], known&functionLiteralSafe != 0
}

// reach finds the VM and the code for function index of module; entry is nil when the call needs the general path.
func (vm *VM) reach(site *callSite, module string, index int64) (member *familyMember, entry CompiledEntry, safe bool) {
	family := vm.currentFamily()
	if at := int(site.member.Load()); at < len(family.members) && family.members[at].ready && family.members[at].module == module {
		member = &family.members[at]
	} else {
		if member = vm.member(module); member == nil {
			return nil, nil, false
		}
		for i := range family.members {
			if &family.members[i] == member {
				site.member.Store(int32(i))
			}
		}
	}
	entry, safe = member.vm.entryFor(index)
	return member, entry, safe
}

// callReached runs function index of module as compiled code, when it can; literals tells that some arguments are int literals.
func (vm *VM) callReached(site *callSite, module string, index int64, d int, literals bool, args []runtime.VMValue) (runtime.VMValue, bool) {
	member, entry, safe := vm.reach(site, module, index)
	if entry == nil || literals && !safe || runtime.MethodPatchesActive() {
		return runtime.VMValueNull, false
	}
	return vm.callMember(member, entry, index, d, args)
}
