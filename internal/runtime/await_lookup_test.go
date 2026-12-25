package runtime

import "testing"

func TestAwait_NothingToWaitForAndNothingCancelled_DoesNotIdentifyTheGoroutine(t *testing.T) {
	done := NewTask()
	done.Complete(NewInt64(7), nil)
	var settled TaskResult
	var plain error

	_, err := RunAsTask(NewTask(), func() (Value, error) {
		before := GoroutineLookups()
		settled, plain = AwaitTask(done), AwaitPlainValue()
		if looked := GoroutineLookups() - before; looked != 0 {
			t.Fatalf("%d goroutine lookups, want 0", looked)
		}
		return Null{}, nil
	})

	if err != nil || plain != nil || settled.Err != nil || settled.Value.Inspect() != "7" {
		t.Fatalf("task %v, plain value %v, settled %v, %v", err, plain, settled.Value, settled.Err)
	}
}

func TestAwait_CancelledTask_StopsAtADoneTaskAndAPlainValue(t *testing.T) {
	done, current := NewTask(), NewTask()
	done.Complete(NewInt64(7), nil)
	var settled TaskResult
	var plain error

	_, _ = RunAsTask(current, func() (Value, error) {
		current.Cancel()
		settled, plain = AwaitTask(done), AwaitPlainValue()
		return Null{}, nil
	})

	if settled.Err != ErrTaskCancelled || plain != ErrTaskCancelled {
		t.Fatalf("done task %v, plain value %v; want both cancelled", settled.Err, plain)
	}
}
