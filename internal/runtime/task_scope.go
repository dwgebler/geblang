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
	// bodyPipes maps the goroutine of a generator body to its pipe; a body that no task has started or stepped is not in it.
	bodyPipes  sync.Map
	boundPipes atomic.Int64
	// cancelledRunning counts cancelled tasks whose bodies are still running.
	cancelledRunning atomic.Int64
	// goroutineLookups counts GoroutineID calls.
	goroutineLookups atomic.Int64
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

// GoroutineLookups reports how often the program has asked for a goroutine's id.
func GoroutineLookups() int64 { return goroutineLookups.Load() }

// GoroutineID returns the calling goroutine's id, parsed from the stack header because Go does not export it. It walks the Go stack, so ordinary calls must not need it.
func GoroutineID() int64 {
	goroutineLookups.Add(1)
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

// CurrentTask returns the task whose body is running on the calling goroutine, or nil; a generator body runs for the task that is stepping or closing it.
func CurrentTask() *Task {
	if boundTasks.Load() == 0 {
		return nil
	}
	id := GoroutineID()
	if task, ok := goroutineTasks.Load(id); ok {
		return task.(*Task)
	}
	if boundPipes.Load() > 0 {
		if pipe, ok := bodyPipes.Load(id); ok {
			return pipe.(*GeneratorPipe).askStepper(CurrentTask)
		}
	}
	return nil
}

// OwningTask returns the task whose body is running on the calling goroutine, or in a generator body the one it had when this was first asked there.
func OwningTask() *Task {
	if boundTasks.Load() == 0 && boundPipes.Load() == 0 {
		return nil
	}
	id := GoroutineID()
	if task, ok := goroutineTasks.Load(id); ok {
		return task.(*Task)
	}
	if pipe, ok := bodyPipes.Load(id); ok {
		return pipe.(*GeneratorPipe).owningTask()
	}
	return nil
}

// AwaitTask waits for t, returning CancelledError early when the calling task is cancelled meanwhile.
func AwaitTask(t *Task) TaskResult {
	if t.Done() && CancelledRunning() == 0 {
		return t.Await()
	}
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

// SettleTasks waits for a task a built-in's callback returned, and for one that task returns, giving the final value.
func SettleTasks(value Value, err error) (Value, error) {
	for err == nil {
		task, ok := value.(*Task)
		if !ok {
			break
		}
		result := AwaitTask(task)
		if value, err = result.Value, result.Err; value == nil {
			value = Null{}
		}
	}
	return value, err
}

// SettleCall gives the final value of a call made on the calling goroutine: a task that already finished counts even when the caller was cancelled meanwhile.
func SettleCall(value Value, err error) (Value, error) {
	if task, ok := value.(*Task); ok && err == nil && task.Done() {
		result := task.Await()
		if value, err = result.Value, result.Err; value == nil {
			value = Null{}
		}
	}
	return SettleTasks(value, err)
}

// AwaitPlainValue is the cancellation check for awaiting a value that is not a task.
func AwaitPlainValue() error {
	if CancelledRunning() == 0 {
		return nil
	}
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
