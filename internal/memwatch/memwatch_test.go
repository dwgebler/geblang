package memwatch

import (
	"runtime"
	"testing"
	"time"
)

func TestSweeperThresholds(t *testing.T) {
	const th = 64 << 20
	cases := []struct {
		name   string
		m      runtime.MemStats
		last   uint64
		lastGC uint32
		want   bool
	}{
		{"stable, no slack", runtime.MemStats{HeapAlloc: 10 << 20, HeapIdle: 5 << 20, HeapReleased: 5 << 20}, 10 << 20, 0, false},
		{"grew past threshold", runtime.MemStats{HeapAlloc: 200 << 20}, 10 << 20, 0, true},
		{"unreturned slack past threshold", runtime.MemStats{HeapAlloc: 10 << 20, HeapIdle: 100 << 20, HeapReleased: 10 << 20}, 10 << 20, 0, true},
		{"small slack stays", runtime.MemStats{HeapAlloc: 10 << 20, HeapIdle: 12 << 20, HeapReleased: 10 << 20}, 10 << 20, 0, false},
		{"one collection is still quiet", runtime.MemStats{HeapAlloc: 10 << 20, HeapIdle: 100 << 20, HeapReleased: 10 << 20, NumGC: 8}, 10 << 20, 7, true},
		{"busy collecting waits", runtime.MemStats{HeapAlloc: 10 << 20, HeapIdle: 100 << 20, HeapReleased: 10 << 20, NumGC: 9}, 10 << 20, 7, false},
		{"busy growth waits", runtime.MemStats{HeapAlloc: 200 << 20, NumGC: 40}, 10 << 20, 7, false},
	}
	for _, c := range cases {
		s := sweeper{threshold: th, lastHeap: c.last, lastGC: c.lastGC}
		if got := s.due(c.m); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSweeperSettlesAfterBusyPeriod(t *testing.T) {
	s := sweeper{threshold: 64 << 20}
	quiet := runtime.MemStats{HeapAlloc: 10 << 20}
	tick := func(numGC uint32) bool {
		m := quiet
		m.NumGC = numGC
		due := s.due(m)
		if due {
			m.NumGC++
		}
		s.note(m)
		return due
	}
	if tick(0) {
		t.Fatal("an idle program with nothing to return swept")
	}
	if tick(30) {
		t.Fatal("a busy tick swept")
	}
	var got []bool
	gc := uint32(30)
	for range settleSweeps + 2 {
		got = append(got, tick(gc))
		gc = s.lastGC
	}
	for i, due := range got {
		if want := i < settleSweeps; due != want {
			t.Fatalf("quiet tick %d after a busy one: swept %v, want %v (%v)", i+1, due, want, got)
		}
	}
}

func TestLoadConfig(t *testing.T) {
	t.Setenv("GEBLANG_GC", "off")
	if _, ok := loadConfig(); ok {
		t.Error("GEBLANG_GC=off should disable the sweeper")
	}

	t.Setenv("GEBLANG_GC", "")
	t.Setenv("GEBLANG_GC_INTERVAL", "")
	t.Setenv("GEBLANG_GC_THRESHOLD_MB", "")
	c, ok := loadConfig()
	if !ok || c.interval != defaultInterval || c.threshold != defaultThreshold {
		t.Errorf("defaults: got %v/%d, want %v/%d", c.interval, c.threshold, defaultInterval, defaultThreshold)
	}

	t.Setenv("GEBLANG_GC_INTERVAL", "5s")
	t.Setenv("GEBLANG_GC_THRESHOLD_MB", "128")
	c, ok = loadConfig()
	if !ok {
		t.Fatal("default should be enabled")
	}
	if c.interval != 5*time.Second {
		t.Errorf("interval: got %v, want 5s", c.interval)
	}
	if c.threshold != 128<<20 {
		t.Errorf("threshold: got %d, want %d", c.threshold, 128<<20)
	}
}
