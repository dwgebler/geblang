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

const anthropicThinkingReply = `{"model":"claude-opus-5-5","stop_reason":"tool_use","content":[` +
	`{"type":"thinking","thinking":"Need it.","signature":"sig-123"},` +
	`{"type":"tool_use","id":"toolu_1","name":"read_file","input":{"path":"app.py"}}],` +
	`"usage":{"input_tokens":20,"output_tokens":8}}`

const anthropicTextReply = `{"model":"claude-opus-5-5","stop_reason":"end_turn",` +
	`"content":[{"type":"text","text":"Done."}],"usage":{"input_tokens":40,"output_tokens":2}}`

func TestLLMAnthropicBlocksAndPortableOptions_MatchOnBothBackends(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	var traces []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		traces = append(traces, r.Header.Get("X-Trace-Id")+" "+r.Header.Get("Anthropic-Version"))
		mu.Unlock()
		if strings.Contains(string(raw), "tool_result") {
			_, _ = io.WriteString(w, anthropicTextReply)
			return
		}
		_, _ = io.WriteString(w, anthropicThinkingReply)
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
let c = llm.client({"provider": "anthropic", "apiKey": "sk", "endpoint": "` + srv.URL + `"});
dict<string, any> opts = {"model": "claude-opus-5-5", "effort": "high", "thinking": "adaptive", "cache": true,
    "toolChoice": "auto", "stop": ["END"], "extra": {"output_config": {"task_budget": 9}},
    "headers": {"X-Trace-Id": "t1"}};
list<dict<string, any>> messages = [{"role": "user", "content": "Review"}];
let first = c.chat(messages, opts);
let call = (first["toolCalls"] as list<any>)[0] as dict<string, any>;
io.println("${first["stopReason"]} ${call["id"]} ${(first["blocks"] as list<any>).length()}");
messages.push({"role": "assistant", "blocks": first["blocks"]});
messages.push({"role": "tool", "toolCallId": call["id"], "content": "print(1)"});
let second = c.chat(messages, opts);
io.println("${second["stopReason"]} ${second["content"]}");
try {
    c.chat(messages, {"model": "m", "temperature": 0.5});
} catch (Error e) {
    io.println(e.message);
}
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "tool_use toolu_1 2\nend_turn Done.\n" +
		"llm.anthropic: temperature and topP are not accepted on anthropic-version 2026-10-21; leave them out, or set apiVersion to 2023-06-01\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 4 {
		t.Fatalf("captured %d requests, want 4", len(bodies))
	}
	for i, tr := range traces {
		if tr != "t1 2026-10-21" {
			t.Fatalf("request %d headers %q", i, tr)
		}
	}
	for _, raw := range []string{bodies[1], bodies[3]} {
		var body map[string]any
		if err := json.Unmarshal([]byte(raw), &body); err != nil {
			t.Fatal(err)
		}
		got, _ := json.Marshal(map[string]any{
			"assistant":      body["messages"].([]any)[1],
			"output_config":  body["output_config"],
			"thinking":       body["thinking"],
			"cache_control":  body["cache_control"],
			"tool_choice":    body["tool_choice"],
			"stop_sequences": body["stop_sequences"],
		})
		wantBody := `{"assistant":{"content":[{"signature":"sig-123","thinking":"Need it.","type":"thinking"},` +
			`{"id":"toolu_1","input":{"path":"app.py"},"name":"read_file","type":"tool_use"}],"role":"assistant"},` +
			`"cache_control":{"type":"ephemeral"},"output_config":{"effort":"high","task_budget":9},` +
			`"stop_sequences":["END"],"thinking":{"type":"adaptive"},"tool_choice":{"type":"auto"}}`
		if string(got) != wantBody {
			t.Fatalf("second-turn request\n got %s\nwant %s", got, wantBody)
		}
	}
}

func TestLLMOpenaiPortableOptions_MatchOnBothBackends(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, r.URL.Path+" "+string(raw))
		mu.Unlock()
		if r.URL.Path == "/v1/responses" {
			_, _ = io.WriteString(w, responsesTextReply)
			return
		}
		_, _ = io.WriteString(w, `{"model":"m","choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
let base = "` + srv.URL + `";
let responses = llm.client({"provider": "openai", "apiKey": "sk", "endpoint": base, "api": "responses"});
let chat = llm.client({"provider": "openai", "apiKey": "sk", "endpoint": base, "api": "chat"});
list<dict<string, any>> hi = [{"role": "user", "content": "Hi"}];
dict<string, any> format = {"type": "object"};
responses.chat(hi, {"model": "m", "effort": "medium", "toolChoice": "any", "responseFormat": format});
chat.chat(hi, {"model": "m", "effort": "low", "stop": ["END"], "toolChoice": "f", "responseFormat": format});
for (bad in [{"effort": "max"}, {"thinking": "adaptive"}, {"cache": false}]) {
    dict<string, any> opts = {"model": "m"};
    for (k, v in bad as dict<string, any>) {
        opts[k] = v;
    }
    try {
        chat.chat(hi, opts);
    } catch (Error e) {
        io.println(e.message);
    }
}
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "llm.openai.chat: effort \"max\" is not supported by OpenAI; use \"xhigh\"\n" +
		"llm.openai.chat: option thinking is not supported (OpenAI reasoning models always reason; use effort)\n" +
		"llm.openai.chat: option cache: false is not supported (OpenAI caches prompts automatically)\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 4 {
		t.Fatalf("captured %d requests, want 4", len(bodies))
	}
	checks := []struct{ path, fragment string }{
		{"/v1/responses", `"reasoning":{"effort":"medium"}`},
		{"/v1/responses", `"tool_choice":"required"`},
		{"/v1/responses", `"text":{"format":{"name":"response","schema":{"type":"object"},"strict":true,"type":"json_schema"}}`},
		{"/v1/chat/completions", `"reasoning_effort":"low"`},
		{"/v1/chat/completions", `"stop":["END"]`},
		{"/v1/chat/completions", `"tool_choice":{"function":{"name":"f"},"type":"function"}`},
		{"/v1/chat/completions", `"response_format":{"json_schema":{"name":"response","schema":{"type":"object"},"strict":true},"type":"json_schema"}`},
	}
	for _, c := range checks {
		found := false
		for _, b := range bodies {
			path, raw, _ := strings.Cut(b, " ")
			if path == c.path && strings.Contains(canonicalJSON(t, raw), c.fragment) {
				found = true
			}
		}
		if !found {
			t.Fatalf("no %s request contains %s; captured %v", c.path, c.fragment, bodies)
		}
	}
}

func canonicalJSON(t *testing.T, raw string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("bad JSON %q: %v", raw, err)
	}
	out, _ := json.Marshal(v)
	return string(out)
}
