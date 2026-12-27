package runtime

import (
	"sync"
	"sync/atomic"
)

// BytecodeCell holds a captured local in Value until the first assignment made while tasks run, then in shared.
type BytecodeCell struct {
	Value  Value
	shared atomic.Pointer[SharedVar]
}

// captureRisk counts live tasks, plus one for good once a built-in may call the program from another goroutine.
var captureRisk atomic.Int64

var guardCaptures sync.Once

// GuardCaptures must run before a built-in starts calling the program from a goroutine that is not a task.
func GuardCaptures() {
	guardCaptures.Do(func() { captureRisk.Add(1) })
}

// Shared returns the variable's shared form, or nil while Value holds it.
func (v *BytecodeCell) Shared() *SharedVar { return v.shared.Load() }

// ForWrite returns the shared form an assignment must go to, or nil when only this goroutine runs and Value may be set.
func (v *BytecodeCell) ForWrite() *SharedVar {
	if shared := v.shared.Load(); shared != nil {
		return shared
	}
	if captureRisk.Load() == 0 {
		return nil
	}
	return v.share()
}

func (v *BytecodeCell) share() *SharedVar {
	shared := &SharedVar{}
	if v.Value != nil {
		shared.Define(VMValueFromValue(v.Value))
	}
	if v.shared.CompareAndSwap(nil, shared) {
		return shared
	}
	return v.shared.Load()
}

func (v *BytecodeCell) Load() Value {
	if shared := v.shared.Load(); shared != nil {
		held := shared.Load()
		if held.Kind == VMKindUnset {
			return nil
		}
		return held.ToValue()
	}
	return v.Value
}

func (v *BytecodeCell) TypeName() string {
	if v == nil {
		return "null"
	}
	if held := v.Load(); held != nil {
		return held.TypeName()
	}
	return "null"
}

func (v *BytecodeCell) Inspect() string {
	if v == nil {
		return "null"
	}
	if held := v.Load(); held != nil {
		return held.Inspect()
	}
	return "null"
}
