package bytecode_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestLLMAzureGeminiAndVertex_MatchOnBothBackends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(body, &p)
		gemini := func(text string) {
			_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":`+string(mustJSON(text))+`},{"functionCall":{"name":"f","args":{"a":1}},"thoughtSignature":"sig"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":5,"cachedContentTokenCount":2,"candidatesTokenCount":3,"thoughtsTokenCount":1}}`)
		}
		switch r.URL.Path {
		case "/openai/v1/responses":
			_, _ = io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"v1 `+r.Header.Get("Api-Key")+` `+jsonKeys(p, "max_output_tokens")+`"}]}]}`)
		case "/openai/deployments/dep/chat/completions":
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"legacy `+r.URL.RawQuery+` `+r.Header.Get("Authorization")+`"},"finish_reason":"stop"}]}`)
		case "/v1beta/models/gm:generateContent":
			cfg, _ := json.Marshal(p["generationConfig"])
			contents, _ := json.Marshal(p["contents"])
			gemini(r.Header.Get("X-Goog-Api-Key") + " " + string(cfg) + " " + string(contents))
		case "/v1beta/models/gm:streamGenerateContent":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"a\"}]}}]}\n\n"+
				"data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"b\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":1}}\n\n")
		case "/v1beta/models/em:batchEmbedContents":
			_, _ = io.WriteString(w, `{"embeddings":[{"values":[1,2]},{"values":[3]}]}`)
		case "/token":
			form, _ := url.ParseQuery(string(body))
			ok := form.Get("grant_type") == "urn:ietf:params:oauth:grant-type:jwt-bearer" && strings.Count(form.Get("assertion"), ".") == 2
			_, _ = io.WriteString(w, `{"access_token":"sa-`+map[bool]string{true: "ok", false: "bad"}[ok]+`","expires_in":3600}`)
		case "/v1/projects/proj/locations/us-east5/publishers/anthropic/models/claude-opus-5-5:rawPredict":
			_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"claude `+r.Header.Get("Authorization")+` `+jsonKeys(p, "anthropic_version", "model")+`"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
		case "/v1/projects/proj/locations/us-east5/publishers/google/models/gm:generateContent":
			gemini("vertex " + r.Header.Get("Authorization"))
		default:
			http.Error(w, `{"error":{"code":404,"message":"no route","status":"NOT_FOUND"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	src := `import crypt;
import io;
import json;
import path;
import llm;
let hi = [{"role": "user", "content": "Hi"}];
let az = llm.client({"provider": "azure", "endpoint": "` + srv.URL + `/openai/v1", "apiKey": "ak"});
io.println(az.chat(hi, {"model": "dep", "maxTokens": 5})["content"]);
let legacy = llm.client({"provider": "azure", "endpoint": "` + srv.URL + `", "token": func(): string { return "tk"; }, "apiVersion": "2024-10-21", "api": "chat"});
io.println(legacy.chat(hi, {"model": "dep"})["content"]);
let g = llm.client({"provider": "gemini", "apiKey": "gk", "endpoint": "` + srv.URL + `"});
let r = g.chat(hi, {"model": "gm", "effort": "low", "maxTokens": 7});
io.println("${r["content"]}|${r["toolCalls"]}|${r["usage"]["inputTokens"]}/${r["usage"]["outputTokens"]}/${r["usage"]["cacheReadTokens"]}");
let again = g.chat([hi[0], {"role": "assistant", "content": "", "blocks": r["blocks"]}, {"role": "tool", "toolCallId": "gemini_call_0", "content": "done"}], {"model": "gm"});
io.println(again["content"]);
list<string> chunks = [];
let s = g.chatStream(hi, {"model": "gm"}, func(string t): void { chunks.push(t); });
io.println("${chunks}|${s["content"]}|${s["stopReason"]}");
io.println("${g.embedBatch(["x", "y"], {"model": "em"})["vectors"]}");
try {
    g.chat(hi, {"model": "missing", "maxRetries": 0});
} catch (llm.LlmError e) {
    io.println("${e.status} ${e.errorType}");
}
let dir = io.tempDir("vertexparity_");
let file = path.join(dir, "sa.json");
io.writeText(file, json.stringify({"type": "service_account", "project_id": "proj", "client_email": "a@b", "private_key": crypt.generateRsaKey(2048), "token_uri": "` + srv.URL + `/token"}));
let v = llm.client({"provider": "vertex", "credentialsFile": file, "region": "us-east5", "endpoint": "` + srv.URL + `"});
io.println(v.chat(hi, {"model": "claude-opus-5-5"})["content"]);
io.println(v.chat(hi, {"model": "gm"})["content"]);
io.remove(dir);
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "v1 ak max_output_tokens=true\n" +
		"legacy api-version=2024-10-21 Bearer tk\n" +
		`gk {"maxOutputTokens":7,"thinkingConfig":{"thinkingLevel":"LOW"}} [{"parts":[{"text":"Hi"}],"role":"user"}]|[{"id": "gemini_call_0", "name": "f", "arguments": {"a": 1}}]|3/4/2` + "\n" +
		`gk null [{"parts":[{"text":"Hi"}],"role":"user"},{"parts":[{"text":"gk {\"maxOutputTokens\":7,\"thinkingConfig\":{\"thinkingLevel\":\"LOW\"}} [{\"parts\":[{\"text\":\"Hi\"}],\"role\":\"user\"}]"},{"functionCall":{"args":{"a":1},"name":"f"},"thoughtSignature":"sig"}],"role":"model"},{"parts":[{"functionResponse":{"name":"f","response":{"content":"done"}}}],"role":"user"}]` + "\n" +
		`["a", "b"]|ab|STOP` + "\n" +
		"[[1, 2], [3]]\n" +
		"404 NOT_FOUND\n" +
		"claude Bearer sa-ok anthropic_version=true model=false\n" +
		"vertex Bearer sa-ok\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func jsonKeys(p map[string]any, keys ...string) string {
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		_, ok := p[k]
		parts = append(parts, k+"="+map[bool]string{true: "true", false: "false"}[ok])
	}
	return strings.Join(parts, " ")
}
