package runtime

import (
	"bytes"
	goruntime "runtime"
	"strconv"
	"sync"
	"sync/atomic"
)

var (
	goroutineTasks sync.Map
	boundTasks     atomic.Int64
	// cancelledRunning counts cancelled tasks whose bodies are still running.
	cancelledRunning atomic.Int64
	cancelMu         sync.Mutex
	cancelEpoch      uint64
	cancelSignal     = make(chan struct{})
)

// CancelledRunning reports how many cancelled tasks are still running their bodies; while zero no running code is in a cancelled task.
func CancelledRunning() int64 {
	return cancelledRunning.Load()
}

// CancelEpoch returns the count of cancellations so far and a channel closed at the next one.
func CancelEpoch() (uint64, <-chan struct{}) {
	cancelMu.Lock()
	defer cancelMu.Unlock()
	return cancelEpoch, cancelSignal
}

func announceCancel() {
	cancelMu.Lock()
	cancelEpoch++
	close(cancelSignal)
	cancelSignal = make(chan struct{})
	cancelMu.Unlock()
}

// GoroutineID returns the calling goroutine's id, parsed from the stack header because Go does not export it.
func GoroutineID() int64 {
	var buf [64]byte
	n := goruntime.Stack(buf[:], false)
	header := bytes.TrimPrefix(buf[:n], []byte("goroutine "))
	i := bytes.IndexByte(header, ' ')
	if i < 0 {
		return 0
	}
	id, err := strconv.ParseInt(string(header[:i]), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// RunAsTask runs body as task's body on the calling goroutine, so awaits inside it stop when task is cancelled.
func RunAsTask(task *Task, body func() (Value, error)) (Value, error) {
	id := GoroutineID()
	goroutineTasks.Store(id, task)
	boundTasks.Add(1)
	task.setRunning(true)
	defer func() {
		task.setRunning(false)
		goroutineTasks.Delete(id)
		boundTasks.Add(-1)
	}()
	return body()
}

// CurrentTask returns the task whose body is running on the calling goroutine, or nil.
func CurrentTask() *Task {
	if boundTasks.Load() == 0 {
		return nil
	}
	if task, ok := goroutineTasks.Load(GoroutineID()); ok {
		return task.(*Task)
	}
	return nil
}

// AwaitTask waits for t, returning CancelledError early when the calling task is cancelled meanwhile.
func AwaitTask(t *Task) TaskResult {
	current := CurrentTask()
	if current == nil || current == t {
		return t.Await()
	}
	if current.Cancelled() {
		return TaskResult{Value: Null{}, Err: ErrTaskCancelled}
	}
	select {
	case <-t.DoneChan():
		if current.Cancelled() {
			return TaskResult{Value: Null{}, Err: ErrTaskCancelled}
		}
		return t.Await()
	case <-current.CancelChan():
		return TaskResult{Value: Null{}, Err: ErrTaskCancelled}
	}
}

// AwaitPlainValue is the cancellation check for awaiting a value that is not a task.
func AwaitPlainValue() error {
	if current := CurrentTask(); current != nil && current.Cancelled() {
		return ErrTaskCancelled
	}
	return nil
}

// AwaitAll returns every task's value in order, or the first error to occur, cancelling the unfinished tasks.
func AwaitAll(tasks []*Task) ([]Value, error) {
	finished := make(chan int, len(tasks))
	for i, task := range tasks {
		go func(i int, task *Task) {
			<-task.DoneChan()
			finished <- i
		}(i, task)
	}
	results := make([]Value, len(tasks))
	for range tasks {
		i := <-finished
		result := tasks[i].Await()
		if result.Err != nil {
			for _, sibling := range tasks {
				if !sibling.Done() {
					sibling.Cancel()
				}
			}
			return nil, result.Err
		}
		results[i] = result.Value
	}
	return results, nil
}
