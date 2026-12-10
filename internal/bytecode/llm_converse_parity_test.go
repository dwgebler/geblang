package bytecode_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestLLMBedrockConverseAndCredentials_MatchOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("AWS_ACCESS_KEY_ID", "AKPARITY")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "secret")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_REGION", "eu-central-1")
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "credentials"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "config"))
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/converse"):
			cred := r.Header.Get("Authorization")
			cred = cred[strings.Index(cred, "Credential=")+11:]
			cred = cred[:strings.Index(cred, "/")]
			_, _ = io.WriteString(w, `{"output":{"message":{"content":[{"text":"`+cred+`"},`+
				`{"toolUse":{"toolUseId":"tu","name":"f","input":{"a":1}}}]}},"stopReason":"tool_use",`+
				`"usage":{"inputTokens":3,"outputTokens":2,"cacheWriteInputTokens":4}}`)
		case strings.HasSuffix(r.URL.Path, "/converse-stream"):
			for _, ev := range [][2]string{
				{"contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"Hel"}}`},
				{"contentBlockDelta", `{"contentBlockIndex":0,"delta":{"text":"lo"}}`},
				{"contentBlockStop", `{"contentBlockIndex":0}`},
				{"contentBlockStart", `{"contentBlockIndex":1,"start":{"toolUse":{"toolUseId":"tu","name":"f"}}}`},
				{"contentBlockDelta", `{"contentBlockIndex":1,"delta":{"toolUse":{"input":"{\"a\":2}"}}}`},
				{"contentBlockStop", `{"contentBlockIndex":1}`},
				{"messageStop", `{"stopReason":"tool_use"}`},
				{"metadata", `{"usage":{"inputTokens":5,"outputTokens":6}}`},
			} {
				_, _ = w.Write(streamParityFrame(ev[0], []byte(ev[1])))
			}
		case r.URL.Path == "/v1/chat/completions":
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"auth=`+r.Header.Get("Authorization")+`"},"finish_reason":"stop"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
list<dict<string, any>> hi = [{"role": "user", "content": "Hi"}, {"role": "tool", "toolCallId": "x", "content": "done"}];
let bedrock = llm.client({"provider": "bedrock", "endpoint": "` + srv.URL + `"});
let r = bedrock.chat(hi, {"model": "mistral.large", "tools": [{"name": "f"}], "toolChoice": "any"});
io.println("${r["content"]}|${r["toolCalls"]}|${r["usage"]["totalTokens"]}|${r["blocks"]}");
list<string> kinds = [];
let s = bedrock.chatStream(hi, {"model": "mistral.large", "onEvent": func(dict<string, any> e): void { kinds.push(e["type"] as string); }}, func(string t): void {});
io.println("${s["content"]}|${s["toolCalls"]}|${s["usage"]["totalTokens"]}|${kinds}");
let local = llm.client({"provider": "openai", "endpoint": "` + srv.URL + `"});
io.println(local.chat([{"role": "user", "content": "Hi"}], {"model": "qwen3"})["content"]);
`

	ev, vm := parityOutputsStdlib(t, src)

	want := `AKPARITY|[{"id": "tu", "name": "f", "arguments": {"a": 1}}]|9|[{"text": "AKPARITY"}, {"toolUse": {"toolUseId": "tu", "name": "f", "input": {"a": 1}}}]` + "\n" +
		`Hello|[{"id": "tu", "name": "f", "arguments": {"a": 2}}]|11|["block_start", "text", "text", "block_stop", "block_start", "tool_input", "block_stop", "usage"]` + "\n" +
		"auth=\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
