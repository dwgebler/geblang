package native

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"geblang/internal/runtime"
)

// CaptureKind selects which calls a capture records.
type CaptureKind int

const (
	CaptureDB CaptureKind = iota
	CaptureHTTP
)

// CaptureEventLimit bounds the events one capture keeps; later events are counted as dropped.
const CaptureEventLimit = 1000

// CaptureEvent is one recorded database or HTTP call.
type CaptureEvent struct {
	capture  *callCapture
	kind     CaptureKind
	started  time.Time
	duration time.Duration
	op       string
	sql      string
	params   runtime.Value
	method   string
	url      string
	status   int64
	rows     int64
	errText  string
	hasError bool
}

type callCapture struct {
	db, http bool
	mu       sync.Mutex
	events   []*CaptureEvent
	dropped  int64
}

var (
	activeCaptures  atomic.Int64
	captureMu       sync.Mutex
	captureStacks   = map[int64][]*callCapture{}
	captureOptsKeys = []string{"db", "http"}
)

// StartCapturedCall returns a new event in the calling goroutine's innermost capture, or nil when kind is not being captured.
func StartCapturedCall(kind CaptureKind) *CaptureEvent {
	if activeCaptures.Load() == 0 {
		return nil
	}
	gid := runtime.GoroutineID()
	captureMu.Lock()
	stack := captureStacks[gid]
	captureMu.Unlock()
	if len(stack) == 0 {
		return nil
	}
	c := stack[len(stack)-1]
	if (kind == CaptureDB && !c.db) || (kind == CaptureHTTP && !c.http) {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.events) >= CaptureEventLimit {
		c.dropped++
		return nil
	}
	ev := &CaptureEvent{capture: c, kind: kind, started: time.Now(), rows: -1, status: -1}
	c.events = append(c.events, ev)
	return ev
}

// SetQuery records a statement and the parameters as the program passed them.
func (ev *CaptureEvent) SetQuery(op, sql string, params []runtime.Value) {
	if ev == nil {
		return
	}
	var recorded runtime.Value
	if len(params) == 1 {
		switch p := params[0].(type) {
		case *runtime.List:
			recorded = &runtime.List{Elements: append([]runtime.Value(nil), p.Elements...)}
		case runtime.Dict:
			copied := runtime.NewDictHint(p.Len())
			for _, k := range p.OrderedKeys() {
				e, _ := p.GetEntry(k)
				copied.PutEntry(k, e)
			}
			recorded = copied
		}
	}
	if recorded == nil {
		recorded = &runtime.List{Elements: append([]runtime.Value{}, params...)}
	}
	ev.capture.mu.Lock()
	ev.op, ev.sql, ev.params = op, sql, recorded
	ev.capture.mu.Unlock()
}

// SetRequest records an outgoing HTTP request.
func (ev *CaptureEvent) SetRequest(method, url string) {
	if ev == nil {
		return
	}
	ev.capture.mu.Lock()
	ev.method, ev.url = method, url
	ev.capture.mu.Unlock()
}

// Finish stamps the call's duration and error.
func (ev *CaptureEvent) Finish(err error) {
	if ev == nil {
		return
	}
	d := time.Since(ev.started)
	ev.capture.mu.Lock()
	ev.duration = d
	if err != nil && !ev.hasError {
		ev.hasError, ev.errText = true, err.Error()
	}
	ev.capture.mu.Unlock()
}

// SetRows records affected or fetched rows.
func (ev *CaptureEvent) SetRows(n int64) {
	if ev == nil {
		return
	}
	ev.capture.mu.Lock()
	ev.rows = n
	ev.capture.mu.Unlock()
}

// SetStatus records an HTTP response status.
func (ev *CaptureEvent) SetStatus(status int) {
	if ev == nil {
		return
	}
	ev.capture.mu.Lock()
	ev.status = int64(status)
	ev.capture.mu.Unlock()
}

// SetError records an error raised after the call returned, such as while reading rows.
func (ev *CaptureEvent) SetError(err error) {
	if ev == nil || err == nil {
		return
	}
	ev.capture.mu.Lock()
	if !ev.hasError {
		ev.hasError, ev.errText = true, err.Error()
	}
	ev.capture.mu.Unlock()
}

