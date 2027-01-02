package evaluator

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"golang.org/x/net/http/httpguts"

	"geblang/internal/ast"
	"geblang/internal/concurrent"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// serverErrorLog builds the *log.Logger assigned to http.Server.ErrorLog.
// net/http logs connection-level failures (TLS handshakes, malformed
// requests) there; these happen before any handler and cannot be turned into
// catchable Geblang errors. Default is quiet (discarded). When opts carries an
// onError callable, each message is forwarded to it instead.
func (e *Evaluator) serverErrorLog(opts runtime.Value, label string) (*log.Logger, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return log.New(e.stderr, label+": ", 0), nil
	}
	v, ok := dictField(dict, "onError")
	if !ok {
		return log.New(e.stderr, label+": ", 0), nil
	}
	fn, ok := callbackFunction(v)
	if !ok {
		return nil, native.OptionValueError("%s opts.onError must be a function", label)
	}
	return log.New(&serverErrorWriter{e: e, fn: fn}, "", 0), nil
}

// serverErrorWriter forwards each net/http ErrorLog line to a Geblang
// callback. Callback failures are swallowed: this is a logging sink, not a
// request path, and a panic here would otherwise take down the server.
type serverErrorWriter struct {
	e  *Evaluator
	fn runtime.Function
}

// runsProgramCallbacks reports whether the server's error log calls program code, which runs on server goroutines even when requests are isolated.
func runsProgramCallbacks(errLog *log.Logger) bool {
	_, ok := errLog.Writer().(*serverErrorWriter)
	return ok
}

func (w *serverErrorWriter) Write(p []byte) (int, error) {
	msg := strings.TrimRight(string(p), "\n")
	defer func() { _ = recover() }()
	runtime.AsyncEnter()
	defer runtime.AsyncLeave()
	ev, fn := w.e.programCallbackEvaluator(w.fn)
	if ev != w.e {
		defer ev.Cleanup()
		defer ev.startDebugThread("server error log")()
	}
	_, _ = ev.applyCallback(fn, []runtime.Value{runtime.String{Value: msg}})
	return len(p), nil
}

