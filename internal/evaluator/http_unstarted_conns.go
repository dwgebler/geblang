package evaluator

import (
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
)

// unstartedConns closes connections that never began a request when shutdown starts; Go waits up to 5s for them.
type unstartedConns struct {
	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed map[string]struct{}
	log    io.Writer
}

func closeUnstartedConnsOnShutdown(server *http.Server) {
	u := &unstartedConns{conns: map[net.Conn]struct{}{}, closed: map[string]struct{}{}}
	server.ConnState = u.observe
	server.RegisterOnShutdown(u.closeAll)
	if server.ErrorLog != nil {
		u.log = server.ErrorLog.Writer()
		server.ErrorLog = log.New(u, server.ErrorLog.Prefix(), server.ErrorLog.Flags())
	}
}

func (u *unstartedConns) observe(conn net.Conn, state http.ConnState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if state == http.StateNew {
		u.conns[conn] = struct{}{}
		return
	}
	delete(u.conns, conn)
}

func (u *unstartedConns) closeAll() {
	u.mu.Lock()
	defer u.mu.Unlock()
	for conn := range u.conns {
		u.closed[conn.RemoteAddr().String()] = struct{}{}
		_ = conn.Close()
		delete(u.conns, conn)
	}
}

// Write drops the handshake error that closing a TLS connection mid-handshake produces.
func (u *unstartedConns) Write(p []byte) (int, error) {
	line := string(p)
	u.mu.Lock()
	for addr := range u.closed {
		if strings.Contains(line, "TLS handshake error from "+addr+":") {
			delete(u.closed, addr)
			u.mu.Unlock()
			return len(p), nil
		}
	}
	u.mu.Unlock()
	return u.log.Write(p)
}
