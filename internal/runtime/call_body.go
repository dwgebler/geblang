package runtime

import "sync/atomic"

// CallBody is where a task, generator or request body stands in the call depth count: it continues its spawner's depth only while the spawner's own body is running.
type CallBody struct {
	spawner atomic.Pointer[CallBody]
	// offset is the spawner's depth within its own body at the spawn, base what this body's depth started from.
	offset, base int
	// recheck is the base from which Spawn counts the spawners again; it moves towards the limit so real recursion walks its chain only a few times.
	recheck int
	ended   atomic.Bool
	// parked, when set, is true while a generator body waits at a yield.
	parked *atomic.Bool
	// swept marks destructors run for ended calls, and all they start.
	swept bool
}

// programBody stands for code no body record covers, such as the program's top level.
var programBody CallBody

// Spawn returns the record of a body started at depth inside b; limit is the call depth limit.
func (b *CallBody) Spawn(depth, limit int) *CallBody {
	if b == nil {
		b = &programBody
	}
	child := &CallBody{offset: max(depth-b.base, 0), recheck: max(b.recheck, limit/2), swept: b.swept}
	child.spawner.Store(b)
	spawner := b.spawner.Load()
	switch {
	case spawner == nil || spawner.idle():
		child.base, child.recheck = child.offset, limit/2
	case b.base < child.recheck:
		child.base = child.offset + b.base
	default:
		child.base = child.offset + b.inherited()
		child.recheck = max(limit/2, (child.base+limit)/2)
	}
	return child
}

// Sweep returns the record for destructors run once b's calls have ended: they count from zero, but not again inside another sweep, so a chain of sweeps still reaches the limit.
func (b *CallBody) Sweep() *CallBody {
	if b != nil && b.swept {
		return b
	}
	return &CallBody{swept: true}
}

// Base is the depth this body's calls start from.
func (b *CallBody) Base() int { return b.base }

// Ended is how much of Base no longer counts because the calls it stands for are not waiting.
func (b *CallBody) Ended() int {
	if b == nil {
		return 0
	}
	return max(b.base-b.inherited(), 0)
}

func (b *CallBody) inherited() int {
	total := 0
	for {
		spawner := b.spawner.Load()
		if spawner == nil || spawner.idle() {
			return total
		}
		total += b.offset
		b = spawner
	}
}

// End marks the body finished and lets its own spawner go.
func (b *CallBody) End() {
	if b == nil {
		return
	}
	b.ended.Store(true)
	b.spawner.Store(nil)
}

func (b *CallBody) idle() bool {
	return b.ended.Load() || b.parked != nil && b.parked.Load()
}
