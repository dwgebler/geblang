package evaluator

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
	"net"
	"sync/atomic"
	"time"
)

// idleConn bounds each read and write by timeout until the handler sets its own deadline.
type idleConn struct {
	net.Conn
	timeout time.Duration
	manual  atomic.Bool
}

func (c *idleConn) Read(b []byte) (int, error) {
	if !c.manual.Load() {
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Read(b)
}

func (c *idleConn) Write(b []byte) (int, error) {
	if !c.manual.Load() {
		_ = c.Conn.SetWriteDeadline(time.Now().Add(c.timeout))
	}
	return c.Conn.Write(b)
}

func (c *idleConn) SetDeadline(t time.Time) error {
	c.manual.Store(true)
	return c.Conn.SetDeadline(t)
}

func (c *idleConn) SetReadDeadline(t time.Time) error {
	c.manual.Store(true)
	return c.Conn.SetReadDeadline(t)
}

func (c *idleConn) SetWriteDeadline(t time.Time) error {
	c.manual.Store(true)
	return c.Conn.SetWriteDeadline(t)
}

func withIdleTimeout(conn net.Conn, timeout time.Duration) net.Conn {
	if timeout <= 0 {
		return conn
	}
	return &idleConn{Conn: conn, timeout: timeout}
}

// parseNetIdleTimeout reads opts.idleTimeoutMs for net.serve; 0 or absent disables it.
func parseNetIdleTimeout(opts runtime.Value, label string) (time.Duration, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return 0, nil
	}
	v, ok := dictField(dict, "idleTimeoutMs")
	if !ok {
		return 0, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s opts.idleTimeoutMs must be a non-negative int", label)
	}
	return time.Duration(n) * time.Millisecond, nil
}
