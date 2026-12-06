package runtime

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProgramStateGroupsExcludeEachOther(t *testing.T) {
	BeginIsolation()
	defer EndIsolation()
	var writers, copies atomic.Int64
	var overlap atomic.Bool
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for j := 0; j < 2000; j++ {
				locked := LockProgramWrite()
				writers.Add(1)
				if copies.Load() != 0 {
					overlap.Store(true)
				}
				writers.Add(-1)
				UnlockProgramWrite(locked)
			}
		}()
		go func() {
			defer wg.Done()
			for j := 0; j < 2000; j++ {
				release := lockRequestCopy()
				copies.Add(1)
				if writers.Load() != 0 {
					overlap.Store(true)
				}
				copies.Add(-1)
				release()
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("program-state groups did not finish")
	}
	if overlap.Load() {
		t.Fatal("a program write overlapped a request copy")
	}
}

func TestProgramStateCopiesShareAndWritersGetATurn(t *testing.T) {
	BeginIsolation()
	defer EndIsolation()
	first := lockRequestCopy()
	second := make(chan func())
	go func() { second <- lockRequestCopy() }()
	var releaseSecond func()
	select {
	case releaseSecond = <-second:
	case <-time.After(5 * time.Second):
		t.Fatal("a second request copy waited for the first")
	}
	wrote := make(chan struct{})
	go func() {
		UnlockProgramWrite(LockProgramWrite())
		close(wrote)
	}()
	for {
		programState.mu.Lock()
		waiting := programState.waitingWriters
		programState.mu.Unlock()
		if waiting == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	third := make(chan func())
	go func() { third <- lockRequestCopy() }()
	first()
	releaseSecond()
	select {
	case <-wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("a waiting writer was starved by a later request copy")
	}
	select {
	case release := <-third:
		release()
	case <-time.After(5 * time.Second):
		t.Fatal("the later request copy never entered")
	}
}

func TestProgramWriteSkipsLockWithoutIsolation(t *testing.T) {
	if LockProgramWrite() {
		t.Fatal("a program write took the lock with no isolated server running")
	}
}
