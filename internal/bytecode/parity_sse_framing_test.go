package bytecode_test

import "testing"

// SSE formatters split only on LF, so CR or CRLF in data, names, ids or comments could inject fields.
func TestParitySSEFramingRejectsInjection(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import json;
import web.sse as sse;
io.println(json.stringify(sse.data("a\rid: 9\r\nb\nc")));
io.println(json.stringify(sse.comment("hi\ndata: evil\r\nx")));
try { sse.named("ok\rdata: evil", "x"); } catch (ValueError e) { io.println(e.message); }
try { sse.event("ok", "x", {"id": "1\ndata: evil"}); } catch (ValueError e) { io.println(e.message); }
io.println(json.stringify(sse.event("ok", "x", {"id": "42"})));
`)
	want := "\"data: a\\ndata: id: 9\\ndata: b\\ndata: c\\n\\n\"\n\": hi\\n: data: evil\\n: x\\n\\n\"\nSSE event name must not contain CR or LF\nSSE id must not contain CR or LF\n\"id: 42\\nevent: ok\\ndata: x\\n\\n\"\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
