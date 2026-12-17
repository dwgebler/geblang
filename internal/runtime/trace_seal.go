package runtime

import "sync/atomic"

var traceBodyIDs atomic.Uint64

// NextTraceBody names a detached body (task, generator, callback run) for rethrow tracking.
func NextTraceBody() uint64 { return traceBodyIDs.Add(1) }

// TraceSealed reports a trace that boundaries must no longer extend.
func (v Error) TraceSealed() bool { return v.traceSealed }

// SealOnCatch fixes a trace that reaches the top level; an open one is tied to the body that caught it.
func (v *Error) SealOnCatch(body uint64) {
	if v.traceSealed {
		return
	}
	if v.TopLevelLine != 0 {
		v.traceSealed = true
		return
	}
	v.traceBody = body + 1
}

// SealOnRethrow fixes an open trace thrown again outside the body that caught it.
func (v *Error) SealOnRethrow(body uint64, complete bool) {
	if v.traceSealed || !v.HasStackTrace() {
		return
	}
	if complete || (v.traceBody != 0 && v.traceBody != body+1) {
		v.traceSealed = true
	}
}
