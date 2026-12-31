package runtime

import (
	"errors"
	"testing"
)

func TestTaskCancelWinsOverBodyCompletingOnTheCancelSignal(t *testing.T) {
	for i := 0; i < 2000; i++ {
		task := NewTask()
		go func() {
			<-task.CancelChan()
			task.Complete(String{Value: "caught"}, nil)
		}()
		task.Cancel()
		if result := task.Await(); !errors.Is(result.Err, ErrTaskCancelled) {
			t.Fatalf("iteration %d: await returned %v, %v; want CancelledError", i, result.Value, result.Err)
		}
	}
}

func TestTaskCancel_BodyThatSeesTheCancelAndReturns_CannotReplaceTheResult(t *testing.T) {
	for i := 0; i < 3000; i++ {
		task := NewTask()
		returned := make(chan struct{})
		ready := make(chan struct{})
		go func() {
			defer close(returned)
			close(ready)
			for !task.Cancelled() {
			}
			task.Complete(String{Value: "caught"}, nil)
		}()
		<-ready

		task.Cancel()
		<-returned

		if result := task.Await(); result.Err != ErrTaskCancelled {
			t.Fatalf("run %d: awaiter got %v, %v; want the cancellation", i, result.Value, result.Err)
		}
	}
}
