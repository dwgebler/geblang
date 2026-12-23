package evaluator

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	gruntime "geblang/internal/runtime"

	gorillawebsocket "github.com/gorilla/websocket"
)

func pipeClosed(t *testing.T, peer net.Conn) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := peer.Read(make([]byte, 1))
		done <- err
	}()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatalf("read after close = %v, want EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("connection is still open")
	}
}

func TestServerInflight_ConnectionTrackedBeforeTheCutoff_IsClosedByIt(t *testing.T) {
	inflight := newServerInflight()
	conn, peer := net.Pipe()
	defer peer.Close()
	untrack := inflight.track(conn)
	defer untrack()

	inflight.closeUpgraded()

	pipeClosed(t, peer)
}

func TestServerInflight_ConnectionTrackedAfterTheCutoff_IsClosedAtOnce(t *testing.T) {
	inflight := newServerInflight()
	inflight.closeUpgraded()
	conn, peer := net.Pipe()
	defer peer.Close()

	untrack := inflight.track(conn)
	defer untrack()

	pipeClosed(t, peer)
}

func TestWebSocketUpgradeFinishingAfterTheCutoff_IsClosedAndItsHandlerReturns(t *testing.T) {
	e := New(io.Discard)
	inflight := newServerInflight()
	readErr := make(chan error, 1)
	handler := gruntime.Function{Native: func(this *gruntime.Instance, args []gruntime.Value) (gruntime.Value, error) {
		wsHandler := gruntime.Function{Native: func(this *gruntime.Instance, args []gruntime.Value) (gruntime.Value, error) {
			h, err := e.websocketHandle(args[0])
			if err != nil {
				return nil, err
			}
			_, _, err = h.conn.ReadMessage()
			readErr <- err
			return gruntime.Null{}, nil
		}}
		entries := map[string]gruntime.DictEntry{}
		putDict(entries, "websocket", wsHandler)
		return gruntime.DictFromEntries(entries, nil), nil
	}}
	server := newLocalHTTPTestServer(t, inflight.wrap(e.httpHandler(handler, nil, nil, 0, false, false, handlerLimits{inflight: inflight})))
	defer server.Close()
	upgraded := make(chan struct{})
	resume := make(chan struct{})
	afterWebSocketUpgrade = func() {
		close(upgraded)
		<-resume
	}
	defer func() { afterWebSocketUpgrade = nil }()
	conn, _, err := gorillawebsocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	<-upgraded

	inflight.closeUpgraded()
	close(resume)

	select {
	case err := <-readErr:
		if err == nil {
			t.Fatal("handler read a message from a connection closed at the cutoff")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("upgraded connection stayed open after the cutoff")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !inflight.wait(ctx) {
		t.Fatal("handler still running after the cutoff closed its connection")
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("client still connected after the cutoff")
	}
}
