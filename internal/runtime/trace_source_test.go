package runtime

import (
	"path/filepath"
	"testing"
)

func TestTraceSourcePath_UnderRoot_IsRelativeToIt(t *testing.T) {
	root := t.TempDir()
	SetTraceSourceRoot(root)
	t.Cleanup(func() { SetTraceSourceRoot("") })

	got := TraceSourcePath(filepath.Join(root, "src", "app", "views.gb"))

	if got != "src/app/views.gb" {
		t.Fatalf("got %q", got)
	}
}

func TestTraceSourcePath_OutsideRootOrRelative_IsUnchanged(t *testing.T) {
	root := t.TempDir()
	SetTraceSourceRoot(filepath.Join(root, "bundle"))
	t.Cleanup(func() { SetTraceSourceRoot("") })
	outside := filepath.Join(root, "other", "lib.gb")

	gotOutside := TraceSourcePath(outside)
	gotRelative := TraceSourcePath("lib/util.gb")

	if gotOutside != outside || gotRelative != "lib/util.gb" {
		t.Fatalf("got %q and %q", gotOutside, gotRelative)
	}
}

func TestUncaughtRender_ImportedFrameNamesItsFile(t *testing.T) {
	u := UncaughtError{Class: "ValueError", Message: "bad", ErrorLine: 6, TopLevelLine: 9, Frames: []StackFrame{
		{Name: "parse", Module: "app.views", File: "src/app/views.gb"},
		{Name: "render", Module: "app.views", File: "src/app/views.gb", CallLine: 20, Repeat: 3},
		{Name: "main", Module: "", File: "main.gb", CallLine: 4, Entry: true},
	}}

	got := u.Render()

	want := "uncaught ValueError: bad\n  at parse (views.gb:6)\n  at render (views.gb:20) [x3]\n  at main (line 4)\n  at <top level> (line 9)"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollapseFrames_SameNameAndLineInDifferentFiles_StaySeparate(t *testing.T) {
	frames := []StackFrame{{Name: "f", CallLine: 3, File: "a.gb"}, {Name: "f", CallLine: 3, File: "b.gb"}, {Name: "f", CallLine: 3, File: "b.gb"}}

	got := CollapseFrames(frames)

	if len(got) != 2 || got[1].Repeat != 2 {
		t.Fatalf("got %+v", got)
	}
}
