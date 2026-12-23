package evaluator

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"net"
	"strconv"
	"time"
)

func closeNetHandle(handle *netHandle) error {
	if handle.listener != nil {
		return closeResource(handle.listener)
	}
	if handle.conn != nil {
		return closeResource(handle.conn)
	}
	if handle.packet != nil {
		return closeResource(handle.packet)
	}
	return nil
}

func netJoinHostPort(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects exactly two arguments", call.Callee.String())
	}
	host, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s host must be string", call.Callee.String())
	}
	if n, isInt := native.AsInt64(args[1]); isInt {
		if n < 0 || n > 65535 {
			return nil, native.OptionValueError("%s port %d is out of range 0-65535", call.Callee.String(), n)
		}
		return runtime.String{Value: net.JoinHostPort(host.Value, strconv.FormatInt(n, 10))}, nil
	}
	port, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s port must be int or string", call.Callee.String())
	}
	return runtime.String{Value: net.JoinHostPort(host.Value, port.Value)}, nil
}

func netSplitHostPort(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	addr, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "host", runtime.String{Value: host})
	putDict(entries, "port", runtime.String{Value: port})
	return runtime.DictFromEntries(entries, nil), nil
}

func netLookupHost(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	host, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	addrs, err := net.LookupHost(host)
	if err != nil {
		return nil, err
	}
	values := make([]runtime.Value, 0, len(addrs))
	for _, addr := range addrs {
		values = append(values, runtime.String{Value: addr})
	}
	return &runtime.List{Elements: values}, nil
}

func (e *Evaluator) netListenTCP(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	addr, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	native.ShrinkHeapFloorForServer()
	return e.registerNetHandle(e.callOwner(call), &netHandle{listener: listener}), nil
}

func (e *Evaluator) netConnectTCP(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects (address, opts?)", call.Callee.String())
	}
	addr, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s address must be string", call.Callee.String())
	}
	host, _, err := net.SplitHostPort(addr.Value)
	if err != nil {
		return nil, err
	}
	var opts runtime.Value
	if len(args) == 2 {
		opts = args[1]
	}
	conn, err := dialTCPWithOptions(call.Callee.String(), host, addr.Value, opts)
	if err != nil {
		return nil, err
	}
	return e.registerNetHandle(e.callOwner(call), &netHandle{conn: conn}), nil
}

// dialTCPWithOptions dials addr honouring the "tls" (bool or client TLS dict) and "timeoutMs" options.
func dialTCPWithOptions(label, host, addr string, optsVal runtime.Value) (net.Conn, error) {
	dialer := &net.Dialer{}
	var tlsCfg *tls.Config
	if optsVal != nil {
		opts, ok := optsVal.(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("%s options must be a dict", label)
		}
		if err := native.CheckOptionKeys(opts, label, netDialOptionKeys); err != nil {
			return nil, err
		}
		if v, found := dictField(opts, "tls"); found {
			cfg, err := netClientTLSConfig(v, host, label)
			if err != nil {
				return nil, err
			}
			tlsCfg = cfg
		}
		if v, found := dictField(opts, "timeoutMs"); found {
			n, ok := native.AsInt64(v)
			if !ok || n < 0 {
				return nil, native.OptionValueError("%s options.timeoutMs must be a non-negative int", label)
			}
			dialer.Timeout = time.Duration(n) * time.Millisecond
		}
	}
	if tlsCfg != nil {
		return (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).Dial("tcp", addr)
	}
	return dialer.Dial("tcp", addr)
}

