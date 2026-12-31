package native

import (
	"errors"
	"testing"

	"geblang/internal/runtime"
)

func freeSyncWaits(t *testing.T) map[string]func() error {
	t.Helper()
	registry := NewRegistry()
	registerAsyncSyncSemaphore(registry)
	semaphore, err := registry.CallKey("async.sync.semaphoreNew", []runtime.Value{runtime.NewInt64(1)})
	if err != nil {
		t.Fatal(err)
	}
	mutex, shared, group := newCancellableLock(), newCancellableLock(), newCancellableWaitGroup()
	return map[string]func() error{
		"mutex":      func() error { return mutex.lock(false) },
		"read lock":  func() error { return shared.lock(true) },
		"wait group": group.wait,
		"semaphore": func() error {
			_, err := registry.CallKey("async.sync.semaphoreAcquire", []runtime.Value{semaphore})
			return err
		},
	}
}

func TestSyncWaits_FreeAndNothingCancelled_DoNotIdentifyTheGoroutine(t *testing.T) {
	for name, wait := range freeSyncWaits(t) {
		t.Run(name, func(t *testing.T) {
			_, err := runtime.RunAsTask(runtime.NewTask(), func() (runtime.Value, error) {
				before := runtime.GoroutineLookups()
				waitErr := wait()
				if looked := runtime.GoroutineLookups() - before; looked != 0 {
					t.Errorf("%d goroutine lookups, want 0", looked)
				}
				return runtime.Null{}, waitErr
			})

			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSyncWaits_CancelledTask_AreRefusedEvenWhenFree(t *testing.T) {
	for name, wait := range freeSyncWaits(t) {
		t.Run(name, func(t *testing.T) {
			current := runtime.NewTask()

			_, err := runtime.RunAsTask(current, func() (runtime.Value, error) {
				current.Cancel()
				return runtime.Null{}, wait()
			})

			if !errors.Is(err, runtime.ErrTaskCancelled) {
				t.Fatalf("got %v, want the task cancelled", err)
			}
		})
	}
}
