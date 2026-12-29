package evaluator

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// httpResponseStreamHandle keeps a response body open for line-at-a-time reads (read() yields lines, null at EOF).
// httpResponseStreamHandle serialises reads per stream; closing takes only stateMu so it can interrupt a blocked read.
type httpResponseStreamHandle struct {
	resp          *http.Response
	reader        *bufio.Reader
	lines         *bufio.Reader
	charset       string
	readMu        sync.Mutex
	stateMu       sync.Mutex
	closed        bool
	lastEventID   string
	maxEventBytes int
}

const (
	defaultStreamIdleTimeoutMs = 300000
	defaultMaxSSEEventBytes    = 8 << 20
)

// streamLimitOption reads a non-negative int option; 0 disables the limit.
func streamLimitOption(opts runtime.Dict, key string, fallback int64, label string) (int64, error) {
	v, ok := dictField(opts, key)
	if !ok {
		return fallback, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s options.%s must be a non-negative int", label, key)
	}
	return n, nil
}

// textLines decodes the body for read(); events keep the raw reader, since server-sent events are always UTF-8.
func (h *httpResponseStreamHandle) textLines() *bufio.Reader {
	if h.lines != nil {
		return h.lines
	}
	h.lines = h.reader
	h.charset = native.ContentTypeCharset(h.resp.Header.Get("Content-Type"))
	if first, err := h.reader.Peek(1); err == nil && first[0] >= 0xEF {
		// Waiting for more bytes only when a mark may have begun keeps a slow first line prompt.
		head, _ := h.reader.Peek(2)
		if len(head) == 2 && head[0] == 0xEF {
			head, _ = h.reader.Peek(3)
		}
		if marked, size := native.BOMCharset(head); size > 0 {
			h.charset = marked
			_, _ = h.reader.Discard(size)
		}
	}
	if h.charset != "" && h.charset != "utf-8" {
		h.lines = bufio.NewReader(native.NewReceivedReader(h.reader, h.charset))
		h.charset = ""
	}
	return h.lines
}

// eventReader keeps read() and nextEvent() on one position once read() has buffered decoded text.
func (h *httpResponseStreamHandle) eventReader() *bufio.Reader {
	if h.lines != nil {
		return h.lines
	}
	return h.reader
}

func (h *httpResponseStreamHandle) closeBody() {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	if !h.closed {
		h.closed = true
		_ = h.resp.Body.Close()
	}
}

func (h *httpResponseStreamHandle) isClosed() bool {
	h.stateMu.Lock()
	defer h.stateMu.Unlock()
	return h.closed
}

// closeResponseStream closes the body and drops the handle so it is not retained for the program's life.
func (e *Evaluator) closeResponseStream(this *runtime.Instance, h *httpResponseStreamHandle) {
	h.closeBody()
	if id, ok := handleField(this, native.HTTPResponseHandle); ok {
		e.httpResponseStreamMu.Lock()
		delete(e.httpResponseStreams, id)
		e.httpResponseStreamMu.Unlock()
		e.releaseHandle(id)
	}
}

func (e *Evaluator) httpRequestStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	options, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s options must be dict", call.Callee.String())
	}
	if err := native.CheckOptionKeys(options, call.Callee.String(), httpStreamOptionKeys); err != nil {
		return nil, err
	}
	method, hasMethod, err := optionString(options, "method", call.Callee.String()+" options.method")
	if err != nil {
		return nil, err
	}
	if !hasMethod {
		method = "GET"
	}
	url, err := requiredURLOption(options, call.Callee.String())
	if err != nil {
		return nil, err
	}
	var bodyReader io.Reader
	if v, found := dictField(options, "body"); found {
		bodyReader, err = e.httpBodyReader(v, call.Callee.String())
		if err != nil {
			return nil, native.OptionValueError("%s", err.Error())
		}
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return nil, err
	}
	if hv, ok := dictField(options, "headers"); ok {
		if err := applyRequestHeaders(call.Callee.String(), req, hv); err != nil {
			return nil, native.OptionValueError("%s", err.Error())
		}
	}
	timeout := 0
	if v, ok := dictField(options, "timeoutMs"); ok {
		n, ok := native.AsInt64(v)
		if !ok {
			return nil, native.OptionValueError("%s options.timeoutMs must be int", call.Callee.String())
		}
		if n < 0 {
			return nil, native.OptionValueError("%s options.timeoutMs must be a non-negative int", call.Callee.String())
		}
		timeout = int(n)
	}
	applyDefaultUserAgent(req)
	client := streamingHTTPClient
	if timeout > 0 {
		client = newHTTPClient(time.Duration(timeout) * time.Millisecond)
	}
	client, err = httpClientWithRedirectOptions(client, options, call.Callee.String())
	if err != nil {
		return nil, err
	}
	if client, err = withRequestTLS(client, options, call.Callee.String()); err != nil {
		return nil, err
	}
	if client, err = withPrivateNetworkGuard(client, options, call.Callee.String()); err != nil {
		return nil, err
	}
	phase, err := parseHTTPPhaseTimeouts(options, call.Callee.String(), httpPhaseTimeouts{})
	if err != nil {
		return nil, err
	}
	idleMs, err := streamLimitOption(options, "idleTimeoutMs", defaultStreamIdleTimeoutMs, call.Callee.String())
	if err != nil {
		return nil, err
	}
	phase.idle = time.Duration(idleMs) * time.Millisecond
	maxEvent, err := streamLimitOption(options, "maxEventBytes", defaultMaxSSEEventBytes, call.Callee.String())
	if err != nil {
		return nil, err
	}
	ev := native.StartCapturedCall(native.CaptureHTTP)
	ev.SetRequest(req.Method, req.URL.String())
	resp, err := doWatchedHTTP(client, req, phase)
	if err == nil {
		ev.SetStatus(resp.StatusCode)
	}
	ev.Finish(err)
	if err != nil {
		return nil, err
	}
	handle := &httpResponseStreamHandle{resp: resp, reader: bufio.NewReader(resp.Body), maxEventBytes: int(maxEvent)}
	e.httpResponseStreamMu.Lock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.httpResponseStreams)[id] = handle
	e.httpResponseStreamMu.Unlock()
	return runtime.NewInstance(e.responseStreamClass(), map[string]runtime.Value{"handle": native.HTTPResponseHandle.Value(id)}), nil
}