// netClientTLSConfig returns nil for tls:false, so the dial stays plain TCP.
func netClientTLSConfig(v runtime.Value, host, label string) (*tls.Config, error) {
	switch x := v.(type) {
	case runtime.Bool:
		if !x.Value {
			return nil, nil
		}
		return &tls.Config{ServerName: host}, nil
	case runtime.Dict:
		if err := native.CheckOptionKeys(x, label+" tls", clientTLSKeys); err != nil {
			return nil, err
		}
		cfg, err := clientTLSConfig(x, label)
		if err != nil {
			return nil, err
		}
		if cfg == nil {
			cfg = &tls.Config{}
		}
		if _, ok := dictField(x, "serverName"); !ok {
			cfg.ServerName = host
		}
		return cfg, nil
	default:
		return nil, native.OptionValueError("%s options.tls must be bool or dict", label)
	}
}

func (e *Evaluator) netAccept(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects listener", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.ListenerHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.listener == nil {
		return nil, fmt.Errorf("%s handle is not a listener", call.Callee.String())
	}
	conn, err := handle.listener.Accept()
	if err != nil {
		return nil, err
	}
	return e.registerNetHandle(e.callOwner(call), &netHandle{conn: conn}), nil
}

func (e *Evaluator) netRead(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects connection and byte count", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.conn == nil {
		return nil, fmt.Errorf("%s handle is not a connection", call.Callee.String())
	}
	size, err := int64Argument(call, args[1], "byte count")
	if err != nil {
		return nil, err
	}
	if size < 0 || size > 1<<30 {
		return nil, fmt.Errorf("%s byte count out of range", call.Callee.String())
	}
	buf := make([]byte, size)
	read, err := handle.conn.Read(buf)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return runtime.Bytes{Value: buf[:read]}, nil
}

func (e *Evaluator) netWrite(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects connection and data", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.conn == nil {
		return nil, fmt.Errorf("%s handle is not a connection", call.Callee.String())
	}
	data, err := bytesFromStringOrBytes(call, args[1], "data")
	if err != nil {
		return nil, err
	}
	written, err := handle.conn.Write(data)
	if err != nil {
		return nil, err
	}
	return runtime.NewInt64(int64(written)), nil
}

func (e *Evaluator) netSetDeadline(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects handle and timeout milliseconds", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle, native.ListenerHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	timeoutMs, err := int64Argument(call, args[1], "timeout milliseconds")
	if err != nil {
		return nil, err
	}
	if timeoutMs < 0 {
		return nil, native.OptionValueError("%s timeout milliseconds must be >= 0", call.Callee.String())
	}
	return runtime.Null{}, setNetHandleDeadline(handle, time.Now().Add(time.Duration(timeoutMs)*time.Millisecond))
}

func (e *Evaluator) netClearDeadline(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects handle", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle, native.ListenerHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	return runtime.Null{}, setNetHandleDeadline(handle, time.Time{})
}

func (e *Evaluator) netClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects handle", call.Callee.String())
	}
	id, _, err := native.HandleIDOf(args[0], native.SocketHandle, native.ListenerHandle)
	if err != nil {
		return nil, err
	}
	e.netMu.Lock()
	handle, ok := e.netHandles[id]
	if ok {
		delete(e.netHandles, id)
		e.releaseHandle(id)
	}
	e.netMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown net handle %d", id)
	}
	return runtime.Null{}, closeNetHandle(handle)
}

func (e *Evaluator) netLocalAddr(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects handle", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle, native.ListenerHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	switch {
	case handle.listener != nil:
		return runtime.String{Value: handle.listener.Addr().String()}, nil
	case handle.conn != nil:
		return runtime.String{Value: handle.conn.LocalAddr().String()}, nil
	case handle.packet != nil:
		return runtime.String{Value: handle.packet.LocalAddr().String()}, nil
	default:
		return runtime.String{Value: ""}, nil
	}
}

func (e *Evaluator) netRemoteAddr(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects connection", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.conn == nil {
		return nil, fmt.Errorf("%s handle is not a connection", call.Callee.String())
	}
	return runtime.String{Value: handle.conn.RemoteAddr().String()}, nil
}

func (e *Evaluator) netListenUDP(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	addr, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	packet, err := net.ListenPacket("udp", addr)
	if err != nil {
		return nil, err
	}
	return e.registerNetHandle(e.callOwner(call), &netHandle{packet: packet}), nil
}

