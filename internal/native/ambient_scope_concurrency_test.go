package native

import (
	"sync"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestAmbientTypesInScope_ConcurrentFirstUseAgrees(t *testing.T) {
	program := parser.New(lexer.New("type Client = int;\nfunc f<Request>(Request r): Request { return r; }\nResponse r = null;\n")).ParseProgram()
	for range 50 {
		inScope := AmbientTypesInScope(program)
		var wg sync.WaitGroup
		for range 16 {
			wg.Go(func() {
				_, client := inScope("Client")
				_, request := inScope("Request")
				target, response := inScope("Response")
				if client || request || !response || target != "http.Response" {
					t.Errorf("Client %v, Request %v, Response %v %q", client, request, response, target)
				}
			})
		}
		wg.Wait()
	}
}
