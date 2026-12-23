package evaluator

import (
	"context"
	"net"
	"net/http"
	"sync"
)

// serverInflight counts a listener's running handlers and holds its upgraded connections, which http.Server.Close does not reach.
type serverInflight struct {
	mu       sync.Mutex
	running  int
	idle     chan struct{}
	upgraded map[net.Conn]struct{}
	cut      bool
}

func newServerInflight() *serverInflight {
	return &serverInflight{upgraded: map[net.Conn]struct{}{}}
}

func (s *serverInflight) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.running++
		s.mu.Unlock()
		defer s.leave()
		next.ServeHTTP(w, r)
	})
}

func (s *serverInflight) leave() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running--
	if s.running == 0 && s.idle != nil {
		close(s.idle)
		s.idle = nil
	}
}

// wait blocks until no handler runs or ctx ends; it reports whether the handlers finished.
func (s *serverInflight) wait(ctx context.Context) bool {
	s.mu.Lock()
	if s.running == 0 {
		s.mu.Unlock()
		return true
	}
	if s.idle == nil {
		s.idle = make(chan struct{})
	}
	idle := s.idle
	s.mu.Unlock()
	select {
	case <-idle:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *serverInflight) track(conn net.Conn) func() {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The HTTP server stops owning a connection before the upgrade returns, so one registered after the cutoff closes here.
	if s.cut {
		_ = conn.Close()
		return func() {}
	}
	s.upgraded[conn] = struct{}{}
	return func() {
		s.mu.Lock()
		delete(s.upgraded, conn)
		s.mu.Unlock()
	}
}

func (s *serverInflight) closeUpgraded() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cut = true
	for conn := range s.upgraded {
		_ = conn.Close()
	}
}