func (e *Evaluator) netDialUDP(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	addr, err := singleStringValue(call, args)
	if err != nil {
		return nil, err
	}
	conn, err := net.Dial("udp", addr)
	if err != nil {
		return nil, err
	}
	return e.registerNetHandle(e.callOwner(call), &netHandle{conn: conn}), nil
}

func (e *Evaluator) netReadFrom(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects packet socket and byte count", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.packet == nil {
		return nil, fmt.Errorf("%s handle is not a packet socket", call.Callee.String())
	}
	size, err := int64Argument(call, args[1], "byte count")
	if err != nil {
		return nil, err
	}
	if size < 0 || size > 1<<30 {
		return nil, fmt.Errorf("%s byte count out of range", call.Callee.String())
	}
	buf := make([]byte, size)
	read, addr, err := handle.packet.ReadFrom(buf)
	if err != nil {
		return nil, err
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "addr", runtime.String{Value: addr.String()})
	putDict(entries, "data", runtime.Bytes{Value: buf[:read]})
	return runtime.DictFromEntries(entries, nil), nil
}

func (e *Evaluator) netWriteTo(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("%s expects packet socket, address, and data", call.Callee.String())
	}
	handle, err := e.netHandle(args[0], native.SocketHandle)
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if handle.packet == nil {
		return nil, fmt.Errorf("%s handle is not a packet socket", call.Callee.String())
	}
	addr, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s address must be string", call.Callee.String())
	}
	udpAddr, err := net.ResolveUDPAddr("udp", addr.Value)
	if err != nil {
		return nil, err
	}
	data, err := bytesFromStringOrBytes(call, args[2], "data")
	if err != nil {
		return nil, err
	}
	written, err := handle.packet.WriteTo(data, udpAddr)
	if err != nil {
		return nil, err
	}
	return runtime.NewInt64(int64(written)), nil
}

func (e *Evaluator) registerNetHandle(owner *Evaluator, handle *netHandle) runtime.Value {
	e.netMu.Lock()
	defer e.netMu.Unlock()
	hid := e.newHandleIDFor(owner)
	ensureMap(&e.netHandles)[hid] = handle
	if handle.listener != nil {
		return native.ListenerHandle.Value(hid)
	}
	return native.SocketHandle.Value(hid)
}

func (e *Evaluator) netHandle(value runtime.Value, kinds ...native.HandleKind) (*netHandle, error) {
	id, _, err := native.HandleIDOf(value, kinds...)
	if err != nil {
		return nil, err
	}
	e.netMu.Lock()
	handle, ok := e.netHandles[id]
	e.netMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown net handle %d", id)
	}
	return handle, nil
}

// netDial opens a TCP (or TLS) connection and returns a dict with
// the connection handle, an IOStream wrapping the conn, and local /
// remote address strings. Mirrors the F4 proc.spawn shape so the
// stdlib `net.Socket` class can hand back ready-made IOStream values
// for read / write / readLine / lines / close.
//
// Args: (host: string, port: int, opts: dict<string, any> = {})
// Recognised opts: "tls" (bool or client TLS dict) and "timeoutMs" (int)
// for connect timeout.
func (e *Evaluator) netDial(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects (host, port, opts?)", call.Callee.String())
	}
	host, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s host must be string", call.Callee.String())
	}
	port, ok := native.AsInt64(args[1])
	if !ok {
		return nil, native.OptionValueError("%s port must be int", call.Callee.String())
	}
	var opts runtime.Value
	if len(args) == 3 {
		opts = args[2]
	}
	addr := net.JoinHostPort(host.Value, strconv.FormatInt(port, 10))
	conn, err := dialTCPWithOptions(call.Callee.String(), host.Value, addr, opts)
	if err != nil {
		return nil, err
	}
	netHandleValue := e.registerNetHandle(e.callOwner(call), &netHandle{conn: conn})
	streamHandle := &ioStreamHandle{name: "net socket", reader: conn, writer: conn, closer: conn, network: true}
	streamValue := e.registerIOStream(e.callOwner(call), streamHandle)
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "handle", netHandleValue)
	putDict(entries, "stream", streamValue)
	putDict(entries, "localAddr", runtime.String{Value: conn.LocalAddr().String()})
	putDict(entries, "remoteAddr", runtime.String{Value: conn.RemoteAddr().String()})
	return runtime.DictFromEntries(entries, nil), nil
}

