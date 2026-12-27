package runtime

import (
	goruntime "runtime"
	"sync/atomic"
)

// SharedVar is a variable that several goroutines read and assign without tearing it.
//
// Each kind has its own payload word, so only a change of kind needs the busy mark.
type SharedVar struct {
	kind  atomic.Uint32
	once  bool
	num   atomic.Int64
	bits  atomic.Uint64
	boxed atomic.Pointer[Value]
}

const (
	sharedUnset uint32 = iota
	sharedNull
	sharedFalse
	sharedTrue
	sharedInt
	sharedFloat
	sharedBoxed
	// sharedStandIn is a LazyCopy or ImportedVar, which a read must resolve.
	sharedStandIn
	sharedDeleted
	sharedBusy
)

func NewSharedVars(n int) []SharedVar { return make([]SharedVar, n) }

// Init is for a variable no other goroutine knows yet; once marks one that is never assigned after its declaration.
func (s *SharedVar) Init(v VMValue, once bool) {
	s.once = once
	s.Define(v)
}

func (s *SharedVar) Once() bool { return s.once }

func sharedKind(v VMValue) uint32 {
	switch v.Kind {
	case VMKindUnset:
		return sharedUnset
	case VMKindNull:
		return sharedNull
	case VMKindBool:
		if v.I64 != 0 {
			return sharedTrue
		}
		return sharedFalse
	case VMKindSmallInt:
		return sharedInt
	case VMKindFloat:
		return sharedFloat
	}
	if v.Boxed == nil {
		return sharedNull
	}
	switch v.Boxed.(type) {
	case DeletedVariable:
		return sharedDeleted
	case *LazyCopy, *ImportedVar:
		return sharedStandIn
	}
	return sharedBoxed
}

// Int needs no second look at the kind: only ints are ever written to that word.
func (s *SharedVar) Int() (int64, bool) {
	if s.kind.Load() != sharedInt || s.once {
		return 0, false
	}
	return s.num.Load(), true
}

// Object is safe as a box never changes: the same one on both sides of the kind check was the value.
func (s *SharedVar) Object() (Value, bool) {
	p := s.boxed.Load()
	if p == nil || s.kind.Load() != sharedBoxed || s.boxed.Load() != p || s.once {
		return nil, false
	}
	return *p, true
}

// Load returns the current value; after del it is a DeletedVariable.
func (s *SharedVar) Load() VMValue {
	for spins := 0; ; spins++ {
		kind := s.kind.Load()
		var v VMValue
		switch kind {
		case sharedInt:
			v = VMValue{Kind: VMKindSmallInt, I64: s.num.Load()}
		case sharedBoxed, sharedStandIn, sharedDeleted:
			p := s.boxed.Load()
			if p == nil {
				pauseShared(spins)
				continue
			}
			v = VMValue{Kind: VMKindBoxed, Boxed: *p}
		case sharedFloat:
			v = VMValue{Kind: VMKindFloat, I64: int64(s.bits.Load())}
		case sharedTrue:
			return VMValue{Kind: VMKindBool, I64: 1}
		case sharedFalse:
			return VMValue{Kind: VMKindBool}
		case sharedNull:
			return VMValueNull
		case sharedUnset:
			return VMValue{}
		}
		if kind != sharedBusy && s.kind.Load() == kind {
			return v
		}
		pauseShared(spins)
	}
}

// Store assigns v; it reports false, leaving s as it is, when the variable was deleted.
func (s *SharedVar) Store(v VMValue) bool {
	kind := sharedKind(v)
	if kind == sharedBoxed {
		return s.storeBoxed(v)
	}
	if s.kind.Load() == kind {
		switch kind {
		case sharedInt:
			s.num.Store(v.I64)
			return true
		case sharedFloat:
			s.bits.Store(uint64(v.I64))
			return true
		}
	}
	return s.change(kind, v, false)
}

// storeBoxed swaps only the pointer it saw while s held a boxed value, so it cannot land after a del.
func (s *SharedVar) storeBoxed(v VMValue) bool {
	boxed := v.Boxed
	held := s.boxed.Load()
	if held != nil && s.kind.Load() == sharedBoxed && s.boxed.CompareAndSwap(held, &boxed) {
		return true
	}
	return s.change(sharedBoxed, v, false)
}

// Define stores v even when the variable was deleted.
func (s *SharedVar) Define(v VMValue) { s.change(sharedKind(v), v, true) }

func (s *SharedVar) change(kind uint32, v VMValue, define bool) bool {
	if held := s.begin(); held == sharedDeleted && !define {
		s.kind.Store(held)
		return false
	}
	s.finish(kind, v)
	return true
}

func (s *SharedVar) begin() uint32 {
	for spins := 0; ; spins++ {
		held := s.kind.Load()
		if held != sharedBusy && s.kind.CompareAndSwap(held, sharedBusy) {
			return held
		}
		pauseShared(spins)
	}
}

func (s *SharedVar) finish(kind uint32, v VMValue) {
	switch kind {
	case sharedInt:
		s.num.Store(v.I64)
	case sharedFloat:
		s.bits.Store(uint64(v.I64))
	}
	switch kind {
	case sharedBoxed, sharedStandIn, sharedDeleted:
		boxed := v.Boxed
		s.boxed.Store(&boxed)
	default:
		if s.boxed.Load() != nil {
			s.boxed.Store(nil)
		}
	}
	s.kind.Store(kind)
}

// Settle returns the request's copy that a deferred value stands for, keeping it unless s was assigned meanwhile.
func (s *SharedVar) Settle() VMValue {
	for {
		v := s.Load()
		lazy, ok := v.Boxed.(*LazyCopy)
		if !ok || v.Kind != VMKindBoxed {
			return v
		}
		settled := VMValueFromValue(lazy.Settle())
		held := s.begin()
		if held == sharedStandIn && *s.boxed.Load() == Value(lazy) {
			s.finish(sharedKind(settled), settled)
			return settled
		}
		s.kind.Store(held)
	}
}

func (s *SharedVar) TypeName() string { return s.Settle().TypeName() }
func (s *SharedVar) Inspect() string  { return s.Settle().Inspect() }

// pauseShared lets a writer that was descheduled in the middle of a change finish it.
func pauseShared(spins int) {
	if spins > 30 {
		goruntime.Gosched()
	}
}
