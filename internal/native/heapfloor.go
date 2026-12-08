package native

import (
	"os"
	"runtime"
	"runtime/metrics"
	"sync"
	"sync/atomic"
)

const (
	heapFloorSize = 32 << 20
	// serverHeapFloorSize is the floor kept once the program serves connections.
	serverHeapFloorSize = 16 << 20
	// heapFloorReleaseLive is the live program data past which the floor no longer changes how often the program collects.
	heapFloorReleaseLive = 2 * heapFloorSize
)

var heapFloorState struct {
	mu sync.Mutex
	// floor is never written: it only raises the collector's heap goal so small heaps are not collected every few megabytes.
	floor []byte
	// counted is the floor memory the heap still holds; a dropped floor stays counted until the next collection.
	counted   atomic.Int64
	allocated atomic.Int64
}

// InstallHeapFloor defers garbage collection until about 32 MB is allocated, unless the environment tunes the collector itself.
func InstallHeapFloor() {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return
	}
	s := &heapFloorState
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.floor != nil || s.counted.Load() != 0 {
		return
	}
	setHeapFloorLocked(heapFloorSize)
	armHeapFloorWatch()
}

// ShrinkHeapFloorForServer lowers the floor for a long-running server, whose heap goal should follow its own live data.
func ShrinkHeapFloorForServer() {
	s := &heapFloorState
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.floor) > serverHeapFloorSize {
		setHeapFloorLocked(serverHeapFloorSize)
	}
}

// ReleaseHeapFloor drops the floor.
func ReleaseHeapFloor() {
	s := &heapFloorState
	s.mu.Lock()
	defer s.mu.Unlock()
	setHeapFloorLocked(0)
}

func setHeapFloorLocked(size int) {
	s := &heapFloorState
	s.floor = nil
	if size > 0 {
		s.floor = make([]byte, size)
		s.counted.Add(int64(size))
		s.allocated.Add(int64(size))
	}
}

// HeapFloorBytes is the untouched allocation that heap-in-use reports subtract so they show program data only.
func HeapFloorBytes() int64 {
	return heapFloorState.counted.Load()
}

// HeapFloorAllocated is the floor's share of cumulative allocation totals.
func HeapFloorAllocated() int64 {
	return heapFloorState.allocated.Load()
}

type gcSentinel struct{ _ *int }

// armHeapFloorWatch runs heapFloorAfterGC once after the next collection.
func armHeapFloorWatch() {
	runtime.SetFinalizer(&gcSentinel{}, func(*gcSentinel) { heapFloorAfterGC() })
}

func heapFloorAfterGC() {
	s := &heapFloorState
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counted.Store(int64(len(s.floor)))
	if s.floor == nil {
		return
	}
	if liveHeapBytes()-int64(len(s.floor)) > heapFloorReleaseLive {
		setHeapFloorLocked(0)
	}
	armHeapFloorWatch()
}

func liveHeapBytes() int64 {
	sample := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(sample)
	if sample[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(sample[0].Value.Uint64())
}
