package runtime

import (
	"sync"
	"sync/atomic"
)

// LazyCopier makes an isolated request's copy of one program value.
type LazyCopier interface {
	CopyLazy(value Value) Value
}

// LazyCopy holds a module global an isolated request has not used yet; the request's copy is made on first use.
type LazyCopy struct {
	mu    sync.Mutex
	done  atomic.Bool
	value Value
	via   LazyCopier
}

func NewLazyCopy(value Value, via LazyCopier) *LazyCopy {
	return &LazyCopy{value: value, via: via}
}

// Init prepares a LazyCopy allocated in bulk.
func (l *LazyCopy) Init(value Value, via LazyCopier) {
	l.value, l.via = value, via
}

// Settle returns the request's copy, making it on the first call.
func (l *LazyCopy) Settle() Value {
	if l.done.Load() {
		return l.value
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.done.Load() {
		l.value = l.via.CopyLazy(l.value)
		l.via = nil
		l.done.Store(true)
	}
	return l.value
}

func (l *LazyCopy) TypeName() string { return l.Settle().TypeName() }

func (l *LazyCopy) Inspect() string { return l.Settle().Inspect() }

// CopiesAsIs reports values a request copy shares with the program unchanged, so deferring them saves nothing.
func CopiesAsIs(value Value) bool {
	switch v := value.(type) {
	case nil, Null, Bool, SmallInt, Float, String, BytecodeFunction, BytecodeClass, NativeObject, Error, Type:
		return true
	case *Module:
		return v != nil && v.shared
	}
	return false
}
