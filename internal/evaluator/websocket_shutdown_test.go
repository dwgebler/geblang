package evaluator

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"geblang/internal/runtime"

	"github.com/gorilla/websocket"
)

func openTestWebSocket(t *testing.T, e *Evaluator) runtime.Value {
	t.Helper()
	server := newLocalHTTPTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err == nil {
			_, _, _ = conn.ReadMessage()
			_ = conn.Close()
		}
	}))
	t.Cleanup(server.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return e.registerClientWebSocket(e, conn, wsOptions{})
}

func TestWebSocketClose_AfterTheShutdownClosedIt_DoesNothing(t *testing.T) {
	e := New(io.Discard)
	handle := openTestWebSocket(t, e)
	if err := e.Cleanup(); err != nil {
		t.Fatal(err)
	}

	_, err := e.websocketClose(syntheticCall("websocket.close"), []runtime.Value{handle})

	if err != nil {
		t.Fatalf("closing after the shutdown: %v", err)
	}
}

func TestWebSocketClose_TwiceByTheProgram_StillFails(t *testing.T) {
	e := New(io.Discard)
	handle := openTestWebSocket(t, e)
	if _, err := e.websocketClose(syntheticCall("websocket.close"), []runtime.Value{handle}); err != nil {
		t.Fatal(err)
	}

	_, before := e.websocketClose(syntheticCall("websocket.close"), []runtime.Value{handle})
	if err := e.Cleanup(); err != nil {
		t.Fatal(err)
	}
	_, after := e.websocketClose(syntheticCall("websocket.close"), []runtime.Value{handle})

	if before == nil || after == nil {
		t.Fatalf("second close: %v, and after the shutdown: %v", before, after)
	}
}
