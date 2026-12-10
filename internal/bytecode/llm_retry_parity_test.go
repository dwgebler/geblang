package bytecode_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestLLMRetriesErrorsAndUsage_MatchOnBothBackends(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		mu.Lock()
		hits[r.URL.Path]++
		n := hits[r.URL.Path]
		mu.Unlock()
		switch {
		case r.URL.Path == "/flaky/v1/messages" && n%4 != 3:
			w.Header().Set("Retry-After-Ms", "1")
			w.WriteHeader(529)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"overloaded_error"}}`)
		case r.URL.Path == "/flaky/v1/messages":
			_, _ = io.WriteString(w, `{"stop_reason":"end_turn","content":[{"type":"text","text":"ok"}],`+
				`"usage":{"input_tokens":3,"output_tokens":2,"cache_read_input_tokens":40,"cache_creation_input_tokens":5}}`)
		case r.URL.Path == "/bad/v1/messages":
			w.Header().Set("Request-Id", "req_9")
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error"}}`)
		case r.URL.Path == "/stream/v1/messages":
			_, _ = io.WriteString(w, "data: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7,\"output_tokens\":1}}}\n\n"+
				"data: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n"+
				"data: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hi\"}}\n\n"+
				"data: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":6}}\n\n")
		default:
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
func usage(dict<string, any> u): string {
    return "${u["inputTokens"]} ${u["outputTokens"]} ${u["cacheReadTokens"]} ${u["cacheWriteTokens"]} ${u["reasoningTokens"]} ${u["totalTokens"]}";
}
list<dict<string, any>> hi = [{"role": "user", "content": "Hi"}];
let flaky = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `/flaky"});
let r = flaky.chat(hi, {"model": "m"});
io.println("${r["content"]} " + usage(r["usage"] as dict<string, any>));
let bad = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `/bad"});
try {
    bad.chat(hi, {"model": "m"});
} catch (llm.LlmError e) {
    io.println("${e.status} ${e.errorType} ${e.retryable} ${e.requestId} ${e.retryAfterMs}");
}
let once = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `/flaky", "maxRetries": 0});
try {
    once.chat(hi, {"model": "m"});
} catch (llm.LlmError e) {
    io.println("${e.status} ${e.errorType} ${e.retryable} ${e.retryAfterMs}");
}
let streamer = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `/stream"});
let s = streamer.chatStream(hi, {"model": "m"}, func(string _): void {});
io.println("${s["content"]} " + usage(s["usage"] as dict<string, any>));
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "ok 3 2 40 5 0 50\n" +
		"400 invalid_request_error false req_9 0\n" +
		"529 overloaded_error true 1\n" +
		"Hi 7 6 0 0 0 13\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits["/flaky/v1/messages"] != 8 || hits["/bad/v1/messages"] != 2 {
		t.Fatalf("request counts %v; want 8 flaky (3+1 per backend) and 2 bad (1 per backend)", hits)
	}
}
