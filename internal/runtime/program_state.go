package runtime

import (
	"sync"
	"sync/atomic"
)

// Lock order: a request copy enters after any scope or globals lock it holds; a program writer runs no user code and takes no other engine lock while inside.
var programState struct {
	active         atomic.Int64
	writers        atomic.Int64
	copies         atomic.Int64
	mu             sync.Mutex
	cond           *sync.Cond
	waitingWriters int
	writersTurn    bool
}

func init() { programState.cond = sync.NewCond(&programState.mu) }

// BeginIsolation marks an isolated server or request as live, so program-side in-place writes start excluding request copies.
func BeginIsolation() {
	ExpectIsolation()
	programState.active.Add(1)
}

func EndIsolation() { programState.active.Add(-1) }

// ProgramStateGuarded reports whether an isolated server or request is live.
func ProgramStateGuarded() bool { return programState.active.Load() != 0 }

// LockProgramWrite keeps request copies out around one in-place write made outside an isolated request; it reports whether UnlockProgramWrite must release.
func LockProgramWrite() bool {
	if !ProgramStateGuarded() {
		return false
	}
	s := &programState
	if s.copies.Load() == 0 {
		s.writers.Add(1)
		if s.copies.Load() == 0 {
			return true
		}
		leaveProgramWrite()
	}
	s.mu.Lock()
	s.waitingWriters++
	for s.copies.Load() > 0 {
		s.writersTurn = true
		s.cond.Wait()
	}
	s.writers.Add(1)
	s.waitingWriters--
	if s.waitingWriters == 0 {
		s.writersTurn = false
		s.cond.Broadcast()
	}
	s.mu.Unlock()
	return true
}

func UnlockProgramWrite(locked bool) {
	if locked {
		leaveProgramWrite()
	}
}

func leaveProgramWrite() {
	s := &programState
	if s.writers.Add(-1) == 0 && s.copies.Load() > 0 {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	}
}

// lockRequestCopy keeps program-side writes out while a request copies program state; other requests' copies may run alongside, and a blocked writer gets the next turn.
func lockRequestCopy() func() {
	s := &programState
	s.mu.Lock()
	for s.writersTurn && s.waitingWriters > 0 {
		s.cond.Wait()
	}
	s.copies.Add(1)
	for s.writers.Load() > 0 {
		s.cond.Wait()
	}
	s.mu.Unlock()
	return releaseRequestCopy
}

func releaseRequestCopy() {
	s := &programState
	s.mu.Lock()
	if s.copies.Add(-1) == 0 {
		s.cond.Broadcast()
	}
	s.mu.Unlock()
}