func (e *Evaluator) httpServe(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("%s expects address, handler, and optional opts", call.Callee.String())
	}
	addr, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s address must be string", call.Callee.String())
	}
	handler, ok := e.requestHandler(args[1])
	if !ok {
		return nil, native.OptionValueError("%s handler must be a function", call.Callee.String())
	}
	pool, err := serverPoolFromArgs(args, 2, call.Callee.String())
	if err != nil {
		return nil, err
	}
	var serverOpts runtime.Value = runtime.Null{}
	if len(args) >= 3 {
		serverOpts = args[2]
		if err := native.CheckOptionKeys(serverOpts.(runtime.Dict), call.Callee.String(), httpServerOptionKeys); err != nil {
			return nil, err
		}
	}
	tlsCfg, _, err := buildHTTPServerTLSConfig(serverOpts, addr.Value, call.Callee.String())
	if err != nil {
		return nil, err
	}
	tp, err := parseTrustedProxies(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	errLog, err := e.serverErrorLog(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxBody, err := parseMaxBodyBytes(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	debug, err := parseDebugFlag(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	share, err := parseShareHandler(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	timeouts, err := parseServerTimeouts(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	wsOpts, err := parseWebSocketOptions(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	blocklist, err := parseIPBlocklist(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxConns, err := parseMaxConnections(serverOpts, call.Callee.String(), 0)
	if err != nil {
		return nil, err
	}
	proxyHeaders, err := parseTrustedHeaders(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxBodyValues, err := parseMaxBodyValues(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxStreams, err := parseMaxStreams(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	limits := handlerLimits{bodyTimeout: timeouts.body, writeTimeout: timeouts.write, ws: wsOpts, blocklist: blocklist, logTraces: envDebugEnabled(), maxBodyValues: maxBodyValues, proxyHeaders: proxyHeaders}
	if maxStreams > 0 {
		limits.streams = make(chan struct{}, maxStreams)
	}
	server := &http.Server{
		Addr:     addr.Value,
		Handler:  e.httpHandler(handler, pool, tp, maxBody, debug, share, limits),
		ErrorLog: errLog,
	}
	timeouts.apply(server)
	listenAddr := addr.Value
	if listenAddr == "" {
		listenAddr = ":http"
		if tlsCfg != nil {
			listenAddr = ":https"
		}
	}
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, err
	}
	native.ShrinkHeapFloorForServer()
	listener = withConnLimit(withIPBlocklist(listener, blocklist), maxConns)
	if !share {
		runtime.BeginIsolation()
		defer runtime.EndIsolation()
	}
	if share || runsProgramCallbacks(errLog) {
		runtime.AsyncEnter()
		defer runtime.AsyncLeave()
	}
	if tlsCfg != nil {
		server.TLSConfig = tlsCfg
		err = server.ServeTLS(listener, "", "")
	} else {
		err = server.Serve(listener)
	}
	if err != nil && err != http.ErrServerClosed {
		return nil, err
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) httpListen(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 && len(args) != 3 {
		return nil, fmt.Errorf("%s expects address, handler, and optional opts", call.Callee.String())
	}
	addr, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s address must be string", call.Callee.String())
	}
	handler, ok := e.requestHandler(args[1])
	if !ok {
		return nil, native.OptionValueError("%s handler must be a function", call.Callee.String())
	}
	pool, err := serverPoolFromArgs(args, 2, call.Callee.String())
	if err != nil {
		return nil, err
	}
	var serverOpts runtime.Value = runtime.Null{}
	if len(args) >= 3 {
		serverOpts = args[2]
		if err := native.CheckOptionKeys(serverOpts.(runtime.Dict), call.Callee.String(), httpServerOptionKeys); err != nil {
			return nil, err
		}
	}
	tlsCfg, certPEM, err := buildHTTPServerTLSConfig(serverOpts, addr.Value, call.Callee.String())
	if err != nil {
		return nil, err
	}
	tp, err := parseTrustedProxies(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	errLog, err := e.serverErrorLog(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxBody, err := parseMaxBodyBytes(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	debug, err := parseDebugFlag(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	share, err := parseShareHandler(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	timeouts, err := parseServerTimeouts(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	wsOpts, err := parseWebSocketOptions(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	blocklist, err := parseIPBlocklist(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxConns, err := parseMaxConnections(serverOpts, call.Callee.String(), 0)
	if err != nil {
		return nil, err
	}
	proxyHeaders, err := parseTrustedHeaders(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxBodyValues, err := parseMaxBodyValues(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxStreams, err := parseMaxStreams(serverOpts, call.Callee.String())
	if err != nil {
		return nil, err
	}
	limits := handlerLimits{bodyTimeout: timeouts.body, writeTimeout: timeouts.write, ws: wsOpts, blocklist: blocklist, logTraces: envDebugEnabled(), maxBodyValues: maxBodyValues, proxyHeaders: proxyHeaders}
	if maxStreams > 0 {
		limits.streams = make(chan struct{}, maxStreams)
	}
	listener, err := net.Listen("tcp", addr.Value)
	if err != nil {
		return nil, err
	}
	native.ShrinkHeapFloorForServer()
	listener = withConnLimit(withIPBlocklist(listener, blocklist), maxConns)
	limits.inflight = newServerInflight()
	server := &http.Server{Handler: limits.inflight.wrap(e.httpHandler(handler, pool, tp, maxBody, debug, share, limits)), ErrorLog: errLog}
	timeouts.apply(server)
	closeUnstartedConnsOnShutdown(server)
	handle := &httpServerHandle{server: server, listener: listener, done: make(chan error, 1), stopped: make(chan struct{}), pool: pool, certPEM: certPEM, inflight: limits.inflight}
	e.httpServerMu.Lock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.httpServers)[id] = handle
	e.httpServerMu.Unlock()
	locking := share || runsProgramCallbacks(errLog)
	if !share {
		runtime.BeginIsolation()
	}
	if locking {
		runtime.AsyncEnter()
	}
	go func() {
		if !share {
			defer runtime.EndIsolation()
		}
		if locking {
			defer runtime.AsyncLeave()
		}
		var err error
		if tlsCfg != nil {
			server.TLSConfig = tlsCfg
			err = server.ServeTLS(listener, "", "")
		} else {
			err = server.Serve(listener)
		}
		if err == http.ErrServerClosed {
			err = nil
		} else {
			handle.finishStop(err)
		}
		handle.done <- err
		close(handle.done)
	}()
	return native.HTTPServerHandle.Value(id), nil
}

// serverPoolFromArgs pulls the maxConcurrent/queueSize/onOverload
// dict at args[optsIndex] (if present) and returns a configured
// pool. Nil pool means unbounded.
func serverPoolFromArgs(args []runtime.Value, optsIndex int, label string) (*concurrent.Pool, error) {
	if len(args) <= optsIndex {
		return nil, nil
	}
	opts, ok := args[optsIndex].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s opts must be dict", label)
	}
	maxConcurrent := 0
	if v, ok := dictField(opts, "maxConcurrent"); ok {
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return nil, native.OptionValueError("%s opts.maxConcurrent must be a non-negative int", label)
		}
		maxConcurrent = int(n)
	}
	queueSize := 0
	if v, ok := dictField(opts, "queueSize"); ok {
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return nil, native.OptionValueError("%s opts.queueSize must be a non-negative int", label)
		}
		queueSize = int(n)
	}
	policy := concurrent.Reject
	if v, ok := dictField(opts, "onOverload"); ok {
		s, ok := v.(runtime.String)
		if !ok {
			return nil, native.OptionValueError("%s opts.onOverload must be string", label)
		}
		switch s.Value {
		case "reject", "wait", "drop":
			policy = concurrent.ParsePolicy(s.Value)
		default:
			return nil, native.OptionValueError("%s opts.onOverload must be \"reject\", \"wait\", or \"drop\"", label)
		}
	}
	if maxConcurrent == 0 && queueSize == 0 {
		return nil, nil
	}
	return concurrent.NewPool(maxConcurrent, queueSize, policy), nil
}

func (e *Evaluator) httpServerStats(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	handle, err := e.httpServerHandle(args[0])
	if err != nil {
		return nil, err
	}
	return poolStatsDict(handle.pool), nil
}

func (e *Evaluator) netServerStats(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	id, err := native.NetServerHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	e.netServerMu.Lock()
	server, ok := e.netServers[id]
	e.netServerMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown net server handle %d", id)
	}
	return poolStatsDict(server.pool), nil
}

func poolStatsDict(pool *concurrent.Pool) runtime.Value {
	stats := pool.Stats()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "active", runtime.NewInt64(stats.Active))
	putDict(entries, "queued", runtime.NewInt64(stats.Queued))
	putDict(entries, "rejected", runtime.NewInt64(stats.Rejected))
	putDict(entries, "maxConcurrent", runtime.NewInt64(stats.MaxConcurrent))
	return runtime.DictFromEntries(entries, nil)
}

func (e *Evaluator) httpServerAddr(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	handle, err := e.httpServerHandle(args[0])
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: handle.listener.Addr().String()}, nil
}

func (e *Evaluator) httpServerCert(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	handle, err := e.httpServerHandle(args[0])
	if err != nil {
		return nil, err
	}
	if len(handle.certPEM) == 0 {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: string(handle.certPEM)}, nil
}

func (e *Evaluator) httpClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	id, err := native.HTTPServerHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	handle, owner := e.beginHTTPServerStop(id)
	if handle == nil {
		return runtime.Null{}, nil
	}
	if !owner {
		return runtime.Null{}, handle.server.Close()
	}
	defer e.endHTTPServerStop(id, handle)
	return runtime.Null{}, closeHTTPServerHandle(handle)
}

func (e *Evaluator) httpShutdown(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects server handle and optional timeoutMs", call.Callee.String())
	}
	id, err := native.HTTPServerHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	timeout := int64(5000)
	if len(args) == 2 {
		timeout, err = rawInt64(args[1], "timeoutMs")
		if err != nil {
			return nil, err
		}
		if timeout < 0 {
			return nil, native.OptionValueError("%s timeoutMs must be non-negative", call.Callee.String())
		}
	}
	handle, owner := e.beginHTTPServerStop(id)
	if handle == nil {
		return runtime.Null{}, nil
	}
	if owner {
		defer e.endHTTPServerStop(id, handle)
	}
	ctx := context.Background()
	var cancel context.CancelFunc
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		defer cancel()
	}
	if !owner {
		select {
		case <-handle.stopped:
			return runtime.Null{}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := handle.server.Shutdown(ctx); err != nil {
		return nil, err
	}
	if err := waitHTTPServerDone(handle); err != nil {
		return nil, err
	}
	return runtime.Null{}, nil
}

// httpWait blocks until the server behind the handle has stopped
// (close or shutdown from anywhere, including a signal handler).
// Unknown handles return immediately: the server is already gone.
func (e *Evaluator) httpWait(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a server handle", call.Callee.String())
	}
	id, err := native.HTTPServerHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	e.httpServerMu.Lock()
	handle, ok := e.httpServers[id]
	if !ok {
		handle, ok = e.httpStopping[id]
	}
	e.httpServerMu.Unlock()
	if !ok {
		return runtime.Null{}, nil
	}
	<-handle.stopped
	if handle.stopErr != nil {
		return nil, handle.stopErr
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) httpServerHandle(value runtime.Value) (*httpServerHandle, error) {
	id, err := native.HTTPServerHandle.ID(value)
	if err != nil {
		return nil, err
	}
	e.httpServerMu.Lock()
	handle, ok := e.httpServers[id]
	e.httpServerMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown http server handle %d", id)
	}
	return handle, nil
}

func (e *Evaluator) takeHTTPServerHandle(id int64) (*httpServerHandle, bool) {
	e.httpServerMu.Lock()
	handle, ok := e.httpServers[id]
	if ok {
		delete(e.httpServers, id)
		e.releaseHandle(id)
	}
	e.httpServerMu.Unlock()
	if ok {
		return handle, true
	}
	return nil, false
}

// beginHTTPServerStop takes the handle out of use for a stop; owner is false when another call is already stopping the server.
func (e *Evaluator) beginHTTPServerStop(id int64) (handle *httpServerHandle, owner bool) {
	e.httpServerMu.Lock()
	defer e.httpServerMu.Unlock()
	if handle, ok := e.httpServers[id]; ok {
		delete(e.httpServers, id)
		e.releaseHandle(id)
		ensureMap(&e.httpStopping)[id] = handle
		return handle, true
	}
	return e.httpStopping[id], false
}

func (e *Evaluator) endHTTPServerStop(id int64, handle *httpServerHandle) {
	handle.finishStop(nil)
	e.httpServerMu.Lock()
	delete(e.httpStopping, id)
	e.httpServerMu.Unlock()
}

func (h *httpServerHandle) finishStop(err error) {
	h.stopOnce.Do(func() {
		h.stopErr = err
		close(h.stopped)
	})
}

func closeHTTPServerHandle(handle *httpServerHandle) error {
	if handle == nil || handle.server == nil {
		return nil
	}
	defer handle.finishStop(nil)
	if err := handle.server.Close(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return waitHTTPServerDone(handle)
}

func waitHTTPServerDone(handle *httpServerHandle) error {
	if handle == nil || handle.done == nil {
		return nil
	}
	err, ok := <-handle.done
	if !ok {
		return nil
	}
	return err
}

// handlerLimits are the per-request limits a server applies to each connection it hands a handler.
type handlerLimits struct {
	bodyTimeout   time.Duration
	writeTimeout  time.Duration
	ws            wsOptions
	blocklist     *ipSet
	logTraces     bool
	maxBodyValues int64
	proxyHeaders  []string
	streams       chan struct{}
	inflight      *serverInflight
}

func (e *Evaluator) httpHandler(handler runtime.Function, pool *concurrent.Pool, tp *trustedProxies, maxBody int64, debug bool, shareHandler bool, limits handlerLimits) http.Handler {
	bodyTimeout := limits.bodyTimeout
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(limits.proxyHeaders) > 0 && !viaTrustedProxy(r, tp) {
			for _, name := range limits.proxyHeaders {
				r.Header.Del(name)
			}
		}
		// Re-checked per request so a kept-alive connection, or a client behind a trusted proxy, is dropped before its body is read.
		if limits.blocklist != nil {
			if _, _, clientIP := resolveRequestMeta(r, tp); limits.blocklist.dropsHost(clientIP) {
				dropConnection(w)
				return
			}
		}
		if encodedPathEscapesRoute(clientRawPath(r.URL)) || strings.Contains(r.URL.Path, `\`) {
			http.Error(w, "invalid request path", http.StatusBadRequest)
			return
		}
		if maxBody > 0 {
			if r.ContentLength > maxBody {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}
		// The slot is taken before the body is read so maxConcurrent also bounds buffered request bodies.
		releaseSlot := func() {}
		if pool != nil && !pool.IsUnbounded() {
			if err := pool.Acquire(r.Context()); err != nil {
				switch pool.Policy() {
				case concurrent.Drop:
					if hijacker, ok := w.(http.Hijacker); ok {
						if conn, _, hErr := hijacker.Hijack(); hErr == nil {
							_ = conn.Close()
							return
						}
					}
					w.WriteHeader(http.StatusServiceUnavailable)
				default:
					// Closing skips the net/http drain of an unread body, which a slow client could stall.
					if r.ContentLength != 0 {
						w.Header().Set("Connection", "close")
					}
					http.Error(w, "server at capacity", http.StatusServiceUnavailable)
				}
				return
			}
			var once sync.Once
			releaseSlot = func() { once.Do(pool.Release) }
			defer releaseSlot()
		}
		// The deadline covers only this read, so streaming responses and upgraded connections are not cut off.
		readDeadline := http.NewResponseController(w)
		if bodyTimeout > 0 {
			_ = readDeadline.SetReadDeadline(time.Now().Add(bodyTimeout))
		}
		body, err := io.ReadAll(r.Body)
		// A failed read keeps its deadline so net/http's drain of the unread body cannot block on the same client.
		if bodyTimeout > 0 && err == nil {
			_ = readDeadline.SetReadDeadline(time.Time{})
		}
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				w.Header().Set("Connection", "close")
				http.Error(w, "request body read timed out", http.StatusRequestTimeout)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if shareHandler {
			// Shared handlers write program state concurrently; graceful shutdown can outlive Serve.
			runtime.AsyncEnter()
			defer runtime.AsyncLeave()
		}
		scope, end := e.openHTTPRequest(shareHandler)
		// A stream or WebSocket callback continues the request; any other response ends it before the client gets it.
		defer end()
		response, err := scope.callHTTPHandler(handler, r, body, tp, shareHandler, limits.maxBodyValues)
		longLived := err == nil && isLongLivedResponse(response)
		if !longLived {
			end()
		}
		if err != nil {
			headline, rendered := serveErrorParts(err)
			if debug {
				fmt.Fprintln(e.stderr, rendered)
				http.Error(w, rendered, http.StatusInternalServerError)
			} else if limits.logTraces {
				fmt.Fprintln(e.stderr, rendered)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			} else {
				fmt.Fprintf(e.stderr, "http.serve: handler error: %s\n", headline)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
			return
		}
		if longLived {
			// A stream or WebSocket gives its maxConcurrent slot back and counts against maxStreams instead.
			releaseSlot()
			if limits.streams != nil {
				select {
				case limits.streams <- struct{}{}:
					defer func() { <-limits.streams }()
				default:
					http.Error(w, "server at capacity", http.StatusServiceUnavailable)
					return
				}
			}
		}
		scope.writeHTTPResponse(w, r, response, limits)
	})
}

func isLongLivedResponse(response runtime.Value) bool {
	if _, ok := streamResponseHandler(response); ok {
		return true
	}
	_, ok := websocketResponseHandler(response)
	return ok
}

const defaultMaxStreams = 10000

// parseMaxStreams reads opts.maxStreams, the cap on open stream and WebSocket responses; 0 means unlimited.
func parseMaxStreams(opts runtime.Value, label string) (int, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return defaultMaxStreams, nil
	}
	v, ok := dictField(dict, "maxStreams")
	if !ok {
		return defaultMaxStreams, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s opts.maxStreams must be a non-negative int", label)
	}
	return int(n), nil
}

// openHTTPRequest opens the scope one request runs in and returns it with the function that ends the request.
func (e *Evaluator) openHTTPRequest(shareHandler bool) (*Evaluator, func()) {
	// Per-request isolation: a child evaluator isolates eval-side dispatch state; an eval handler is also deep-cloned (shareHandler opts out; a VM handler is a trampoline that isolates itself).
	if !shareHandler {
		runtime.BeginIsolation()
	}
	child := e.entryScope(shareHandler)
	return child, sync.OnceFunc(func() {
		if !shareHandler {
			defer runtime.EndIsolation()
		}
		_ = child.Cleanup()
	})
}

// callHTTPHandler runs handler for a request from the request's scope.
func (e *Evaluator) callHTTPHandler(handler runtime.Function, request *http.Request, body []byte, tp *trustedProxies, shareHandler bool, maxBodyValues int64) (runtime.Value, error) {
	if e.debug != nil {
		defer e.startDebugThread("request " + request.Method + " " + request.URL.Path)()
	}
	callbackHandler := handler
	if isolatesHere(handler) && !shareHandler {
		callbackHandler = cmp.Or(e.parent, e).isolateHandler(e, handler)
	}
	requestArg, err := e.httpRequestArgument(callbackHandler, request, body, tp, maxBodyValues)
	if err != nil {
		return nil, err
	}
	return e.applyCallback(callbackHandler, []runtime.Value{requestArg})
}

// requestIsolation is one isolated request's view of program state: program modules and functions declared in them are copied on first use, all through one cloner.
type requestIsolation struct {
	cloner  *runtime.RequestCloner
	modules map[string]*runtime.Module
	roots   map[*runtime.Environment]bool
}

// isolatesHere reports whether handler runs on, and is copied by, the evaluator that calls it; a VM handler isolates itself.
func isolatesHere(handler runtime.Function) bool {
	if handler.BridgeInvoke != nil {
		return false
	}
	return handler.Native == nil || handler.Bound != nil
}

// isolateHandler places child inside a new isolated request and returns its copy of handler.
func (e *Evaluator) isolateHandler(child *Evaluator, handler runtime.Function) runtime.Function {
	child.isolation = e.newRequestIsolation(handler)
	// Its keys are the request's own class copies.
	child.rowMapCache = &sync.Map{}
	return child.isolation.cloner.CloneFunction(handler)
}

func (e *Evaluator) newRequestIsolation(handler runtime.Function) *requestIsolation {
	iso := &requestIsolation{cloner: runtime.NewRequestCloner(), modules: map[string]*runtime.Module{}, roots: map[*runtime.Environment]bool{}}
	for ev := e; ev != nil; ev = ev.parent {
		for name, module := range ev.modules {
			if _, seen := iso.modules[name]; seen {
				continue
			}
			iso.modules[name] = module
			if module.Env != nil {
				iso.roots[module.Env] = true
			}
		}
	}
	for _, env := range []*runtime.Environment{e.entryEnv, runtime.RootEnvironment(handler.Env)} {
		if env != nil {
			iso.roots[env] = true
		}
	}
	return iso
}

// programModule returns the request's copy of a module the program had loaded when the request started.
func (iso *requestIsolation) programModule(canonical string) (*runtime.Module, bool) {
	if iso == nil {
		return nil, false
	}
	module, ok := iso.modules[canonical]
	if !ok {
		return nil, false
	}
	return iso.cloner.CloneModule(module), true
}

// adopt rebinds a function declared in program state, such as a closure read from a store, to the request's copies.
func (iso *requestIsolation) adopt(fn runtime.Function) runtime.Function {
	env := fn.Env
	if env == nil && fn.Bound != nil && len(fn.Bound.Overloads) > 0 {
		env = fn.Bound.Overloads[0].Env
	}
	if env == nil || !iso.roots[runtime.RootEnvironment(env)] {
		return fn
	}
	return iso.cloner.CloneFunction(fn)
}

// adoptInstance is the request's copy of an invokable object made in program state.
func (iso *requestIsolation) adoptInstance(instance *runtime.Instance) *runtime.Instance {
	method, ok := lookupMethod(instance.Class, "__invoke")
	if !ok || method.Env == nil || !iso.roots[runtime.RootEnvironment(method.Env)] {
		return instance
	}
	if copied, ok := iso.cloner.CloneValue(instance).(*runtime.Instance); ok {
		return copied
	}
	return instance
}

// detachedBridge makes a bridged callback run as arriving from its own goroutine, never inside its VM's current call.
func (e *Evaluator) detachedBridge(handler runtime.Function) runtime.Function {
	scoped := handler.ScopedInvoke
	if scoped == nil {
		return handler
	}
	caller := e.nativeScopeCaller()
	caller.detached = true
	caller.entry = new(callbackEntry)
	handler.NativeFrom = nil
	handler.Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return scoped(caller, args)
	}
	handler.ScopedInvoke = func(c any, args []runtime.Value) (runtime.Value, error) {
		if sc, ok := c.(scopedNativeCaller); ok {
			sc.detached, sc.entry = true, caller.entry
			return scoped(sc, args)
		}
		return scoped(caller, args)
	}
	return handler
}

// programCallbackEvaluator runs a callback that keeps program state, outside the call that registered it.
func (e *Evaluator) programCallbackEvaluator(handler runtime.Function) (*Evaluator, runtime.Function) {
	if isolatesHere(handler) {
		return e.childForCallback(), handler
	}
	return e, e.detachedBridge(handler)
}

// httpRequestDict builds the dict-form server request. It mirrors the rich
// Request instance: proxy-aware scheme/host/clientIp (honouring trustedProxies)
// and _clientCert when a verified peer certificate is present.
func httpRequestDict(request *http.Request, body []byte, tp *trustedProxies) runtime.Value {
	entries := httpRequestEntries(request, body)
	scheme, host, clientIP := resolveRequestMeta(request, tp)
	put := func(key string, value runtime.Value) {
		kv := runtime.String{Value: key}
		entries[native.DictKey(kv)] = runtime.DictEntry{Key: kv, Value: value}
	}
	put("scheme", runtime.String{Value: scheme})
	put("host", runtime.String{Value: host})
	put("clientIp", runtime.String{Value: clientIP})
	put("viaTrustedProxy", runtime.Bool{Value: viaTrustedProxy(request, tp)})
	if request.TLS != nil && len(request.TLS.PeerCertificates) > 0 {
		put("_clientCert", clientCertDict(request.TLS.PeerCertificates[0]))
	}
	return runtime.DictFromEntries(entries, nil)
}

// clientRawPath returns the path bytes the client sent; EscapedPath re-encodes them when they hold a character such as | or {.
func clientRawPath(u *neturl.URL) string {
	if u.RawPath != "" {
		return u.RawPath
	}
	return u.EscapedPath()
}

// encodedPathEscapesRoute reports a raw path whose decoding adds a separator or a dot segment, which cleaning would let reach another route.
func encodedPathEscapesRoute(raw string) bool {
	if !strings.Contains(raw, "%") {
		return false
	}
	for i := 0; i+2 < len(raw); i++ {
		if raw[i] != '%' {
			continue
		}
		if code := strings.ToUpper(raw[i+1 : i+3]); code == "2F" || code == "5C" {
			return true
		}
	}
	for _, segment := range strings.Split(raw, "/") {
		if segment == "." || segment == ".." || !strings.Contains(segment, "%") {
			continue
		}
		if decoded, err := neturl.PathUnescape(segment); err == nil && (decoded == "." || decoded == "..") {
			return true
		}
	}
	return false
}

// Canonicalize the request path so a non-canonical form (leading //, dot segments) cannot slip past a path-prefix check that a trimmed route still matches.
func cleanRequestPath(p string) string {
	if p == "" {
		return "/"
	}
	if p[0] != '/' {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if p[len(p)-1] == '/' && cleaned != "/" {
		cleaned += "/" // path.Clean drops a trailing slash; keep it for route parity.
	}
	return cleaned
}

func httpRequestEntries(request *http.Request, body []byte) map[string]runtime.DictEntry {
	entries := make(map[string]runtime.DictEntry, 12)
	put := func(key string, value runtime.Value) {
		keyValue := runtime.String{Value: key}
		entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
	}
	put("method", runtime.String{Value: request.Method})
	put("path", runtime.String{Value: cleanRequestPath(request.URL.Path)})
	put("rawPath", runtime.String{Value: clientRawPath(request.URL)})
	put("query", runtime.String{Value: request.URL.RawQuery})
	put("remoteAddr", runtime.String{Value: request.RemoteAddr})
	put("body", runtime.String{Value: string(body)})
	put("headers", receivedHeadersDict(request.Header))
	return entries
}

const defaultMaxBodyBytes = 10 << 20

// parseMaxBodyBytes reads opts.maxBodyBytes for http.serve/listen; 0 means unlimited.
func parseMaxBodyBytes(opts runtime.Value, label string) (int64, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return defaultMaxBodyBytes, nil
	}
	v, ok := dictField(dict, "maxBodyBytes")
	if !ok {
		return defaultMaxBodyBytes, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s opts.maxBodyBytes must be a non-negative int", label)
	}
	return n, nil
}

const defaultMaxBodyValues = 1_000_000

// parseMaxBodyValues reads opts.maxBodyValues, the value budget for Request.json(); 0 means unlimited.
func parseMaxBodyValues(opts runtime.Value, label string) (int64, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return defaultMaxBodyValues, nil
	}
	v, ok := dictField(dict, "maxBodyValues")
	if !ok {
		return defaultMaxBodyValues, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s opts.maxBodyValues must be a non-negative int", label)
	}
	return n, nil
}

const (
	defaultReadHeaderTimeout = 10 * time.Second
	defaultReadBodyTimeout   = 15 * time.Second
	defaultIdleTimeout       = 120 * time.Second
	defaultWriteTimeout      = 60 * time.Second
)

type serverTimeouts struct {
	header time.Duration
	body   time.Duration
	idle   time.Duration
	write  time.Duration
}

func (t serverTimeouts) apply(server *http.Server) {
	server.ReadHeaderTimeout = t.header
	server.IdleTimeout = t.idle
}

const (
	defaultWebSocketMessageBytes = 1 << 20
	defaultWebSocketPingInterval = 25 * time.Second
	defaultWebSocketIdleTimeout  = 60 * time.Second
	defaultWebSocketWriteTimeout = 10 * time.Second
)

// wsOptions are the per-connection WebSocket limits a server applies; a zero field is disabled.
type wsOptions struct {
	maxMessageBytes int64
	pingInterval    time.Duration
	idleTimeout     time.Duration
	writeTimeout    time.Duration
	allowedOrigins  map[string]bool
}

// parseWebSocketOptions reads the maxWebSocketMessageBytes, webSocket*Ms and webSocketAllowedOrigins opts for http.serve/listen.
func parseWebSocketOptions(opts runtime.Value, label string) (wsOptions, error) {
	ws := wsOptions{
		maxMessageBytes: defaultWebSocketMessageBytes,
		pingInterval:    defaultWebSocketPingInterval,
		idleTimeout:     defaultWebSocketIdleTimeout,
		writeTimeout:    defaultWebSocketWriteTimeout,
	}
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return ws, nil
	}
	if v, ok := dictField(dict, "maxWebSocketMessageBytes"); ok {
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return wsOptions{}, native.OptionValueError("%s opts.maxWebSocketMessageBytes must be a non-negative int", label)
		}
		ws.maxMessageBytes = n
	}
	durations := []struct {
		name   string
		target *time.Duration
	}{
		{"webSocketPingIntervalMs", &ws.pingInterval},
		{"webSocketIdleTimeoutMs", &ws.idleTimeout},
		{"webSocketWriteTimeoutMs", &ws.writeTimeout},
	}
	for _, field := range durations {
		v, ok := dictField(dict, field.name)
		if !ok {
			continue
		}
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return wsOptions{}, native.OptionValueError("%s opts.%s must be a non-negative int", label, field.name)
		}
		*field.target = time.Duration(n) * time.Millisecond
	}
	if v, ok := dictField(dict, "webSocketAllowedOrigins"); ok {
		origins, err := parseAllowedOrigins(v)
		if err != nil {
			return wsOptions{}, native.OptionValueError("%s opts.webSocketAllowedOrigins %s", label, err)
		}
		ws.allowedOrigins = origins
	}
	return ws, nil
}

func parseAllowedOrigins(v runtime.Value) (map[string]bool, error) {
	list, ok := v.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("must be a list of origins such as \"https://app.example.com\"")
	}
	origins := map[string]bool{}
	for _, item := range list.Elements {
		s, ok := item.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("must be a list of origins such as \"https://app.example.com\"")
		}
		u, err := neturl.Parse(s.Value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, fmt.Errorf("entry %q is not an origin such as \"https://app.example.com\"", s.Value)
		}
		origins[originKey(u)] = true
	}
	return origins, nil
}

// originChecker keeps gorilla's same-host rule and adds the configured cross-site origins.
func originChecker(allowed map[string]bool) func(*http.Request) bool {
	if len(allowed) == 0 {
		return nil
	}
	return func(r *http.Request) bool {
		origin := r.Header.Get("Origin")
		if origin == "" {
			return true
		}
		u, err := neturl.Parse(origin)
		if err != nil {
			return false
		}
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
		return allowed[originKey(u)]
	}
}

// originKey drops the scheme's default port, as browsers do when they send Origin.
func originKey(u *neturl.URL) string {
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	if (scheme == "https" && strings.HasSuffix(host, ":443")) || (scheme == "http" && strings.HasSuffix(host, ":80")) {
		host = host[:strings.LastIndex(host, ":")]
	}
	return scheme + "://" + host
}

// parseServerTimeouts reads the read/idle timeout opts for http.serve/listen; 0 disables one.
func parseServerTimeouts(opts runtime.Value, label string) (serverTimeouts, error) {
	timeouts := serverTimeouts{header: defaultReadHeaderTimeout, body: defaultReadBodyTimeout, idle: defaultIdleTimeout, write: defaultWriteTimeout}
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return timeouts, nil
	}
	fields := []struct {
		name   string
		target *time.Duration
	}{
		{"readHeaderTimeoutMs", &timeouts.header},
		{"readBodyTimeoutMs", &timeouts.body},
		{"idleTimeoutMs", &timeouts.idle},
		{"writeTimeoutMs", &timeouts.write},
	}
	for _, field := range fields {
		v, ok := dictField(dict, field.name)
		if !ok {
			continue
		}
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return serverTimeouts{}, native.OptionValueError("%s opts.%s must be a non-negative int", label, field.name)
		}
		*field.target = time.Duration(n) * time.Millisecond
	}
	return timeouts, nil
}

// parseDebugFlag reads opts.debug for http.serve/listen.
func parseDebugFlag(opts runtime.Value, label string) (bool, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return false, nil
	}
	v, ok := dictField(dict, "debug")
	if !ok {
		return false, nil
	}
	b, ok := v.(runtime.Bool)
	if !ok {
		return false, native.OptionValueError("%s opts.debug must be a bool", label)
	}
	return b.Value, nil
}

// parseShareHandler reads opts.shareHandler: when true the handler is invoked shared (not cloned per request), for frameworks that manage their own per-request isolation.
func parseShareHandler(opts runtime.Value, label string) (bool, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return false, nil
	}
	v, ok := dictField(dict, "shareHandler")
	if !ok {
		return false, nil
	}
	b, ok := v.(runtime.Bool)
	if !ok {
		return false, native.OptionValueError("%s opts.shareHandler must be a bool", label)
	}
	return b.Value, nil
}

// envDebugEnabled reports GEBLANG_DEBUG, which only adds traces to the server log, never to responses.
func envDebugEnabled() bool {
	v := os.Getenv("GEBLANG_DEBUG")
	return v != "" && v != "0"
}

// serveErrorParts extracts a one-line headline and the full canonical render from a handler error.
func serveErrorParts(err error) (string, string) {
	var thrown runtime.ThrownError
	if errors.As(err, &thrown) {
		v := thrown.Thrown()
		return v.Inspect(), uncaughtFromThrown(v).Render()
	}
	var uncaught *runtime.UncaughtError
	if errors.As(err, &uncaught) {
		headline := uncaught.Class
		if uncaught.Message != "" {
			headline += ": " + uncaught.Message
		}
		return headline, uncaught.Render()
	}
	rerr := runtime.NewRecoverableError(err)
	return rerr.Inspect(), uncaughtFromThrown(rerr).Render()
}

// trustedProxies matches peer IPs allowed to set X-Forwarded-* headers.
type trustedProxies struct {
	nets []*net.IPNet
}

func (tp *trustedProxies) trusts(ip net.IP) bool {
	if tp == nil || ip == nil {
		return false
	}
	for _, n := range tp.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// privateProxyCIDRs backs the "private" trustedProxies keyword: loopback,
// link-local, and RFC 1918 / ULA ranges.
var privateProxyCIDRs = []string{
	"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
	"192.168.0.0/16", "169.254.0.0/16", "fc00::/7", "fe80::/10",
}

func parseTrustedProxies(opts runtime.Value, label string) (*trustedProxies, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return nil, nil
	}
	v, ok := dictField(dict, "trustedProxies")
	if !ok {
		return nil, nil
	}
	list, ok := v.(*runtime.List)
	if !ok {
		return nil, native.OptionValueError("%s opts.trustedProxies must be a list of strings", label)
	}
	tp := &trustedProxies{}
	for _, el := range list.Elements {
		s, ok := el.(runtime.String)
		if !ok {
			return nil, native.OptionValueError("%s opts.trustedProxies entries must be strings", label)
		}
		entry := strings.TrimSpace(s.Value)
		if strings.EqualFold(entry, "private") {
			for _, c := range privateProxyCIDRs {
				if _, n, err := net.ParseCIDR(c); err == nil {
					tp.nets = append(tp.nets, n)
				}
			}
			continue
		}
		if strings.Contains(entry, "/") {
			_, n, err := net.ParseCIDR(entry)
			if err != nil {
				return nil, native.OptionValueError("%s invalid trustedProxies CIDR %q", label, entry)
			}
			tp.nets = append(tp.nets, n)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			return nil, native.OptionValueError("%s invalid trustedProxies IP %q", label, entry)
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		tp.nets = append(tp.nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return tp, nil
}

// viaTrustedProxy reports whether the connection itself comes from a trusted proxy.
func viaTrustedProxy(request *http.Request, tp *trustedProxies) bool {
	return tp.trusts(net.ParseIP(ipFromRemoteAddr(request.RemoteAddr)))
}

// parseTrustedHeaders reads opts.trustedHeaders, the headers removed from requests that no trusted proxy sent.
func parseTrustedHeaders(opts runtime.Value, label string) ([]string, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return nil, nil
	}
	v, ok := dictField(dict, "trustedHeaders")
	if !ok {
		return nil, nil
	}
	list, ok := v.(*runtime.List)
	if !ok {
		return nil, native.OptionValueError("%s opts.trustedHeaders must be a list of strings", label)
	}
	names := make([]string, 0, len(list.Elements))
	for _, el := range list.Elements {
		name, ok := el.(runtime.String)
		if !ok {
			return nil, native.OptionValueError("%s opts.trustedHeaders entries must be strings", label)
		}
		// net/http keeps Host out of the headers, so listing it would protect nothing.
		if !httpguts.ValidHeaderFieldName(name.Value) || strings.EqualFold(name.Value, "Host") {
			return nil, native.OptionValueError("%s invalid trustedHeaders name %q", label, name.Value)
		}
		names = append(names, name.Value)
	}
	return names, nil
}

func ipFromRemoteAddr(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// lastForwardedValue is the entry the nearest proxy added; entries to its left may come from the client.
func lastForwardedValue(v string) string {
	if i := strings.LastIndexByte(v, ','); i >= 0 {
		return strings.TrimSpace(v[i+1:])
	}
	return strings.TrimSpace(v)
}

// validForwardedHost accepts a hostname (underscores allowed), IPv4 address or bracketed IPv6 address with an optional port 1-65535.
func validForwardedHost(v string) bool {
	if strings.HasPrefix(v, "[") {
		end := strings.IndexByte(v, ']')
		if end < 0 {
			return false
		}
		if ip := net.ParseIP(v[1:end]); ip == nil || ip.To4() != nil {
			return false
		}
		rest := v[end+1:]
		return rest == "" || strings.HasPrefix(rest, ":") && validForwardedPort(rest[1:])
	}
	host := v
	if i := strings.LastIndexByte(v, ':'); i >= 0 {
		if !validForwardedPort(v[i+1:]) {
			return false
		}
		host = v[:i]
	}
	if host == "" || len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

func validForwardedPort(port string) bool {
	if port == "" || len(port) > 5 || strings.TrimLeft(port, "0123456789") != "" {
		return false
	}
	n, _ := strconv.Atoi(port)
	return n >= 1 && n <= 65535
}

// forwardedList joins repeated header lines into one list, as RFC 9110 defines them, so a proxy-appended line is not ignored.
func forwardedList(request *http.Request, name string) string {
	return strings.Join(request.Header.Values(name), ",")
}

// resolveRequestMeta returns scheme, host, and client IP, honouring
// X-Forwarded-{Proto,Host,For} only when the immediate peer is a trusted
// proxy. Otherwise the socket values are authoritative (anti-spoofing).
func resolveRequestMeta(request *http.Request, tp *trustedProxies) (scheme, host, clientIP string) {
	scheme = "http"
	if request.TLS != nil {
		scheme = "https"
	}
	host = request.Host
	clientIP = ipFromRemoteAddr(request.RemoteAddr)
	if !tp.trusts(net.ParseIP(clientIP)) {
		return scheme, host, clientIP
	}
	if xfp := strings.ToLower(lastForwardedValue(forwardedList(request, "X-Forwarded-Proto"))); xfp == "http" || xfp == "https" {
		scheme = xfp
	}
	if xfh := lastForwardedValue(forwardedList(request, "X-Forwarded-Host")); validForwardedHost(xfh) {
		host = xfh
	}
	if xff := forwardedList(request, "X-Forwarded-For"); xff != "" {
		clientIP = clientIPFromForwarded(xff, clientIP, tp)
	}
	return scheme, host, clientIP
}

// clientIPFromForwarded walks X-Forwarded-For from the right (closest proxy
// first) and returns the first address that is not itself a trusted proxy.
func clientIPFromForwarded(xff, fallback string, tp *trustedProxies) string {
	parts := strings.Split(xff, ",")
	leftmost := ""
	for i := len(parts) - 1; i >= 0; i-- {
		ip := forwardedEntryIP(strings.TrimSpace(parts[i]))
		if ip == nil {
			// Entries further left are client-supplied; never skip past one we cannot read.
			break
		}
		candidate := ip.String()
		if !tp.trusts(ip) {
			return candidate
		}
		leftmost = candidate
	}
	if leftmost != "" {
		return leftmost
	}
	return fallback
}

// forwardedEntryIP accepts ip, ip:port, [ipv6] and [ipv6]:port, the forms proxies append.
func forwardedEntryIP(entry string) net.IP {
	if ip := net.ParseIP(entry); ip != nil {
		return ip
	}
	if host, _, err := net.SplitHostPort(entry); err == nil {
		return net.ParseIP(host)
	}
	if strings.HasPrefix(entry, "[") && strings.HasSuffix(entry, "]") {
		return net.ParseIP(entry[1 : len(entry)-1])
	}
	return nil
}

func requestStringField(this *runtime.Instance, name string) string {
	if v, ok := this.Field(name).(runtime.String); ok {
		return v.Value
	}
	return ""
}

func requestHeaderValue(this *runtime.Instance, name string) string {
	switch headers := this.Field("headers").(type) {
	case runtime.HTTPHeaders:
		if vals := headers.Values[http.CanonicalHeaderKey(name)]; len(vals) > 0 {
			return vals[0]
		}
	case runtime.Dict:
		scan := scanDictHeader(headers, name, func(scan dictHeaderScan) bool { return scan.firstString != nil })
		value := scan.firstString
		if scan.valid {
			value = firstHeaderValue(scan.last)
		}
		if text, ok := value.(runtime.String); ok {
			return text.Value
		}
	}
	return ""
}

func requestQueryValues(this *runtime.Instance) neturl.Values {
	values, _ := neturl.ParseQuery(requestStringField(this, "query"))
	return values
}

func nativeRequestScheme(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.scheme expects no arguments")
	}
	scheme := requestStringField(this, "scheme")
	if scheme == "" {
		scheme = "http"
	}
	return runtime.String{Value: scheme}, nil
}

func nativeRequestIsSecure(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.isSecure expects no arguments")
	}
	return runtime.Bool{Value: requestStringField(this, "scheme") == "https"}, nil
}

func nativeRequestHost(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.host expects no arguments")
	}
	return runtime.String{Value: requestStringField(this, "host")}, nil
}

func nativeRequestClientIP(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.clientIp expects no arguments")
	}
	if ip := requestStringField(this, "clientIp"); ip != "" {
		return runtime.String{Value: ip}, nil
	}
	return runtime.String{Value: ipFromRemoteAddr(requestStringField(this, "remoteAddr"))}, nil
}

func nativeRequestViaTrustedProxy(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.viaTrustedProxy expects no arguments")
	}
	via, _ := this.Field("viaTrustedProxy").(runtime.Bool)
	return via, nil
}

func nativeRequestClientCert(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.clientCert expects no arguments")
	}
	if v := this.Field("_clientCert"); v != nil {
		return v, nil
	}
	return runtime.Null{}, nil
}

func nativeRequestText(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.text expects no arguments")
	}
	body, err := requestBodyText(this)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: body}, nil
}

func nativeRequestIsMethod(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.isMethod expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.isMethod argument must be string")
	}
	return runtime.Bool{Value: strings.EqualFold(requestStringField(this, "method"), name.Value)}, nil
}

func nativeRequestIsJSON(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.isJson expects no arguments")
	}
	ct := strings.ToLower(requestHeaderValue(this, "Content-Type"))
	return runtime.Bool{Value: strings.Contains(ct, "json")}, nil
}

func nativeRequestCookie(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.cookie expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.cookie name must be string")
	}
	cookieHeader := requestHeaderValue(this, "Cookie")
	if cookieHeader == "" {
		return runtime.Null{}, nil
	}
	header := http.Header{}
	header.Set("Cookie", cookieHeader)
	dummy := &http.Request{Header: header}
	c, err := dummy.Cookie(name.Value)
	if err != nil {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: c.Value}, nil
}

func nativeRequestQuery(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.query expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.query name must be string")
	}
	values := requestQueryValues(this)
	if !values.Has(name.Value) {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: values.Get(name.Value)}, nil
}

func nativeRequestQueryInt(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.queryInt expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.queryInt name must be string")
	}
	values := requestQueryValues(this)
	if !values.Has(name.Value) {
		return runtime.Null{}, nil
	}
	text := strings.TrimSpace(values.Get(name.Value))
	if runtime.CheckNumberTextDigits(text) != nil {
		return runtime.Null{}, nil
	}
	n, ok := new(big.Int).SetString(text, 10)
	if !ok {
		return runtime.Null{}, nil
	}
	return runtime.Int{Value: n}, nil
}

func nativeRequestQueryBool(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.queryBool expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.queryBool name must be string")
	}
	values := requestQueryValues(this)
	if !values.Has(name.Value) {
		return runtime.Null{}, nil
	}
	switch strings.ToLower(strings.TrimSpace(values.Get(name.Value))) {
	case "1", "true", "yes", "on":
		return runtime.Bool{Value: true}, nil
	case "0", "false", "no", "off", "":
		return runtime.Bool{Value: false}, nil
	}
	return runtime.Null{}, nil
}

func nativeRequestQueryAll(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.queryAll expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.queryAll name must be string")
	}
	values := requestQueryValues(this)[name.Value]
	elements := make([]runtime.Value, len(values))
	for i, v := range values {
		elements[i] = runtime.String{Value: v}
	}
	return &runtime.List{Elements: elements}, nil
}

func nativeRequestRouteParam(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.routeParam expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.routeParam name must be string")
	}
	params, ok := this.Field("params").(runtime.Dict)
	if !ok {
		return runtime.Null{}, nil
	}
	value, ok := dictField(params, name.Value)
	if !ok {
		return runtime.Null{}, nil
	}
	return value, nil
}

func nativeRequestRouteParams(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.routeParams expects no arguments")
	}
	if params, ok := this.Field("params").(runtime.Dict); ok {
		return params, nil
	}
	return runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil), nil
}

func (e *Evaluator) httpRequestArgument(handler runtime.Function, request *http.Request, body []byte, tp *trustedProxies, maxBodyValues int64) (runtime.Value, error) {
	class := e.httpRequestClass
	if class == nil && e.parent != nil {
		class = e.parent.httpRequestClass
	}
	if class == nil && handlerWantsRequestObject(handler) {
		return nil, fmt.Errorf("Request class is not available")
	}
	argument := callbackArg{
		class:  "Request",
		plain:  func() runtime.Value { return httpRequestDict(request, body, tp) },
		object: func() runtime.Value { return httpRequestObject(class, request, body, tp, maxBodyValues) },
	}
	return callbackArgs(handler, argument)[0], nil
}

func httpRequestObject(class *runtime.Class, request *http.Request, body []byte, tp *trustedProxies, maxBodyValues int64) runtime.Value {
	fields := fieldsFromEntries(httpRequestEntries(request, body))
	scheme, host, clientIP := resolveRequestMeta(request, tp)
	fields["scheme"] = runtime.String{Value: scheme}
	fields["host"] = runtime.String{Value: host}
	fields["clientIp"] = runtime.String{Value: clientIP}
	fields["viaTrustedProxy"] = runtime.Bool{Value: viaTrustedProxy(request, tp)}
	fields["_headerValues"] = rawHeaderValuesDict(request.Header)
	fields["_maxBodyValues"] = runtime.SmallInt{Value: maxBodyValues}
	if request.TLS != nil && len(request.TLS.PeerCertificates) > 0 {
		fields["_clientCert"] = clientCertDict(request.TLS.PeerCertificates[0])
	}
	return nativeInstance(class, fields)
}

func handlerWantsRequestObject(handler runtime.Function) bool {
	return callbackParamIsType(handler, 0, "Request")
}

// callbackFunction is the function a built-in's callback argument calls; the VM passes a reflected method as a target wrapping it.
func callbackFunction(value runtime.Value) (runtime.Function, bool) {
	switch v := value.(type) {
	case runtime.Function:
		return v, true
	case runtime.OverloadedFunction:
		if len(v.Overloads) == 0 {
			return runtime.Function{}, false
		}
		fn := overloadedCallback(v.Name, v.Overloads)
		if fn.BridgeInvoke != nil {
			fn.BridgeOrigin = v
			fn.Rebinding = &runtime.MethodRebinding{Receiver: v, Bridged: true, Rebind: func(copied runtime.Value) (runtime.Function, bool) {
				return callbackFunction(copied)
			}}
		}
		return fn, true
	case runtime.DecoratorTarget:
		fn, ok := callbackFunction(v.Callable)
		if ok && fn.Metadata == nil && fn.Bound == nil {
			fn.Metadata = v.Function
		}
		return fn, ok
	}
	return runtime.Function{}, false
}

// requestHandler is callbackFunction for a server handler; an overload set no request can call is refused before serving.
func (e *Evaluator) requestHandler(value runtime.Value) (runtime.Function, bool) {
	fn, ok := callbackFunction(value)
	overloads := callbackOverloads(fn)
	if !ok || len(overloads) == 0 {
		return fn, ok
	}
	argument, err := e.httpRequestArgument(fn, sampleRequest(), nil, nil, 0)
	return fn, err != nil || overloadsAccept(overloads, []runtime.Value{argument})
}

// sampleRequest stands in for a request when choosing the form a handler takes.
func sampleRequest() *http.Request {
	return &http.Request{Method: http.MethodGet, URL: &neturl.URL{Path: "/"}, Header: http.Header{}, Host: "localhost"}
}

// callbackOverloads lists the forms of an overloaded callback; nil for a plain function.
func callbackOverloads(fn runtime.Function) []runtime.Function {
	if fn.Bound != nil && len(fn.Bound.Overloads) > 1 {
		return fn.Bound.Overloads
	}
	if fn.Bound == nil && fn.Metadata != nil {
		return fn.Metadata.Overloads
	}
	return nil
}

// overloadsAccept reports whether some overload takes args; several matches still count.
func overloadsAccept(overloads []runtime.Function, args []runtime.Value) bool {
	_, err := selectOverload("", overloads, args)
	return err == nil || !strings.HasPrefix(err.Error(), "no matching overload")
}

// callbackArg is a callback argument with a plain form and an object form named by its class.
type callbackArg struct {
	class  string
	plain  func() runtime.Value
	object func() runtime.Value
}

// callbackArgs builds each argument in the form fn declares; an overload set gets the plain forms unless only objects fit.
func callbackArgs(fn runtime.Function, specs ...callbackArg) []runtime.Value {
	args := make([]runtime.Value, len(specs))
	overloads := callbackOverloads(fn)
	if len(overloads) == 0 {
		for i, spec := range specs {
			if callbackParamIsType(fn, i, spec.class) {
				args[i] = spec.object()
			} else {
				args[i] = spec.plain()
			}
		}
		return args
	}
	plain := make([]runtime.Value, len(specs))
	for i, spec := range specs {
		plain[i] = spec.plain()
	}
	objects := make([]runtime.Value, len(specs))
	for form := range 1 << len(specs) {
		for i, spec := range specs {
			if form&(1<<i) == 0 {
				args[i] = plain[i]
				continue
			}
			if objects[i] == nil {
				objects[i] = spec.object()
			}
			args[i] = objects[i]
		}
		if overloadsAccept(overloads, args) {
			return args
		}
	}
	return plain
}

// applyCallback calls fn for a built-in that uses its result, waiting for a task it returns.
func (e *Evaluator) applyCallback(fn runtime.Function, args []runtime.Value) (runtime.Value, error) {
	return runtime.SettleTasks(e.applyFunction(fn, args))
}

// overloadedCallback makes an overloaded function one callable that selects an overload on each call.
func overloadedCallback(name string, overloads []runtime.Function) runtime.Function {
	if len(overloads) == 1 {
		return overloads[0]
	}
	callback := runtime.Function{
		Name: name,
		Bound: &runtime.BoundMethod{Label: name, Overloads: overloads, Rebuild: func(overloads []runtime.Function, _ *runtime.Instance) runtime.Function {
			return overloadedCallback(name, overloads)
		}},
	}
	if overloads[0].BridgeInvoke != nil {
		callback.BridgeInvoke = func(host any, args []runtime.Value) (runtime.Value, error) {
			chosen, err := selectOverload(name, overloads, args)
			if err != nil {
				return nil, err
			}
			return chosen.BridgeInvoke(host, args)
		}
	}
	return callback
}

// callbackParamIsType reports whether fn declares its parameter at index as the named type.
func callbackParamIsType(fn runtime.Function, index int, want string) bool {
	if params := fn.CallParameters(); len(params) > index {
		typ := params[index].Type
		return typ != nil && (typ.Operator == "" && !typ.ListAlias && typeSpellingIs(typ.Name, want) || unionTakesOnlyObject(typ.String(), want))
	}
	// VM method values keep their signature only in metadata.
	if len(fn.Parameters) == 0 && fn.Metadata != nil && len(fn.Metadata.Parameters) > index {
		typ := fn.Metadata.Parameters[index].Type
		return typeSpellingIs(typ, want) || unionTakesOnlyObject(typ, want)
	}
	return false
}

// unionTakesOnlyObject reports a union with a member of the named type and none that takes a dict.
func unionTakesOnlyObject(union, want string) bool {
	if !strings.Contains(union, "|") {
		return false
	}
	members, ok := splitTopLevelUnion(strings.TrimPrefix(union, "?"))
	if !ok {
		return false
	}
	found := false
	for _, member := range members {
		member = strings.Trim(member, " ()?")
		base, _, _ := strings.Cut(member, "<")
		switch {
		case typeSpellingIs(member, want):
			found = true
		case typeNamesEqual(base, "any"), typeNamesEqual(base, "dict"), strings.ContainsAny(member, "|&"):
			return false
		}
	}
	return found
}

// typeSpellingIs also accepts the nullable spelling a VM type string keeps.
func typeSpellingIs(name, want string) bool {
	name = strings.TrimPrefix(name, "?")
	return !strings.ContainsAny(name, "?|&<>[] ") && typeNamesEqual(name, want)
}

// writeHTTPResponse writes response from the request's scope, where a stream or WebSocket callback runs.
func (e *Evaluator) writeHTTPResponse(w http.ResponseWriter, r *http.Request, response runtime.Value, limits handlerLimits) {
	if instance, ok := responseObject(response); ok {
		response = responseInstanceDict(instance)
	}
	if handler, ok := streamResponseHandler(response); ok {
		e.writeHTTPStreamResponse(w, response, handler, limits.writeTimeout)
		return
	}
	if handler, ok := websocketResponseHandler(response); ok {
		e.writeWebSocketResponse(w, r, response, handler, limits.ws, limits.inflight)
		return
	}
	if limits.writeTimeout > 0 {
		pw := &progressWriter{ResponseWriter: w, rc: http.NewResponseController(w), timeout: limits.writeTimeout}
		defer pw.finish()
		w = pw
	}
	if outer, desc, ok := serveFileDescriptor(response); ok {
		writeHTTPServeFile(w, r, outer, desc, e.stderr)
		return
	}
	e.writeHTTPResponseValue(w, response)
}

// progressWriter fails a response write that makes no progress within timeout, so a client that stops reading cannot pin the handler.
type progressWriter struct {
	http.ResponseWriter
	rc      *http.ResponseController
	timeout time.Duration
}

const progressWriteChunk = 64 << 10

func (p *progressWriter) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		n := min(len(b), progressWriteChunk)
		_ = p.rc.SetWriteDeadline(time.Now().Add(p.timeout))
		m, err := p.ResponseWriter.Write(b[:n])
		written += m
		if err != nil {
			return written, err
		}
		b = b[n:]
	}
	return written, nil
}

func (p *progressWriter) WriteString(s string) (int, error) {
	written := 0
	for len(s) > 0 {
		n := min(len(s), progressWriteChunk)
		_ = p.rc.SetWriteDeadline(time.Now().Add(p.timeout))
		m, err := io.WriteString(p.ResponseWriter, s[:n])
		written += m
		if err != nil {
			return written, err
		}
		s = s[n:]
	}
	return written, nil
}

// finish flushes under the deadline, then clears it so it cannot cut off the next request on a kept-alive connection.
func (p *progressWriter) finish() {
	_ = p.rc.SetWriteDeadline(time.Now().Add(p.timeout))
	_ = p.rc.Flush()
	_ = p.rc.SetWriteDeadline(time.Time{})
}

// FlushError gives streamed writes the same progress deadline; ResponseController and http.streamFlush use it.
func (p *progressWriter) FlushError() error {
	_ = p.rc.SetWriteDeadline(time.Now().Add(p.timeout))
	return p.rc.Flush()
}

func (p *progressWriter) Flush() { _ = p.FlushError() }

func (p *progressWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// Response-dict key carrying the file marker.
const serveFileMarkerKey = "__serveFile"

// serveFileMarkerKind tags the native sentinel only web.serveFileMarker produces, so echoed JSON cannot forge a file response.
const serveFileMarkerKind = "serveFile"

func serveFileDescriptor(response runtime.Value) (runtime.Dict, runtime.Dict, bool) {
	dict, ok := response.(runtime.Dict)
	if !ok {
		return runtime.Dict{}, runtime.Dict{}, false
	}
	value, ok := dictField(dict, serveFileMarkerKey)
	if !ok {
		return runtime.Dict{}, runtime.Dict{}, false
	}
	marker, ok := value.(runtime.NativeObject)
	if !ok || marker.Kind != serveFileMarkerKind {
		return runtime.Dict{}, runtime.Dict{}, false
	}
	desc, ok := marker.Payload.(runtime.Dict)
	if !ok {
		return runtime.Dict{}, runtime.Dict{}, false
	}
	return dict, desc, true
}

// Serves the marker file via http.ServeContent (HEAD/Range/conditional/Content-Length); any open or stat failure is a 404 that never leaks the path.
func writeHTTPServeFile(w http.ResponseWriter, r *http.Request, outer runtime.Dict, desc runtime.Dict, stderr io.Writer) {
	path, _ := dictStringField(desc, "path")
	if root, ok := dictStringField(desc, "root"); ok && path != "" {
		path = servableWithin(root, path)
	}
	if path == "" {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	file, err := os.Open(path)
	if err != nil {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	if headers, ok := dictField(outer, "headers"); ok {
		writeHTTPHeaders(w.Header(), headers)
	}
	if headers, ok := dictField(desc, "headers"); ok {
		writeHTTPHeaders(w.Header(), headers)
	}
	name, ok := dictStringField(desc, "name")
	if !ok || name == "" {
		name = filepath.Base(path)
	}
	if ct, ok := dictStringField(desc, "contentType"); ok && ct != "" && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", ct)
	}
	if mime.TypeByExtension(filepath.Ext(name)) == "" {
		defaultContentType(w.Header(), "application/octet-stream")
	} else {
		defaultContentType(w.Header(), "")
	}
	// Default validator so If-None-Match yields a 304 for callers that set no ETag.
	if w.Header().Get("Etag") == "" {
		w.Header().Set("Etag", fmt.Sprintf("\"%x-%x\"", info.Size(), info.ModTime().UnixNano()))
	}
	if status, ok := dictField(outer, "status"); ok {
		if code, ok := toInt64(status); ok && code != 0 && int(code) != http.StatusOK {
			w = &statusOverrideWriter{ResponseWriter: w, override: checkedStatus(stderr, int(code))}
		}
	}
	http.ServeContent(w, r, name, info.ModTime(), file)
}

// statusOverrideWriter substitutes a caller status for the 200 ServeContent writes on a full body, leaving 206/304/416 intact so range and conditional semantics hold.
type statusOverrideWriter struct {
	http.ResponseWriter
	override int
	wrote    bool
}

func (w *statusOverrideWriter) WriteHeader(code int) {
	if !w.wrote {
		w.wrote = true
		if code == http.StatusOK {
			code = w.override
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func streamResponseHandler(response runtime.Value) (runtime.Function, bool) {
	if instance, ok := responseObject(response); ok {
		response = responseInstanceDict(instance)
	}
	dict, ok := response.(runtime.Dict)
	if !ok {
		return runtime.Function{}, false
	}
	value, ok := dictField(dict, "stream")
	if !ok {
		return runtime.Function{}, false
	}
	return callbackFunction(value)
}

func websocketResponseHandler(response runtime.Value) (runtime.Function, bool) {
	if instance, ok := responseObject(response); ok {
		response = responseInstanceDict(instance)
	}
	dict, ok := response.(runtime.Dict)
	if !ok {
		return runtime.Function{}, false
	}
	value, ok := dictField(dict, "websocket")
	if !ok {
		return runtime.Function{}, false
	}
	return callbackFunction(value)
}

// afterWebSocketUpgrade lets tests act between the upgrade and the connection's tracking.
var afterWebSocketUpgrade func()

func (e *Evaluator) writeWebSocketResponse(w http.ResponseWriter, r *http.Request, response runtime.Value, handler runtime.Function, opts wsOptions, inflight *serverInflight) {
	if dict, ok := response.(runtime.Dict); ok {
		if value, ok := dictField(dict, "headers"); ok {
			writeHTTPHeaders(w.Header(), value)
		}
	}
	upgrader := websocket.Upgrader{CheckOrigin: originChecker(opts.allowedOrigins)}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	if afterWebSocketUpgrade != nil {
		afterWebSocketUpgrade()
	}
	defer inflight.track(conn.NetConn())()
	if opts.maxMessageBytes > 0 {
		conn.SetReadLimit(opts.maxMessageBytes)
	}
	defer e.startDebugThread("websocket")()
	handleValue := e.registerServerWebSocket(e.scope, conn, opts)
	handleID, _ := websocketHandleID(handleValue)
	defer func() {
		if err := e.closeWebSocketID(handleID); err != nil && !strings.Contains(err.Error(), "unknown websocket connection") {
			_ = conn.Close()
		}
	}()
	_, err = e.applyCallback(handler, []runtime.Value{handleValue})
	if err != nil {
		headline, _ := serveErrorParts(err)
		fmt.Fprintf(e.stderr, "http.serve: handler error: %s\n", headline)
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "internal error"), time.Now().Add(time.Second))
	}
}

func (e *Evaluator) writeHTTPStreamResponse(w http.ResponseWriter, response runtime.Value, handler runtime.Function, writeTimeout time.Duration) {
	if writeTimeout > 0 {
		pw := &progressWriter{ResponseWriter: w, rc: http.NewResponseController(w), timeout: writeTimeout}
		defer pw.finish()
		w = pw
	}
	status := http.StatusOK
	if dict, ok := response.(runtime.Dict); ok {
		if value, ok := dictField(dict, "status"); ok {
			if n, ok := toInt64(value); ok {
				status = int(n)
			}
		}
		if value, ok := dictField(dict, "headers"); ok {
			writeHTTPHeaders(w.Header(), value)
		}
	}
	defaultContentType(w.Header(), "text/plain; charset=utf-8")
	flusher, _ := w.(http.Flusher)
	w.WriteHeader(checkedStatus(e.stderr, status))
	if flusher != nil {
		flusher.Flush()
	}
	defer e.startDebugThread("stream")()
	handleValue := e.registerHTTPStream(e.scope, w, flusher)
	handleID, _ := httpStreamHandleID(handleValue)
	defer e.closeHTTPStreamID(handleID)
	if _, err := e.applyCallback(handler, []runtime.Value{handleValue}); err != nil {
		headline, _ := serveErrorParts(err)
		fmt.Fprintf(e.stderr, "http.serve: stream handler error: %s\n", headline)
	}
}

func writeHTTPResponse(w http.ResponseWriter, response runtime.Value) {
	(&Evaluator{}).writeHTTPResponseValue(w, response)
}

func writeHTTPHeaders(target http.Header, value runtime.Value) {
	headers, ok := httpHeaderValue(value)
	if !ok {
		return
	}
	for key, values := range headers.Values {
		for i, value := range values {
			if i == 0 {
				target.Set(key, value)
			} else {
				target.Add(key, value)
			}
		}
	}
}

func (e *Evaluator) writeHTTPResponseValue(w http.ResponseWriter, response runtime.Value) {
	if instance, ok := responseObject(response); ok {
		response = responseInstanceDict(instance)
	}
	status := http.StatusOK
	var body runtime.Value = runtime.Bytes{}
	if text, ok := response.(runtime.String); ok {
		body = text
	} else if dict, ok := response.(runtime.Dict); ok {
		if value, ok := dict.GetEntry(native.DictKey(runtime.String{Value: "status"})); ok {
			if n, ok := toInt64(value.Value); ok {
				status = int(n)
			}
		}
		if value, ok := dict.GetEntry(native.DictKey(runtime.String{Value: "headers"})); ok {
			writeHTTPHeaders(w.Header(), value.Value)
		}
		if value, ok := dict.GetEntry(native.DictKey(runtime.String{Value: "body"})); ok {
			body = value.Value
		}
	} else if obj, ok := response.(runtime.NativeObject); ok && isResourceHandle(obj) {
		body = obj
	} else if _, ok := response.(runtime.Null); !ok {
		body = runtime.String{Value: response.Inspect()}
	}
	if obj, ok := body.(runtime.NativeObject); ok && isResourceHandle(obj) {
		kind, _ := native.HandleKindNamed(obj.Kind)
		fmt.Fprintf(e.stderr, "http.serve: handler error: response body cannot be %s; use web.http.serveFile(path) or the file's bytes\n", kind)
		w.Header().Del("Content-Length")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	switch body.(type) {
	case runtime.Null:
		defaultContentType(w.Header(), "")
	case runtime.Bytes, runtime.NativeObject:
		if httpBodyByteLen(body) == 0 {
			defaultContentType(w.Header(), "")
		} else {
			defaultContentType(w.Header(), "application/octet-stream")
		}
	default:
		if httpBodyByteLen(body) == 0 {
			defaultContentType(w.Header(), "")
		} else {
			defaultContentType(w.Header(), "text/plain; charset=utf-8")
		}
	}
	// A known-length body gets an explicit Content-Length so the response is not chunked and the connection can be kept alive (the cached-page and static-asset hot paths).
	if n := httpBodyByteLen(body); n >= 0 && w.Header().Get("Content-Length") == "" {
		w.Header().Set("Content-Length", strconv.Itoa(n))
	}
	if checked := checkedStatus(e.stderr, status); checked != status {
		w.Header().Del("Content-Length")
		w.WriteHeader(checked)
		return
	}
	w.WriteHeader(status)
	_ = e.writeHTTPBody(w, body)
}

// servableWithin returns the real path of target when it lies inside root, or "".
func servableWithin(root, target string) string {
	absRoot, rootErr := filepath.Abs(root)
	absTarget, targetErr := filepath.Abs(target)
	if rootErr != nil || targetErr != nil {
		return ""
	}
	realRoot, err := native.RealPath(absRoot)
	if err != nil {
		return ""
	}
	realTarget, err := native.RealPath(absTarget)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return realTarget
}

// defaultContentType keeps net/http from sniffing a body into text/html; an empty fallback only adds nosniff.
func defaultContentType(h http.Header, fallback string) {
	if fallback != "" && h.Get("Content-Type") == "" {
		h.Set("Content-Type", fallback)
	}
	if h.Get("X-Content-Type-Options") == "" {
		h.Set("X-Content-Type-Options", "nosniff")
	}
}

func isResourceHandle(obj runtime.NativeObject) bool {
	_, ok := native.HandleKindNamed(obj.Kind)
	return ok
}

// checkedStatus maps a status net/http would panic on to 500, so the client gets a response instead of a dropped connection.
func checkedStatus(stderr io.Writer, status int) int {
	if status >= 100 && status <= 999 {
		return status
	}
	fmt.Fprintf(stderr, "http.serve: handler error: invalid response status %d\n", status)
	return http.StatusInternalServerError
}

// httpBodyByteLen returns the byte length of a fully-buffered body, or -1 when the length is not known up front (e.g. a streamed file handle).
func httpBodyByteLen(body runtime.Value) int {
	switch b := body.(type) {
	case runtime.String:
		return len(b.Value)
	case runtime.Bytes:
		return len(b.Value)
	}
	return -1
}

func (e *Evaluator) writeHTTPBody(w http.ResponseWriter, body runtime.Value) error {
	switch body := body.(type) {
	case runtime.String:
		_, err := io.WriteString(w, body.Value)
		return err
	case runtime.Bytes:
		_, err := w.Write(body.Value)
		return err
	case runtime.NativeObject:
		if body.Kind == "IOBuffer" {
			buffer, err := e.bufferHandle(body.ID)
			if err != nil {
				_, _ = io.WriteString(w, body.Inspect())
				return err
			}
			_, err = io.Copy(w, bytes.NewReader(buffer.Bytes()))
			return err
		}
		_, err := io.WriteString(w, body.Inspect())
		return err
	case runtime.Null:
		return nil
	default:
		_, err := io.WriteString(w, body.Inspect())
		return err
	}
}

// dropConnection closes the client connection without a response, falling back to a bare 403 when it cannot be hijacked.
func dropConnection(w http.ResponseWriter) {
	if hijacker, ok := w.(http.Hijacker); ok {
		if conn, _, err := hijacker.Hijack(); err == nil {
			_ = conn.Close()
			return
		}
	}
	w.Header().Set("Connection", "close")
	w.WriteHeader(http.StatusForbidden)
}
