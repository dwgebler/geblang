package bytecode_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestLLMAnthropicBatchesFilesAndServerTools_MatchOnBothBackends(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/messages/count_tokens":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			_, _ = io.WriteString(w, `{"input_tokens":`+strconv.Itoa(len(p))+`}`)
		case "POST /v1/messages/batches":
			_, _ = io.WriteString(w, `{"id":"b1","processing_status":"in_progress","request_counts":{"processing":1}}`)
		case "GET /v1/messages/batches/b1":
			_, _ = io.WriteString(w, `{"id":"b1","processing_status":"ended","results_url":"`+srvURL+`/results"}`)
		case "GET /results":
			_, _ = io.WriteString(w, `{"custom_id":"a","result":{"type":"succeeded","message":{"content":[{"type":"text","text":"done"}],"stop_reason":"end_turn","usage":{"input_tokens":2,"output_tokens":1}}}}`+"\n"+
				`{"custom_id":"b","result":{"type":"canceled"}}`+"\n")
		case "POST /v1/files":
			ok := strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") && strings.Contains(string(body), "\r\n\r\npayload\r\n")
			_, _ = io.WriteString(w, `{"id":"file_1","filename":"f.txt","mime_type":"text/plain","size_bytes":7,"downloadable":`+map[bool]string{true: "true", false: "false"}[ok]+`}`)
		case "POST /v1/messages":
			var p map[string]any
			_ = json.Unmarshal(body, &p)
			tools, _ := json.Marshal(p["tools"])
			_, _ = io.WriteString(w, `{"stop_reason":"pause_turn","container":{"id":"c1"},"content":[{"type":"text","text":`+string(mustJSON(string(tools)))+`}]}`)
		}
	}))
	srvURL = srv.URL
	t.Cleanup(srv.Close)
	src := `import bytes;
import io;
import llm;
let c = llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `"}) as llm.anthropic.AnthropicClient;
io.println(c.countTokens([{"role": "user", "content": "Hi"}], {"model": "m", "system": "s", "maxTokens": 9}));
io.println(c.submitBatch([{"id": "a", "messages": [{"role": "user", "content": "Hi"}], "opts": {"model": "m"}}])["status"]);
io.println("${c.batchResults("b1")}");
io.println("${c.uploadFile(bytes.fromString("payload"), "f.txt", "text/plain")}");
let r = c.chat([{"role": "user", "content": "Hi"}], {"model": "m", "tools": [{"type": "web_fetch_20260318", "name": "web_fetch"}]});
io.println(r["stopReason"] + " " + r["container"] + " " + r["content"]);
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "3\n" +
		"in_progress\n" +
		`[{"id": "a", "status": "succeeded", "result": {"content": "done", "model": "", "stopReason": "end_turn", "usage": {"inputTokens": 2, "outputTokens": 1, "cacheReadTokens": 0, "cacheWriteTokens": 0, "reasoningTokens": 0, "totalTokens": 3, "raw": {"input_tokens": 2, "output_tokens": 1}}, "blocks": [{"type": "text", "text": "done"}]}}, {"id": "b", "status": "canceled"}]` + "\n" +
		`{"id": "file_1", "filename": "f.txt", "mimeType": "text/plain", "sizeBytes": 7, "createdAt": null, "expiresAt": null, "downloadable": true}` + "\n" +
		`pause_turn c1 [{"name":"web_fetch","type":"web_fetch_20260318"}]` + "\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func mustJSON(s string) []byte {
	b, _ := json.Marshal(s)
	return b
}
