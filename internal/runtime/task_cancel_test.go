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
