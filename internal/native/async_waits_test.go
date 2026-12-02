package native

import (
	"errors"
	"testing"
	"time"

	"geblang/internal/runtime"
)

func TestNativeWaitCancellationDoesNotAcquireOrCompleteTheResource(t *testing.T) {
	registry := NewBuiltinRegistry()
	for _, tc := range []struct{ name, new, hold, wait, release, try string }{
		{"mutex", "mutexNew", "mutexLock", "mutexLock", "mutexUnlock", "mutexTryLock"},
		{"reader", "rwmutexNew", "rwmutexLock", "rwmutexRLock", "rwmutexUnlock", "rwmutexTryLock"},
		{"writer", "rwmutexNew", "rwmutexLock", "rwmutexLock", "rwmutexUnlock", "rwmutexTryLock"},
		{"group", "waitgroupNew", "", "waitgroupWait", "waitgroupDone", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handle, err := registry.Call("async.sync", tc.new, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.hold != "" {
				_, err = registry.Call("async.sync", tc.hold, []runtime.Value{handle})
			} else {
				_, err = registry.Call("async.sync", "waitgroupAdd", []runtime.Value{handle, runtime.SmallInt{Value: 1}})
			}
			if err != nil {
				t.Fatal(err)
			}
			task := runtime.NewTask()
			entered := make(chan struct{})
			finished := make(chan error, 1)
			go func() {
				_, err := runtime.RunAsTask(task, func() (runtime.Value, error) {
					close(entered)
					return registry.Call("async.sync", tc.wait, []runtime.Value{handle})
				})
				finished <- err
			}()
			<-entered
			task.Cancel()
			select {
			case err := <-finished:
				if !errors.Is(err, runtime.ErrTaskCancelled) {
					t.Fatalf("wait error=%v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("cancelled wait did not stop while the resource remained held")
			}
			_, err = registry.Call("async.sync", tc.release, []runtime.Value{handle})
			if err != nil {
				t.Fatal(err)
			}
			if tc.try != "" {
				got, err := registry.Call("async.sync", tc.try, []runtime.Value{handle})
				if err != nil || got != (runtime.Bool{Value: true}) {
					t.Fatalf("abandoned waiter acquired lock: %v %v", got, err)
				}
				if _, err = registry.Call("async.sync", tc.release, []runtime.Value{handle}); err != nil {
					t.Fatal(err)
				}
			} else if _, err = registry.Call("async.sync", tc.wait, []runtime.Value{handle}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