func beginCapture(args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("profiler.beginCapture expects an optional options dict")
	}
	c := &callCapture{db: true, http: true}
	if len(args) == 1 {
		opts, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: "profiler.beginCapture options must be a dict"}
		}
		if err := CheckOptionKeys(opts, "profiler.beginCapture", captureOptsKeys); err != nil {
			return nil, err
		}
		for _, name := range captureOptsKeys {
			value, found := dictLookup(opts, name)
			if !found {
				continue
			}
			b, ok := value.(runtime.Bool)
			if !ok {
				return nil, OptionValueError("profiler.beginCapture option %q must be a bool", name)
			}
			if name == "db" {
				c.db = b.Value
			} else {
				c.http = b.Value
			}
		}
	}
	gid := runtime.GoroutineID()
	captureMu.Lock()
	captureStacks[gid] = append(captureStacks[gid], c)
	captureMu.Unlock()
	activeCaptures.Add(1)
	return runtime.Null{}, nil
}

func endCapture(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("profiler.endCapture expects no arguments")
	}
	gid := runtime.GoroutineID()
	captureMu.Lock()
	stack := captureStacks[gid]
	if len(stack) == 0 {
		captureMu.Unlock()
		return nil, runtime.ClassifiedError{Class: "RuntimeError", Message: "profiler.endCapture called with no active capture on this task"}
	}
	c := stack[len(stack)-1]
	if len(stack) == 1 {
		delete(captureStacks, gid)
	} else {
		stack[len(stack)-1] = nil
		captureStacks[gid] = stack[:len(stack)-1]
	}
	captureMu.Unlock()
	activeCaptures.Add(-1)

	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]runtime.Value, 0, len(c.events)+1)
	for _, ev := range c.events {
		out = append(out, ev.dict())
	}
	if c.dropped > 0 {
		out = append(out, orderedDict([]string{"kind", "dropped"}, []runtime.Value{runtime.String{Value: "overflow"}, runtime.NewInt64(c.dropped)}))
	}
	return &runtime.List{Elements: out}, nil
}

func captureDepth(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("profiler.captureDepth expects no arguments")
	}
	if activeCaptures.Load() == 0 {
		return runtime.NewInt64(0), nil
	}
	gid := runtime.GoroutineID()
	captureMu.Lock()
	n := len(captureStacks[gid])
	captureMu.Unlock()
	return runtime.NewInt64(int64(n)), nil
}

func (ev *CaptureEvent) dict() runtime.Value {
	errValue := runtime.Value(runtime.Null{})
	if ev.hasError {
		errValue = runtime.String{Value: ev.errText}
	}
	if ev.kind == CaptureDB {
		rows := runtime.Value(runtime.Null{})
		if ev.rows >= 0 {
			rows = runtime.NewInt64(ev.rows)
		}
		return orderedDict(
			[]string{"kind", "op", "sql", "params", "startNs", "durationNs", "rows", "error"},
			[]runtime.Value{runtime.String{Value: "db"}, runtime.String{Value: ev.op}, runtime.String{Value: ev.sql}, ev.params, ev.startNs(), runtime.NewInt64(ev.duration.Nanoseconds()), rows, errValue},
		)
	}
	status := runtime.Value(runtime.Null{})
	if ev.status >= 0 {
		status = runtime.NewInt64(ev.status)
	}
	return orderedDict(
		[]string{"kind", "method", "url", "status", "startNs", "durationNs", "error"},
		[]runtime.Value{runtime.String{Value: "http"}, runtime.String{Value: ev.method}, runtime.String{Value: ev.url}, status, ev.startNs(), runtime.NewInt64(ev.duration.Nanoseconds()), errValue},
	)
}

// startNs uses the time.monotonicNs clock so app timings compare directly.
func (ev *CaptureEvent) startNs() runtime.Value {
	return runtime.NewInt64(ev.started.Sub(monoClockStart).Nanoseconds())
}

func orderedDict(keys []string, values []runtime.Value) runtime.Dict {
	d := runtime.NewDictHint(len(keys))
	for i, k := range keys {
		key := runtime.String{Value: k}
		d.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: values[i]})
	}
	return d
}
