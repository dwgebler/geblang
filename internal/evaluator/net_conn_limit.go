package evaluator

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
	"net"
	"sync"
)

// connLimitListener holds Accept until an open connection closes, so excess clients wait in the kernel backlog.
type connLimitListener struct {
	net.Listener
	slots     chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func (l *connLimitListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: conn, release: func() { <-l.slots }}, nil
}

func (l *connLimitListener) Close() error {
	l.closeOnce.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type limitedConn struct {
	net.Conn
	release func()
	once    sync.Once
}

func (c *limitedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

func withConnLimit(listener net.Listener, max int) net.Listener {
	if max <= 0 {
		return listener
	}
	return &connLimitListener{Listener: listener, slots: make(chan struct{}, max), done: make(chan struct{})}
}

// parseMaxConnections reads opts.maxConnections, falling back to def when absent; 0 means unlimited.
func parseMaxConnections(opts runtime.Value, label string, def int) (int, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return def, nil
	}
	v, ok := dictField(dict, "maxConnections")
	if !ok {
		return def, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s opts.maxConnections must be a non-negative int", label)
	}
	return int(n), nil
}
