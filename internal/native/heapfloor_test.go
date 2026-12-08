package native

import (
	"runtime"
	"testing"
	"time"
)

// settleHeapFloor runs collections until the floor accounting reaches want.
func settleHeapFloor(want int64) bool {
	for range 50 {
		if HeapFloorBytes() == want {
			return true
		}
		runtime.GC()
		time.Sleep(2 * time.Millisecond)
	}
	return HeapFloorBytes() == want
}

func withNoGCEnv(t *testing.T) {
	t.Helper()
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "")
	ReleaseHeapFloor()
	if !settleHeapFloor(0) {
		t.Fatal("floor from an earlier test never cleared")
	}
	t.Cleanup(func() {
		ReleaseHeapFloor()
		settleHeapFloor(0)
	})
}

func TestHeapFloorRespectsExplicitGCSettings(t *testing.T) {
	withNoGCEnv(t)
	t.Setenv("GOGC", "100")
	InstallHeapFloor()
	if HeapFloorBytes() != 0 {
		t.Fatal("GOGC set: no floor expected")
	}
	t.Setenv("GOGC", "")
	t.Setenv("GOMEMLIMIT", "1GiB")
	InstallHeapFloor()
	if HeapFloorBytes() != 0 {
		t.Fatal("GOMEMLIMIT set: no floor expected")
	}
	ShrinkHeapFloorForServer()
	if HeapFloorBytes() != 0 {
		t.Fatal("a server must not install a floor the environment turned off")
	}
}

func TestHeapFloorShrinksForServers(t *testing.T) {
	withNoGCEnv(t)
	InstallHeapFloor()
	if HeapFloorBytes() != heapFloorSize {
		t.Fatalf("floor = %d, want %d", HeapFloorBytes(), heapFloorSize)
	}
	ShrinkHeapFloorForServer()
	if !settleHeapFloor(serverHeapFloorSize) {
		t.Fatalf("server floor = %d, want %d", HeapFloorBytes(), serverHeapFloorSize)
	}
	if got := HeapFloorAllocated(); got < heapFloorSize+serverHeapFloorSize {
		t.Fatalf("allocated share %d misses the server floor", got)
	}
	ShrinkHeapFloorForServer()
	runtime.GC()
	if !settleHeapFloor(serverHeapFloorSize) {
		t.Fatal("a second server start changed the floor")
	}
}

func TestHeapFloorReleaseClearsAccountingAfterCollection(t *testing.T) {
	withNoGCEnv(t)
	InstallHeapFloor()
	allocated := HeapFloorAllocated()
	ReleaseHeapFloor()
	if !settleHeapFloor(0) {
		t.Fatal("floor still counted after release and collection")
	}
	if HeapFloorAllocated() != allocated {
		t.Fatal("release must not change the cumulative allocation share")
	}
}

func TestHeapFloorKeptForSmallHeap(t *testing.T) {
	withNoGCEnv(t)
	InstallHeapFloor()
	for range 3 {
		runtime.GC()
		time.Sleep(2 * time.Millisecond)
	}
	if HeapFloorBytes() != heapFloorSize {
		t.Fatal("a small heap released the floor")
	}
}

func TestHeapFloorReleasedOnceLiveHeapOutgrowsIt(t *testing.T) {
	withNoGCEnv(t)
	InstallHeapFloor()
	live := make([][]byte, 0, 96)
	for range 96 {
		live = append(live, make([]byte, 1<<20))
	}
	released := settleHeapFloor(0)
	runtime.KeepAlive(live)
	if !released {
		t.Fatal("floor kept with live data past twice its size")
	}
}
