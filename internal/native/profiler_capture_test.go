package native

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"geblang/internal/runtime"
)

func captureSQL(t *testing.T, events runtime.Value) []string {
	t.Helper()
	list, ok := events.(*runtime.List)
	if !ok {
		t.Fatalf("endCapture returned %T", events)
	}
	out := make([]string, 0, len(list.Elements))
	for _, item := range list.Elements {
		value, _ := dictLookup(item.(runtime.Dict), "sql")
		out = append(out, value.(runtime.String).Value)
	}
	return out
}

func TestCapture_ConcurrentGoroutines_SeeOnlyTheirOwnEvents(t *testing.T) {
	// Arrange
	const workers, calls = 8, 50
	raw := make([]runtime.Value, workers)
	var wg sync.WaitGroup

	// Act
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			if _, err := beginCapture(nil); err != nil {
				t.Error(err)
				return
			}
			for i := 0; i < calls; i++ {
				ev := StartCapturedCall(CaptureDB)
				ev.SetQuery("exec", fmt.Sprintf("w%d-%d", w, i), nil)
				ev.Finish(nil)
			}
			events, err := endCapture(nil)
			if err != nil {
				t.Error(err)
				return
			}
			raw[w] = events
		}(w)
	}
	wg.Wait()

	// Assert
	for w, events := range raw {
		got := captureSQL(t, events)
		if len(got) != calls {
			t.Fatalf("worker %d recorded %d events, want %d", w, len(got), calls)
		}
		for i, sql := range got {
			if want := fmt.Sprintf("w%d-%d", w, i); sql != want {
				t.Fatalf("worker %d event %d = %q, want %q", w, i, sql, want)
			}
		}
	}
	if n := activeCaptures.Load(); n != 0 {
		t.Fatalf("active captures after all ended = %d", n)
	}
	captureMu.Lock()
	left := len(captureStacks)
	captureMu.Unlock()
	if left != 0 {
		t.Fatalf("capture map keeps %d goroutine entries after all ended", left)
	}
}

func TestCapture_NoActiveCapture_ReturnsNilEvent(t *testing.T) {
	// Arrange
	done := make(chan *CaptureEvent)
	if _, err := beginCapture(nil); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = endCapture(nil) }()

	// Act
	go func() { done <- StartCapturedCall(CaptureHTTP) }()
	other := <-done

	// Assert
	if other != nil {
		t.Fatal("a goroutine without a capture got an event from another goroutine's capture")
	}
}

func TestCapture_NothingCapturing_ReturnsNilWithoutTakingTheLock(t *testing.T) {
	// Arrange
	if n := activeCaptures.Load(); n != 0 {
		t.Fatalf("precondition: %d captures active", n)
	}
	done := make(chan *CaptureEvent, 1)
	captureMu.Lock()

	// Act
	go func() { done <- StartCapturedCall(CaptureDB) }()
	var ev *CaptureEvent
	select {
	case ev = <-done:
	case <-time.After(5 * time.Second):
		captureMu.Unlock()
		t.Fatal("StartCapturedCall waited for the capture lock with no capture active")
	}
	captureMu.Unlock()

	// Assert
	if ev != nil {
		t.Fatal("event returned with no capture active")
	}
}

func depthNow(t *testing.T) int64 {
	t.Helper()
	v, err := captureDepth(nil)
	if err != nil {
		t.Fatal(err)
	}
	n, ok := AsInt64(v)
	if !ok {
		t.Fatalf("captureDepth returned %T", v)
	}
	return n
}

func TestCaptureDepth_PerGoroutine_CountsOnlyOwnCaptures(t *testing.T) {
	// Arrange
	const workers = 8
	var ready, release sync.WaitGroup
	ready.Add(workers)
	release.Add(1)
	got := make([][]int64, workers)
	var wg sync.WaitGroup

	// Act
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			seen := []int64{depthNow(t)}
			for i := 0; i <= w%3; i++ {
				if _, err := beginCapture(nil); err != nil {
					t.Error(err)
				}
			}
			ready.Done()
			release.Wait()
			seen = append(seen, depthNow(t))
			for i := 0; i <= w%3; i++ {
				if _, err := endCapture(nil); err != nil {
					t.Error(err)
				}
			}
			got[w] = append(seen, depthNow(t))
		}(w)
	}
	ready.Wait()
	mainDepth := depthNow(t)
	release.Done()
	wg.Wait()

	// Assert
	if mainDepth != 0 {
		t.Fatalf("test goroutine depth = %d while other goroutines capture", mainDepth)
	}
	for w, seen := range got {
		if want := []int64{0, int64(w%3 + 1), 0}; fmt.Sprint(seen) != fmt.Sprint(want) {
			t.Fatalf("worker %d depths = %v, want %v", w, seen, want)
		}
	}
}

func TestCaptureEvent_StartNs_UsesMonotonicNsClock(t *testing.T) {
	// Arrange
	before := time.Since(monoClockStart).Nanoseconds()
	if _, err := beginCapture(nil); err != nil {
		t.Fatal(err)
	}

	// Act
	ev := StartCapturedCall(CaptureDB)
	ev.Finish(nil)
	after := time.Since(monoClockStart).Nanoseconds()
	events, err := endCapture(nil)
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	start, _ := dictLookup(events.(*runtime.List).Elements[0].(runtime.Dict), "startNs")
	n, ok := AsInt64(start)
	if !ok {
		t.Fatalf("startNs is %T", start)
	}
	if n < before || n > after {
		t.Fatalf("startNs %d outside [%d, %d]", n, before, after)
	}
}
