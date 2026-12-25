package runtime

import (
	"slices"
	"sync"
	"sync/atomic"
)

// Lifetime holds the objects with destructors made by a program, an isolated server entry, or a task such an entry started.
type Lifetime struct {
	mu      sync.Mutex
	parent  *Lifetime
	program bool
	state   lifetimeState
	tracked []trackedInstance
}

type lifetimeState uint8

const (
	lifetimeOpen lifetimeState = iota
	// lifetimeEnding is a lifetime whose owner is running its destructors.
	lifetimeEnding
	lifetimeClosed
)

type trackedInstance struct {
	instance *Instance
	order    uint64
}

var trackOrder atomic.Uint64

func NewProgramLifetime() *Lifetime { return &Lifetime{program: true} }

// NewRequestLifetime is an entry's lifetime with no program above it.
func NewRequestLifetime() *Lifetime { return &Lifetime{} }

// ForEntry gives an isolated server entry a lifetime of its own, under the program's.
func (l *Lifetime) ForEntry() *Lifetime {
	if l == nil {
		return NewRequestLifetime()
	}
	root := l
	for root.parent != nil {
		root = root.parent
	}
	return &Lifetime{parent: root}
}

// ForTask gives the lifetime of a task started here: the program's own, or a new one inside an entry.
func (l *Lifetime) ForTask() *Lifetime {
	if l.program {
		return l
	}
	return &Lifetime{parent: l}
}

func (l *Lifetime) Track(instance *Instance) {
	l.place([]trackedInstance{{instance: instance, order: trackOrder.Add(1)}})
}

// place gives items to the nearest lifetime that will still destroy them; a closed one never holds any.
func (l *Lifetime) place(items []trackedInstance) {
	for ; ; l = l.parent {
		l.mu.Lock()
		if l.state == lifetimeOpen || l.parent == nil {
			l.tracked = append(l.tracked, items...)
			l.mu.Unlock()
			return
		}
		ending := l.state == lifetimeEnding
		l.mu.Unlock()
		if !ending {
			continue
		}
		if l.parent.adoptRunning(items) {
			return
		}
		l.mu.Lock()
		if l.state == lifetimeEnding {
			// The sweep under way destroys these in its next round.
			l.tracked = append(l.tracked, items...)
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
	}
}

// adoptRunning gives items to the nearest entry or task from l upwards that is still running.
func (l *Lifetime) adoptRunning(items []trackedInstance) bool {
	for ; l != nil && !l.program; l = l.parent {
		l.mu.Lock()
		if l.state == lifetimeOpen {
			l.tracked = append(l.tracked, items...)
			l.mu.Unlock()
			return true
		}
		l.mu.Unlock()
	}
	return false
}

func (l *Lifetime) Forget(instance *Instance) {
	for ; l != nil; l = l.parent {
		l.mu.Lock()
		for i := len(l.tracked) - 1; i >= 0; i-- {
			if l.tracked[i].instance == instance {
				l.tracked = slices.Delete(l.tracked, i, i+1)
				l.mu.Unlock()
				return
			}
		}
		l.mu.Unlock()
	}
}

// End returns the objects to destroy, in creation order; a task's go to the entry it belongs to while that still runs. The owner calls it until it returns none, then Close.
func (l *Lifetime) End() []*Instance {
	l.mu.Lock()
	if l.state == lifetimeOpen {
		l.state = lifetimeEnding
	}
	items := l.tracked
	l.tracked = nil
	l.mu.Unlock()
	items = slices.DeleteFunc(items, func(t trackedInstance) bool { return t.instance.Destroyed })
	if len(items) == 0 || l.parent != nil && l.parent.adoptRunning(items) {
		return nil
	}
	slices.SortFunc(items, func(a, b trackedInstance) int {
		if a.order < b.order {
			return -1
		}
		return 1
	})
	out := make([]*Instance, len(items))
	for i, item := range items {
		out[i] = item.instance
	}
	return out
}

// Close finishes the owner's sweep: objects it left, and any made later, go to what is still running above, the program at the last.
func (l *Lifetime) Close() {
	if l.parent == nil {
		return
	}
	l.mu.Lock()
	l.state = lifetimeClosed
	items := l.tracked
	l.tracked = nil
	l.mu.Unlock()
	if len(items) > 0 {
		l.parent.place(items)
	}
}
