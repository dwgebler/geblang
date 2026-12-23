package native

import (
	"testing"

	"geblang/internal/runtime"
)

func TestErrorFrames_CarryModuleAndFile(t *testing.T) {
	err := runtime.Error{Class: "ValueError", ErrorLine: 6, TopLevelLine: 9, TopLevelSource: runtime.FrameSource{Module: "app.boot", File: "src/app/boot.gb"}, TraceFrames: []runtime.StackFrame{
		{Name: "parse", Module: "app.views", File: "src/app/views.gb"},
		{Name: "main", CallLine: 4, File: "main.gb", Entry: true},
	}}

	got := errorStackFrameList(buildErrorStackTrace(err).Frames).Inspect()

	want := `[{"function": "parse", "line": 6, "module": "app.views", "file": "src/app/views.gb"}, {"function": "main", "line": 4, "module": "", "file": "main.gb"}, {"function": "<top level>", "line": 9, "module": "app.boot", "file": "src/app/boot.gb"}]`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestParseErrorStackTrace_ReadsFileFrames(t *testing.T) {
	raw := "  at parse (views.gb:6)\n  at walk (views.gb:9) [x4]\n  at main (line 4)"

	trace := ParseErrorStackTrace(raw)

	if len(trace.Frames) != 3 {
		t.Fatalf("got %+v", trace.Frames)
	}
	if f := trace.Frames[0]; f.Function != "parse" || f.File != "views.gb" || f.Line != 6 {
		t.Fatalf("got %+v", f)
	}
	if f := trace.Frames[1]; f.Function != "walk" || f.File != "views.gb" || f.Line != 9 {
		t.Fatalf("got %+v", f)
	}
	if f := trace.Frames[2]; f.Function != "main" || f.File != "" || f.Line != 4 {
		t.Fatalf("got %+v", f)
	}
}