// netServe binds a listener, spawns an accept-loop goroutine, and
// dispatches each accepted connection to the user's handler callback
// as a Socket-shaped dict. The handler runs in a child evaluator so
// captured module-level state is observable; the wrap-bridge route
// is used on the VM side. Returns a server handle for shutdown.
const defaultNetMaxConnections = 10000

var (
	netDialOptionKeys  = []string{"tls", "timeoutMs"}
	netServeOptionKeys = []string{"maxConcurrent", "queueSize", "onOverload", "shareHandler", "ipBlocklist", "idleTimeoutMs", "maxConnections"}
)

func (e *Evaluator) netServe(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 3 || len(args) > 4 {
		return nil, fmt.Errorf("%s expects (host, port, handler, opts?)", call.Callee.String())
	}
	host, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s host must be string", call.Callee.String())
	}
	port, ok := native.AsInt64(args[1])
	if !ok {
		return nil, native.OptionValueError("%s port must be int", call.Callee.String())
	}
	handler, ok := args[2].(runtime.Function)
	if !ok {
		return nil, native.OptionValueError("%s handler must be a function", call.Callee.String())
	}
	pool, err := serverPoolFromArgs(args, 3, call.Callee.String())
	if err != nil {
		return nil, err
	}
	var optsArg runtime.Value = runtime.Null{}
	if len(args) == 4 {
		optsArg = args[3]
		if err := native.CheckOptionKeys(optsArg.(runtime.Dict), call.Callee.String(), netServeOptionKeys); err != nil {
			return nil, err
		}
	}
	share, err := parseShareHandler(optsArg, call.Callee.String())
	if err != nil {
		return nil, err
	}
	blocklist, err := parseIPBlocklist(optsArg, call.Callee.String())
	if err != nil {
		return nil, err
	}
	idleTimeout, err := parseNetIdleTimeout(optsArg, call.Callee.String())
	if err != nil {
		return nil, err
	}
	maxConns, err := parseMaxConnections(optsArg, call.Callee.String(), defaultNetMaxConnections)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host.Value, strconv.FormatInt(port, 10))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	native.ShrinkHeapFloorForServer()
	listener = withConnLimit(withIPBlocklist(listener, blocklist), maxConns)
	server := &netServerHandle{listener: listener, pool: pool}
	e.netServerMu.Lock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.netServers)[id] = server
	e.netServerMu.Unlock()
	server.wg.Add(1)
	if !share {
		runtime.BeginIsolation()
	} else {
		runtime.AsyncEnter()
	}
	go func() {
		defer server.wg.Done()
		if !share {
			defer runtime.EndIsolation()
		} else {
			defer runtime.AsyncLeave()
		}
		acceptLoop(listener, func(accepted net.Conn) {
			handlerConn := withIdleTimeout(accepted, idleTimeout)
			if pool != nil && !pool.IsUnbounded() {
				if err := pool.Acquire(context.Background()); err != nil {
					_ = handlerConn.Close()
					return
				}
			}
			server.wg.Add(1)
			if !share {
				runtime.BeginIsolation()
			} else {
				runtime.AsyncEnter()
			}
			go func() {
				defer server.wg.Done()
				if !share {
					defer runtime.EndIsolation()
				} else {
					defer runtime.AsyncLeave()
				}
				if pool != nil && !pool.IsUnbounded() {
					defer pool.Release()
				}
				child := e.childForCallback()
				defer child.Cleanup()
				defer recoverHandlerPanic(e.stderr, "net.serve")
				defer child.startDebugThread("net connection")()
				connHandle := child.registerNetHandle(child.scope, &netHandle{conn: handlerConn})
				streamHandle := &ioStreamHandle{name: "net socket", reader: handlerConn, writer: handlerConn, closer: handlerConn, network: true}
				streamValue := child.registerIOStream(child.scope, streamHandle)
				entries := map[string]runtime.DictEntry{}
				putDict(entries, "handle", connHandle)
				putDict(entries, "stream", streamValue)
				putDict(entries, "localAddr", runtime.String{Value: handlerConn.LocalAddr().String()})
				putDict(entries, "remoteAddr", runtime.String{Value: handlerConn.RemoteAddr().String()})
				socketDict := runtime.DictFromEntries(entries, nil)
				// Per-connection isolation unless shareHandler: clone the handler so concurrent connections don't share/race its captured state (parity with the bytecode VM).
				callbackHandler := handler
				if handler.Native == nil && !share {
					callbackHandler = e.isolateHandler(child, handler)
				}
				if _, err := child.applyFunction(callbackHandler, []runtime.Value{socketDict}); err != nil {
					headline, _ := serveErrorParts(err)
					fmt.Fprintf(e.stderr, "net.serve: handler error: %s\n", headline)
				}
			}()
		})
	}()
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "handle", native.NetServerHandle.Value(id))
	putDict(entries, "localAddr", runtime.String{Value: listener.Addr().String()})
	return runtime.DictFromEntries(entries, nil), nil
}

