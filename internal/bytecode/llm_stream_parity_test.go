package bytecode_test

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var streamParityEvents = []string{
	`{"type":"message_start","message":{"model":"claude-opus-5-5","usage":{"input_tokens":20,"output_tokens":1}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Hmm."}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"weather","input":{}}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\": "}}`,
	`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Rome\"}"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
}

func streamParityFrame(eventType string, payload []byte) []byte {
	var headers []byte
	for _, kv := range [][2]string{{":event-type", eventType}, {":message-type", "event"}} {
		headers = append(headers, byte(len(kv[0])))
		headers = append(headers, kv[0]...)
		headers = append(headers, 7)
		headers = binary.BigEndian.AppendUint16(headers, uint16(len(kv[1])))
		headers = append(headers, kv[1]...)
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, uint32(12+len(headers)+len(payload)+4))
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(headers)))
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(buf.Bytes()))
	buf.Write(headers)
	buf.Write(payload)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(buf.Bytes()))
	return buf.Bytes()
}

func TestLLMChatStreamAssembly_MatchesOnBothBackends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/invoke-with-response-stream"):
			for _, ev := range streamParityEvents {
				chunk := `{"bytes":"` + base64.StdEncoding.EncodeToString([]byte(ev)) + `"}`
				_, _ = w.Write(streamParityFrame("chunk", []byte(chunk)))
			}
		case r.URL.Path == "/v1/messages":
			for _, ev := range streamParityEvents {
				_, _ = io.WriteString(w, "event: x\ndata: "+ev+"\n\n")
			}
		case r.URL.Path == "/v1/responses":
			_, _ = io.WriteString(w, "data: {\"type\":\"response.output_item.added\",\"output_index\":0,\"item\":{\"type\":\"message\"}}\n\n"+
				"data: {\"type\":\"response.output_text.delta\",\"output_index\":0,\"delta\":\"Ciao\"}\n\n"+
				"data: {\"type\":\"response.output_item.done\",\"output_index\":0,\"item\":{}}\n\n"+
				"data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Ciao\"}]}],"+
				"\"usage\":{\"input_tokens\":4,\"output_tokens\":1}}}\n\n")
		}
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
list<string> kinds = [];
dict<string, any> opts = {"model": "anthropic.claude-opus-5-5", "onEvent": func(dict<string, any> e): void { kinds.push(e["type"] as string); }};
list<dict<string, any>> hi = [{"role": "user", "content": "Hi"}];
let clients = [
    llm.client({"provider": "anthropic", "apiKey": "k", "endpoint": "` + srv.URL + `"}),
    llm.client({"provider": "bedrock", "region": "us-east-1", "accessKey": "A", "secretKey": "S", "endpoint": "` + srv.URL + `"}),
    llm.client({"provider": "openai", "apiKey": "k", "endpoint": "` + srv.URL + `", "api": "responses"}),
];
for (c in clients) {
    kinds = [];
    list<string> texts = [];
    let r = (c as llm.Client).chatStream(hi, opts, func(string t): void { texts.push(t); });
    io.println("${r["content"]}|${r["stopReason"]}|${r["toolCalls"] ?? []}|${(r["blocks"] as list<any>).length()}|${(r["usage"] as dict<string, any>)["totalTokens"]}|${texts}|${kinds}");
}
`

	ev, vm := parityOutputsStdlib(t, src)

	anthropic := `|tool_use|[{"id": "t1", "name": "weather", "arguments": {"city": "Rome"}}]|2|27|[]|` +
		`["usage", "block_start", "thinking", "block_stop", "block_start", "tool_input", "tool_input", "block_stop", "usage"]` + "\n"
	want := anthropic + anthropic +
		`Ciao|stop|[]|1|5|["Ciao"]|["block_start", "text", "block_stop", "usage"]` + "\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
