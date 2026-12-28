package evaluator

import (
	"net"
	"net/http"
	"net/http/httptest"
	goruntime "runtime"
	"testing"
	"time"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestHTTPClient_NoLongerReferenced_ClosesItsConnections(t *testing.T) {
	// Arrange
	closed := make(chan struct{}, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed <- struct{}{}
		}
	}
	server.Start()
	defer server.Close()
	fetchOnce(t, New(nil), server.URL)

	// Act
	deadline := time.After(20 * time.Second)
	for {
		goruntime.GC()
		select {
		// Assert
		case <-closed:
			return
		case <-deadline:
			t.Fatal("the connection of an unreachable client stayed open")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func fetchOnce(t *testing.T, e *Evaluator, url string) {
	t.Helper()
	e.ensureBuiltinTypes()
	call := &ast.CallExpression{Callee: &ast.Identifier{Value: "http.newClient"}}
	keepAlive := runtime.String{Value: "keepAlive"}
	options := runtime.DictFromEntries(map[string]runtime.DictEntry{
		native.DictKey(keepAlive): {Key: keepAlive, Value: runtime.Bool{Value: true}},
	}, nil)
	client, err := e.httpNewClient(call, []runtime.Value{options})
	if err != nil {
		t.Fatal(err)
	}
	instance := client.(*runtime.Instance)
	if _, err := instance.Class.Methods["get"][0].Native(instance, []runtime.Value{runtime.String{Value: url}}); err != nil {
		t.Fatal(err)
	}
}
