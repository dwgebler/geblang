package runtime

import (
	"sync"
	"sync/atomic"
)

// Isolated requests hold their own copies, so container locks stay off for them until a value that can hold a container travels between goroutines uncopied.
var sharedValues struct {
	isolated atomic.Bool
	crossed  atomic.Bool
	lock     sync.Once
}

// lockSharedContainers returns only once locking is on, also when another goroutine is the one turning it on.
func lockSharedContainers() {
	s := &sharedValues
	if s.isolated.Load() && s.crossed.Load() {
		s.lock.Do(func() { asyncDepth.Add(1) })
	}
}

// ExpectIsolation must run before the first isolated entry can start on another goroutine.
func ExpectIsolation() {
	if !sharedValues.isolated.Load() {
		sharedValues.isolated.Store(true)
	}
	lockSharedContainers()
}

// ShareUncopied must run before value becomes reachable from an isolated request, or from outside one, without being copied.
func ShareUncopied(value Value) {
	if !mayHoldContainer(value) {
		return
	}
	if !sharedValues.crossed.Load() {
		sharedValues.crossed.Store(true)
	}
	lockSharedContainers()
}

func mayHoldContainer(value Value) bool {
	switch value := value.(type) {
	case nil, Null, Bool, SmallInt, Int, Decimal, Float, String, Bytes, Range, Type, BytecodeFunction, BytecodeClass, *EnumDef, NativeObject:
		return false
	case EnumVariant:
		return len(value.Fields) > 0
	}
	return true
}
