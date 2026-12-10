package bytecode_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLLMEmptyRepliesAliasedToolsAndProviderDefaults_MatchOnBothBackends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(body, &p)
		switch r.URL.Path {
		case "/v1beta/models/gm:generateContent":
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model"},"finishReason":"MAX_TOKENS"}]}`)
		case "/openai/deployments/dep/chat/completions":
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"chat"},"finish_reason":"stop"}]}`)
		case "/v1/projects/p/locations/global/publishers/anthropic/models/claude-x:rawPredict":
			out, _ := json.Marshal(p["anthropic_version"].(string) + " " + string(mustJSON(toString(p["temperature"]))))
			_, _ = io.WriteString(w, `{"content":[{"type":"text","text":`+string(out)+`}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
		default:
			http.Error(w, "no route "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm as ai;

@ai.tool("read_file", "Reads a file.")
func readFile(string path): string {
    return path;
}

let tools = ai.tools([readFile]);
io.println("${tools[0]["name"]}|${tools[0]["description"]}");
let fake = ai.fake([ai.textTurn("", {"blocks": []}), ai.textTurn("ok")]);
let convo = ai.conversation(fake, {"model": "m"});
convo.run("a");
convo.run("b");
io.println("${fake.requests[1]["messages"]}|${convo.messages.length()}");
let hi = [{"role": "user", "content": "Hi"}];
let g = ai.client({"provider": "gemini", "apiKey": "k", "endpoint": "` + srv.URL + `"}).chat(hi, {"model": "gm"});
io.println("[${g["content"]}]|${g["stopReason"]}");
io.println(ai.client({"provider": "azure", "endpoint": "` + srv.URL + `", "apiKey": "k", "apiVersion": "2024-10-21"}).chat(hi, {"model": "dep"})["content"]);
let v = ai.client({"provider": "vertex", "accessToken": "t", "project": "p", "endpoint": "` + srv.URL + `", "apiVersion": "vertex-2023-10-16"});
io.println(v.chat(hi, {"model": "claude-x", "temperature": 0.5})["content"]);
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "read_file|Reads a file.\n" +
		`[{"role": "user", "content": "a"}, {"role": "user", "content": "b"}]|3` + "\n" +
		"[]|MAX_TOKENS\n" +
		"chat\n" +
		`vertex-2023-10-16 "0.5"` + "\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func toString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