func (e *Evaluator) responseStreamClass() *runtime.Class {
	if e.httpStreamRespClass != nil {
		return e.httpStreamRespClass
	}
	get := func(this *runtime.Instance) (*httpResponseStreamHandle, error) {
		id, ok := handleField(this, native.HTTPResponseHandle)
		if !ok {
			return nil, fmt.Errorf("invalid stream response handle")
		}
		e.httpResponseStreamMu.Lock()
		defer e.httpResponseStreamMu.Unlock()
		h, ok := e.httpResponseStreams[id]
		if !ok {
			return nil, fmt.Errorf("stream response handle not found")
		}
		return h, nil
	}
	cls := &runtime.Class{Name: "StreamResponse", Module: "http", Fields: []runtime.Field{{Name: "handle"}}, Methods: map[string][]runtime.Function{}}
	cls.Methods["read"] = []runtime.Function{{Name: "read", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return runtime.Null{}, nil
		}
		h.readMu.Lock()
		defer h.readMu.Unlock()
		if h.isClosed() {
			return runtime.Null{}, nil
		}
		line, rerr := readLineLimited(h.textLines(), maxNetworkLineBytes)
		if _, tooLong := rerr.(runtime.ClassifiedError); tooLong {
			e.closeResponseStream(this, h)
			return nil, rerr
		}
		if len(line) == 0 {
			e.closeResponseStream(this, h)
			if rerr == nil || errors.Is(rerr, io.EOF) {
				return runtime.Null{}, nil
			}
			// A non-EOF read error (connection drop mid-stream) must surface, not look like a clean end.
			return nil, fmt.Errorf("http stream read: %w", rerr)
		}
		if h.charset != "" && !utf8.ValidString(line) {
			line = native.DecodeCharset([]byte(line), h.charset)
		}
		return runtime.String{Value: strings.TrimRight(line, "\r\n")}, nil
	}}}
	cls.Methods["nextevent"] = []runtime.Function{{Name: "nextEvent", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return runtime.Null{}, nil
		}
		h.readMu.Lock()
		defer h.readMu.Unlock()
		if h.isClosed() {
			return runtime.Null{}, nil
		}
		ev, rerr := readSSEEvent(h.eventReader(), &h.lastEventID, h.maxEventBytes)
		if rerr != nil || ev == nil {
			e.closeResponseStream(this, h)
			if rerr != nil {
				return nil, rerr
			}
			return runtime.Null{}, nil
		}
		return orderedDict("event", runtime.String{Value: ev.event}, "data", runtime.String{Value: ev.data}, "id", runtime.String{Value: ev.id}), nil
	}}}
	cls.Methods["nextawsevent"] = []runtime.Function{{Name: "nextAwsEvent", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return runtime.Null{}, nil
		}
		h.readMu.Lock()
		defer h.readMu.Unlock()
		if h.isClosed() {
			return runtime.Null{}, nil
		}
		ev, rerr := readAWSEvent(h.reader)
		if rerr != nil || ev == nil {
			e.closeResponseStream(this, h)
			if rerr != nil {
				return nil, rerr
			}
			return runtime.Null{}, nil
		}
		return orderedDict("headers", ev.headers, "payload", runtime.Bytes{Value: ev.payload}), nil
	}}}
	cls.Methods["status"] = []runtime.Function{{Name: "status", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return nil, err
		}
		return runtime.NewInt64(int64(h.resp.StatusCode)), nil
	}}}
	cls.Methods["headers"] = []runtime.Function{{Name: "headers", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return nil, err
		}
		return receivedHeadersDict(h.resp.Header), nil
	}}}
	cls.Methods["headervalues"] = []runtime.Function{{Name: "headerValues", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("StreamResponse.headerValues expects one argument")
		}
		name, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("StreamResponse.headerValues name must be string")
		}
		h, err := get(this)
		if err != nil {
			return nil, err
		}
		return stringListValue(h.resp.Header.Values(name.Value)), nil
	}}}
	cls.Methods["done"] = []runtime.Function{{Name: "done", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return runtime.Bool{Value: true}, nil
		}
		return runtime.Bool{Value: h.isClosed()}, nil
	}}}
	cls.Methods["close"] = []runtime.Function{{Name: "close", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := get(this)
		if err != nil {
			return runtime.Null{}, nil
		}
		e.closeResponseStream(this, h)
		return runtime.Null{}, nil
	}}}
	e.httpStreamRespClass = cls
	return cls
}

// streamingHTTPClient bounds connecting and the response headers but not the body, which may stream indefinitely.
var streamingHTTPClient = func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = defaultHTTPClientTimeout
	return &http.Client{Transport: transport, CheckRedirect: safeRedirects}
}()
