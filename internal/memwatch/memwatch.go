// Package memwatch returns freed heap to the OS on a cadence so a long-running server's RSS does not stay pinned at its burst high-water mark.
package memwatch

import (
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"time"
)

const (
	defaultInterval  = 10 * time.Second
	defaultThreshold = 16 << 20 // 16 MiB
	// busyGCs collections in one interval mark the program busy: a sweep would only return pages it is about to reuse.
	busyGCs = 2
	// settleSweeps quiet ticks after a busy one always sweep, so memory freed late (trimmed VM pools, pooled buffers) is returned too.
	settleSweeps = 3
)

var startOnce sync.Once

// Start launches the background sweeper once; no-op when disabled or for a short program that exits before the first tick.
func Start() {
	startOnce.Do(func() {
		if cfg, ok := loadConfig(); ok {
			go run(cfg)
		}
	})
}

type config struct {
	interval  time.Duration
	threshold uint64
}

func loadConfig() (config, bool) {
	switch os.Getenv("GEBLANG_GC") {
	case "off", "0", "false":
		return config{}, false
	}
	c := config{interval: defaultInterval, threshold: defaultThreshold}
	if v := os.Getenv("GEBLANG_GC_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			c.interval = d
		}
	}
	if v := os.Getenv("GEBLANG_GC_THRESHOLD_MB"); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil && n > 0 {
			c.threshold = n << 20
		}
	}
	return c, true
}

func run(c config) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	s := sweeper{threshold: c.threshold}
	var m runtime.MemStats
	for range ticker.C {
		runtime.ReadMemStats(&m)
		if s.due(m) {
			debug.FreeOSMemory()
			runtime.ReadMemStats(&m)
		}
		s.note(m)
	}
}

type sweeper struct {
	threshold uint64
	lastHeap  uint64
	lastGC    uint32
	settle    int
}

// due reports whether this tick sweeps: never while busy, on the quiet ticks right after a busy one, and otherwise after notable heap growth or while Go holds notable freed-but-unreturned memory.
func (s *sweeper) due(m runtime.MemStats) bool {
	if m.NumGC-s.lastGC >= busyGCs {
		s.settle = settleSweeps
		return false
	}
	if s.settle > 0 {
		s.settle--
		return true
	}
	grew := m.HeapAlloc > s.lastHeap+s.threshold
	slack := m.HeapIdle - m.HeapReleased
	return grew || slack > s.threshold
}

func (s *sweeper) note(m runtime.MemStats) {
	s.lastHeap, s.lastGC = m.HeapAlloc, m.NumGC
}
