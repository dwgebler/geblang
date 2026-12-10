package bytecode_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const responsesToolReply = `{"model":"gpt-6.2-sol","status":"completed","output":[` +
	`{"type":"reasoning","id":"rs_1","encrypted_content":"enc-abc","summary":[]},` +
	`{"type":"function_call","id":"fc_1","call_id":"call_1","name":"read_file","arguments":"{\"path\":\"app.py\"}"}],` +
	`"usage":{"input_tokens":120,"input_tokens_details":{"cached_tokens":100},"output_tokens":30,"total_tokens":150}}`

const responsesTextReply = `{"model":"gpt-6.2-sol","status":"completed","output":[` +
	`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done."}]}],` +
	`"usage":{"input_tokens":200,"output_tokens":5,"total_tokens":205}}`

func TestLLMOpenaiResponsesToolLoop_MatchesOnBothBackends(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil || r.URL.Path != "/v1/responses" {
			t.Errorf("%s: unexpected request %q", r.URL.Path, raw)
		}
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		if strings.Contains(string(raw), "function_call_output") {
			_, _ = io.WriteString(w, responsesTextReply)
			return
		}
		_, _ = io.WriteString(w, responsesToolReply)
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
let c = llm.client({"provider": "openai", "apiKey": "sk", "endpoint": "` + srv.URL + `", "api": "responses"});
dict<string, any> opts = {"model": "gpt-6.2-sol", "maxTokens": 500,
    "tools": [{"name": "read_file", "description": "Read", "parameters": {"type": "object"}}]};
list<dict<string, any>> messages = [{"role": "user", "content": "Review"}];
let first = c.chat(messages, opts);
let call = (first["toolCalls"] as list<any>)[0] as dict<string, any>;
io.println("${first["stopReason"]} ${call["id"]} ${call["name"]} ${call["arguments"]} ${first["usage"]}");
messages.push({"role": "assistant", "blocks": first["blocks"]});
messages.push({"role": "tool", "toolCallId": call["id"], "content": "print(1)"});
let second = c.chat(messages, opts);
io.println("${second["stopReason"]} ${second["content"]} ${second["usage"]}");
`

	ev, vm := parityOutputsStdlib(t, src)

	want := `tool_calls call_1 read_file {"path": "app.py"} {"inputTokens": 20, "outputTokens": 30, "cacheReadTokens": 100, "cacheWriteTokens": 0, "reasoningTokens": 0, "totalTokens": 150, ` +
		`"raw": {"input_tokens": 120, "input_tokens_details": {"cached_tokens": 100}, "output_tokens": 30, "total_tokens": 150}}` + "\n" +
		`stop Done. {"inputTokens": 200, "outputTokens": 5, "cacheReadTokens": 0, "cacheWriteTokens": 0, "reasoningTokens": 0, "totalTokens": 205, ` +
		`"raw": {"input_tokens": 200, "output_tokens": 5, "total_tokens": 205}}` + "\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 4 {
		t.Fatalf("captured %d requests, want 4", len(bodies))
	}
	for _, second := range []map[string]any{bodies[1], bodies[3]} {
		input, _ := json.Marshal(second["input"])
		wantInput := `[{"content":"Review","role":"user"},` +
			`{"encrypted_content":"enc-abc","id":"rs_1","summary":[],"type":"reasoning"},` +
			`{"arguments":"{\"path\":\"app.py\"}","call_id":"call_1","id":"fc_1","name":"read_file","type":"function_call"},` +
			`{"call_id":"call_1","output":"print(1)","type":"function_call_output"}]`
		if string(input) != wantInput {
			t.Fatalf("second-turn input\n got %s\nwant %s", input, wantInput)
		}
		if second["store"] != false || second["max_output_tokens"] != float64(500) {
			t.Fatalf("store/max_output_tokens: %v %v", second["store"], second["max_output_tokens"])
		}
	}
}
