package evaluator

import (
	"errors"

	"geblang/internal/runtime"
)

// fault records line for an untraced error unless an inner expression already did, matching the VM's per-instruction line.
func (e *Evaluator) fault(line int, err error) error {
	if e.faultLine == 0 {
		e.noteFault(line, err)
	}
	return err
}

func (e *Evaluator) noteFault(line int, err error) {
	var thrown thrownError
	if errors.As(err, &thrown) || errors.Is(err, ErrDebugEvaluationCancelled) {
		return
	}
	e.faultLine = line
}

func (e *Evaluator) stampLine(line int) {
	if line > 0 {
		e.currentLine = line
	}
}

// traceRaw turns an untraced fault into a traced error at the recorded fault line.
func (e *Evaluator) traceRaw(err error) runtime.Error {
	if e.faultLine > 0 {
		e.currentLine = e.faultLine
	}
	e.faultLine = 0
	return e.withTrace(runtime.NewRecoverableError(err))
}