// netCloseListener stops an accept-loop and joins the goroutine so
// callers can rely on reads of callback-touched state to happen
// after the last handler invocation.
func (e *Evaluator) netCloseListener(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects (server handle)", call.Callee.String())
	}
	id, err := native.NetServerHandle.ID(args[0])
	if err != nil {
		return nil, err
	}
	e.netServerMu.Lock()
	server, ok := e.netServers[id]
	if ok {
		delete(e.netServers, id)
		e.releaseHandle(id)
	}
	e.netServerMu.Unlock()
	if !ok {
		return runtime.Null{}, nil
	}
	return runtime.Null{}, stopNetServerHandle(server)
}

func stopNetServerHandle(server *netServerHandle) error {
	if server == nil || server.stopped {
		return nil
	}
	server.stopped = true
	err := server.listener.Close()
	server.wg.Wait()
	if err != nil && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

func setNetHandleDeadline(handle *netHandle, deadline time.Time) error {
	type deadliner interface {
		SetDeadline(time.Time) error
	}
	switch {
	case handle.listener != nil:
		deadlineListener, ok := handle.listener.(deadliner)
		if !ok {
			return fmt.Errorf("listener does not support deadlines")
		}
		return deadlineListener.SetDeadline(deadline)
	case handle.conn != nil:
		return handle.conn.SetDeadline(deadline)
	case handle.packet != nil:
		return handle.packet.SetDeadline(deadline)
	default:
		return nil
	}
}

func acceptLoop(listener net.Listener, onConn func(net.Conn)) {
	var backoff time.Duration
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Back off instead of exiting so fd exhaustion from a connection flood cannot stop the server for good.
			backoff = acceptBackoff(backoff)
			time.Sleep(backoff)
			continue
		}
		backoff = 0
		onConn(conn)
	}
}

func acceptBackoff(previous time.Duration) time.Duration {
	if previous == 0 {
		return 5 * time.Millisecond
	}
	if next := previous * 2; next < time.Second {
		return next
	}
	return time.Second
}

// recoverHandlerPanic keeps an engine panic in one connection or task from taking down the process.
func recoverHandlerPanic(stderr io.Writer, label string) {
	if r := recover(); r != nil {
		fmt.Fprintf(stderr, "%s: internal error: %v\n", label, r)
	}
}
