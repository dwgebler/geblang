package evaluator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// httpPhaseTimeouts bound connecting and idle reading; zero disables a phase.
type httpPhaseTimeouts struct {
	connect time.Duration
	read    time.Duration
	idle    time.Duration
}

func (t httpPhaseTimeouts) active() bool { return t.connect > 0 || t.read > 0 || t.idle > 0 }

// bodyLimit picks the tighter of readTimeoutMs and the streamed-body idleTimeoutMs.
func (t httpPhaseTimeouts) bodyLimit() (time.Duration, string) {
	if t.idle > 0 && (t.read <= 0 || t.idle < t.read) {
		return t.idle, "idleTimeoutMs"
	}
	return t.read, "readTimeoutMs"
}

// parseHTTPPhaseTimeouts reads connectTimeoutMs / readTimeoutMs over base, so per-request keys override client defaults.
func parseHTTPPhaseTimeouts(opts runtime.Dict, label string, base httpPhaseTimeouts) (httpPhaseTimeouts, error) {
	out := base
	for _, field := range []struct {
		key    string
		target *time.Duration
	}{{"connectTimeoutMs", &out.connect}, {"readTimeoutMs", &out.read}} {
		v, ok := dictField(opts, field.key)
		if !ok {
			continue
		}
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return out, native.OptionValueError("%s options.%s must be a non-negative int", label, field.key)
		}
		*field.target = time.Duration(n) * time.Millisecond
	}
	return out, nil
}

type httpPhaseWatch struct {
	limits httpPhaseTimeouts
	host   string
	ctx    context.Context
	cancel context.CancelCauseFunc
	mu     sync.Mutex
	timer  *time.Timer
	gen    int
}

// watchHTTPPhases returns req bound to a context that a phase timer cancels with a TimeoutError cause.
func watchHTTPPhases(req *http.Request, limits httpPhaseTimeouts) (*http.Request, *httpPhaseWatch) {
	ctx, cancel := context.WithCancelCause(req.Context())
	w := &httpPhaseWatch{limits: limits, host: req.URL.Host, ctx: ctx, cancel: cancel}
	trace := &httptrace.ClientTrace{
		GetConn: func(string) {
			w.arm(limits.connect, "connectTimeoutMs", "while connecting to")
		},
		GotConn: func(httptrace.GotConnInfo) { w.disarm() },
		WroteRequest: func(httptrace.WroteRequestInfo) {
			w.arm(limits.read, "readTimeoutMs", "awaiting response headers from")
		},
	}
	return req.WithContext(httptrace.WithClientTrace(ctx, trace)), w
}

func (w *httpPhaseWatch) arm(limit time.Duration, option, phase string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.gen++
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if limit <= 0 {
		return
	}
	gen := w.gen
	msg := fmt.Sprintf("http %s (%v) exceeded %s %s", option, limit, phase, w.host)
	w.timer = time.AfterFunc(limit, func() {
		w.mu.Lock()
		current := w.gen == gen
		w.mu.Unlock()
		if current {
			w.cancel(runtime.ClassifiedError{Class: "TimeoutError", Message: msg})
		}
	})
}

func (w *httpPhaseWatch) disarm() { w.arm(0, "", "") }

func (w *httpPhaseWatch) finish() {
	w.disarm()
	w.cancel(nil)
}

// translate swaps the cancellation error for the phase TimeoutError that caused it.
func (w *httpPhaseWatch) translate(err error) error {
	if err == nil {
		return nil
	}
	var cause runtime.ClassifiedError
	if errors.As(context.Cause(w.ctx), &cause) {
		return cause
	}
	return err
}

// wrapBody re-arms the read timer around every body read and releases the watch on close.
func (w *httpPhaseWatch) wrapBody(resp *http.Response) {
	w.disarm()
	resp.Body = &httpPhaseBody{rc: resp.Body, w: w}
}

type httpPhaseBody struct {
	rc io.ReadCloser
	w  *httpPhaseWatch
}

func (b *httpPhaseBody) Read(p []byte) (int, error) {
	limit, option := b.w.limits.bodyLimit()
	b.w.arm(limit, option, "waiting for response body data from")
	n, err := b.rc.Read(p)
	b.w.disarm()
	if err != nil && !errors.Is(err, io.EOF) {
		err = b.w.translate(err)
	}
	return n, err
}

func (b *httpPhaseBody) Close() error {
	err := b.rc.Close()
	b.w.finish()
	return err
}

// doWatchedHTTP runs client.Do under the phase timeouts; the returned body keeps enforcing readTimeoutMs.
func doWatchedHTTP(client *http.Client, req *http.Request, limits httpPhaseTimeouts) (*http.Response, error) {
	if !limits.active() {
		return client.Do(req)
	}
	watched, w := watchHTTPPhases(req, limits)
	resp, err := client.Do(watched)
	if err != nil {
		err = w.translate(err)
		w.finish()
		return nil, err
	}
	w.wrapBody(resp)
	return resp, nil
}
