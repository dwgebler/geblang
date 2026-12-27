package runtime

import (
	"fmt"
	"sync/atomic"
)

// DefaultCallDepth is how deep calls may nest unless a lower limit is set at launch.
const DefaultCallDepth = 10000

var (
	callDepthLimit = DefaultCallDepth
	// taskLimit is the most tasks whose bodies may run at once, 0 for no limit.
	taskLimit    int64
	runningTasks atomic.Int64
)

// SetCallDepthLimit lowers the depth new runtimes start with. Call it before the program starts.
func SetCallDepthLimit(limit int) { callDepthLimit = limit }

// CallDepthLimit is the depth a new runtime starts with.
func CallDepthLimit() int { return callDepthLimit }

// SetTaskLimit limits how many tasks run at once. Call it before the program starts.
func SetTaskLimit(limit int64) { taskLimit = limit }

// TakeTaskSlot reserves a place for a task about to start, or returns a LimitError when all are taken.
func TakeTaskSlot() error {
	if taskLimit == 0 {
		return nil
	}
	if runningTasks.Add(1) <= taskLimit {
		return nil
	}
	runningTasks.Add(-1)
	return ClassifiedError{Class: "LimitError", Message: fmt.Sprintf("task limit reached (%d)", taskLimit)}
}

// ReturnTaskSlot gives the place back once no code of the task runs any more, before its result is published.
func ReturnTaskSlot() {
	if taskLimit != 0 {
		runningTasks.Add(-1)
	}
}
