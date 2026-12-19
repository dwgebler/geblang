package evaluator

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func startTrackedServer(t *testing.T, handler http.HandlerFunc) (*http.Server, string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	closeUnstartedConnsOnShutdown(server)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
	return server, listener.Addr().String()
}

func TestShutdown_ConnectionWithoutRequest_DoesNotDelayDrain(t *testing.T) {
	server, addr := startTrackedServer(t, func(w http.ResponseWriter, r *http.Request) {})
	idle, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	start := time.Now()
	err = server.Shutdown(ctx)
	took := time.Since(start)

	if err != nil || took > time.Second {
		t.Fatalf("shutdown returned %v after %v; want nil well before the deadline", err, took)
	}
}

func TestShutdown_RequestInFlight_FinishesBeforeDrainCompletes(t *testing.T) {
	started := make(chan struct{})
	server, addr := startTrackedServer(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	})
	type result struct {
		body string
		err  error
	}
	got := make(chan result, 1)
	go func() {
		res, err := http.Get("http://" + addr + "/")
		if err != nil {
			got <- result{err: err}
			return
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		got <- result{string(data), err}
	}()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(ctx)
	res := <-got

	if shutdownErr != nil || res.err != nil || res.body != "done" {
		t.Fatalf("shutdown=%v request=%q err=%v; want the in-flight request to finish and the drain to succeed", shutdownErr, res.body, res.err)
	}
}

func TestShutdown_ClosedTLSHandshake_IsNotLoggedButRealFailuresAre(t *testing.T) {
	logged := &lockedBuffer{}
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	ts.Config.ErrorLog = log.New(logged, "http.listen: ", 0)
	closeUnstartedConnsOnShutdown(ts.Config)
	ts.StartTLS()
	defer ts.Close()
	addr := ts.Listener.Addr().String()
	garbage, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = garbage.Write([]byte("not a tls hello\r\n\r\n"))
	_, _ = io.ReadAll(garbage)
	garbage.Close()
	idle, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	shutdownErr := ts.Config.Shutdown(ctx)
	time.Sleep(50 * time.Millisecond)

	lines := strings.Count(logged.String(), "TLS handshake error")
	if shutdownErr != nil || lines != 1 || strings.Contains(logged.String(), "use of closed network connection") {
		t.Fatalf("shutdown=%v log=%q; want one logged failure for the bad client and none for the closed idle one", shutdownErr, logged.String())
	}
}
