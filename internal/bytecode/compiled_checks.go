package bytecode

import (
	"strings"
	"sync/atomic"
	"unsafe"

	"geblang/internal/runtime"
)

// checkMemo remembers the type checks of a module's compiled code whose answer depends only on a value's type.
type checkMemo struct {
	known       []atomic.Pointer[knownCheck] // a power of two
	collections []atomic.Pointer[[]int]      // by function, the parameters that hold collections
}

type knownCheck struct {
	site   uint64
	typ    unsafe.Pointer
	target string
	fits   bool
}

type checkKind uint64

const (
	paramCheck checkKind = iota + 1
	returnCheck
	castCheck
	instanceofCheck
)

func (k checkKind) site(a, b int) uint64 { return uint64(k)<<56 | uint64(b)<<40 | uint64(a) }

func newCheckMemo(functions int) *checkMemo {
	size := 64
	for size < 4*functions && size < 2048 {
		size *= 2
	}
	return &checkMemo{known: make([]atomic.Pointer[knownCheck], size), collections: make([]atomic.Pointer[[]int], functions)}
}

func (m *checkMemo) slot(site uint64, typ unsafe.Pointer) *atomic.Pointer[knownCheck] {
	hash := (site ^ uint64(uintptr(typ))>>4) * 0x9E3779B97F4A7C15
	return &m.known[hash>>32&uint64(len(m.known)-1)]
}

func (m *checkMemo) find(site uint64, typ unsafe.Pointer) *knownCheck {
	if typ == nil {
		return nil
	}
	if known := m.slot(site, typ).Load(); known != nil && known.site == site && known.typ == typ {
		return known
	}
	return nil
}

func (m *checkMemo) keep(site uint64, typ unsafe.Pointer, target string, fits bool) {
	if typ != nil {
		m.slot(site, typ).Store(&knownCheck{site: site, typ: typ, target: target, fits: fits})
	}
}

var kindTypes [256]byte
var stringType, bareList, bareDict, bareSet byte

// exactType identifies the type of a value, or is nil when a check of the value has to look at more than that.
func exactType(value runtime.VMValue) unsafe.Pointer {
	switch value.Kind {
	case runtime.VMKindSmallInt, runtime.VMKindBool, runtime.VMKindFloat:
		return unsafe.Pointer(&kindTypes[value.Kind])
	case runtime.VMKindBoxed:
	default:
		return nil
	}
	switch boxed := value.Boxed.(type) {
	case runtime.String:
		return unsafe.Pointer(&stringType)
	case *runtime.Instance:
		if boxed.HasTypeBindings() || len(boxed.ExtraTypeNames) > 0 {
			return nil
		}
		return unsafe.Pointer(boxed.Class)
	case *runtime.List, runtime.Dict, runtime.Set:
		return unsafe.Pointer(runtime.CollectionDeclaredType(value.Boxed))
	}
	return nil
}

// containerType is exactType for a check that asks only which container a collection is.
func containerType(value runtime.VMValue) unsafe.Pointer {
	if value.Kind == runtime.VMKindBoxed {
		switch value.Boxed.(type) {
		case *runtime.List:
			return unsafe.Pointer(&bareList)
		case runtime.Dict:
			return unsafe.Pointer(&bareDict)
		case runtime.Set:
			return unsafe.Pointer(&bareSet)
		}
	}
	return exactType(value)
}

func isCollection(value runtime.VMValue) bool {
	switch value.Boxed.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
		return value.Kind == runtime.VMKindBoxed
	}
	return false
}

// fitsByType reports whether a collection that passed a check against spec passed by its declared type rather than by what it holds.
func fitsByType(value runtime.VMValue, spec *vmTypeSpec) bool {
	return !isCollection(value) || spec.ref != nil && runtime.CollectionTypeAccepts(runtime.CollectionDeclaredType(value.Boxed), spec.ref)
}

func (vm *VM) checks() *checkMemo { return vm.chunk.sharedMeta.compiled.checks }

// collectionParams lists the parameters of fn whose arguments may need a collection type.
func (vm *VM) collectionParams(fn int) []int {
	kept := &vm.checks().collections[fn]
	if list := kept.Load(); list != nil {
		return *list
	}
	list := []int{}
	function := &vm.curMod.Chunk.Functions[fn]
	for i, spec := range function.paramTypeSpecs {
		if specHasCollection(spec) || function.Variadic && i == len(function.ParamSlots)-1 {
			list = append(list, i)
		}
	}
	kept.Store(&list)
	return list
}

// namesOneType reports an instanceof target that asks nothing about a collection's elements.
func (vm *VM) namesOneType(target string) bool {
	return !strings.ContainsAny(target, "<[(") && !strings.ContainsAny(vm.expandInstanceofTarget(target), "<[(")
}
