package evaluator

import (
	"errors"

	"geblang/internal/runtime"
)

// detachedError marks a fault from a generator or task body, which ran on a child evaluator whose trace stops at its own root.
type detachedError struct {
	inner error
}

func (d detachedError) Error() string { return d.inner.Error() }
func (d detachedError) Unwrap() error { return d.inner }

func detached(err error) error {
	if err == nil {
		return nil
	}
	return detachedError{inner: err}
}

// withConsumerFrames appends the consuming code's frames to a detached fault's trace, as the VM does for its worker faults.
func (e *Evaluator) withConsumerFrames(err error, thrown runtime.Error) runtime.Error {
	var d detachedError
	if !errors.As(err, &d) || len(thrown.TraceFrames) == 0 {
		return thrown
	}
	outer, _, topLevel := e.captureFrames()
	frames := append(append([]runtime.StackFrame{}, thrown.TraceFrames...), outer...)
	if len(outer) > 0 {
		frames[len(thrown.TraceFrames)].CallLine = e.currentLine
	}
	thrown.TraceFrames = frames
	thrown.TopLevelLine = topLevel
	return thrown
}
