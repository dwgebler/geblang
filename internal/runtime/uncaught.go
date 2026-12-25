package runtime

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// StackFrame is one trace frame, innermost first; CallLine is where the next-inner call occurs (the innermost frame displays UncaughtError.ErrorLine instead).
type StackFrame struct {
	Name     string
	CallLine int
	Repeat   int
	FrameSource
}

// FrameSource locates the code a frame runs; Entry marks the entry script, which renders without its file.
type FrameSource struct {
	Module string
	File   string
	Entry  bool
}

var traceSourceRoot atomic.Pointer[string]

// SetTraceSourceRoot makes absolute frame files under root relative to it, as the working directory or a built binary's bundle.
func SetTraceSourceRoot(root string) {
	traceSourceRoot.Store(&root)
}

// TraceSourcePath is path as a stack frame reports it.
func TraceSourcePath(path string) string {
	if path == "" {
		return ""
	}
	if root := traceSourceRoot.Load(); root != nil && *root != "" {
		if rel, err := filepath.Rel(*root, path); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel)
		}
	}
	return path
}

// UncaughtError is the canonical top-level error contract for both backends; Error() is the rendered form so consumers print it verbatim.
type UncaughtError struct {
	Class        string
	Message      string
	ErrorLine    int
	Frames       []StackFrame
	TopLevelLine int
	// TopLevelSource locates the top-level code that entered the chain.
	TopLevelSource FrameSource
}

func (u *UncaughtError) Error() string { return u.Render() }

func (u *UncaughtError) Render() string {
	var sb strings.Builder
	sb.WriteString("uncaught ")
	sb.WriteString(u.Class)
	if u.Message != "" {
		sb.WriteString(": ")
		sb.WriteString(u.Message)
	}
	if len(u.Frames) > 0 {
		writeFrames(&sb, u.Frames, u.ErrorLine)
	}
	writeFrameLine(&sb, StackFrame{Name: "<top level>", FrameSource: u.TopLevelSource}, u.TopLevelLine, 1)
	return sb.String()
}

func writeFrames(sb *strings.Builder, frames []StackFrame, errorLine int) {
	first := frames[0]
	writeFrameLine(sb, first, errorLine, 1)
	if r := normalizeRepeat(first.Repeat); r > 1 {
		writeFrameLine(sb, first, first.CallLine, r)
	}
	for _, f := range frames[1:] {
		writeFrameLine(sb, f, f.CallLine, normalizeRepeat(f.Repeat))
	}
}

func writeFrameLine(sb *strings.Builder, f StackFrame, line, repeat int) {
	sb.WriteString("\n  ")
	sb.WriteString(FormatFrame(f.Name, f.FileShown(), line))
	if repeat > 1 {
		fmt.Fprintf(sb, " [x%d]", repeat)
	}
}

// FileShown is the file a rendered trace names for the frame: none for the entry script.
func (f FrameSource) FileShown() string {
	if f.Entry {
		return ""
	}
	return f.File
}

// FormatFrame renders one frame as `at name (line N)`, or `at name (file.gb:N)` with the file's base name when the frame names its file.
func FormatFrame(name, file string, line int) string {
	if name == "" {
		name = "<closure>"
	}
	if file != "" {
		file = filepath.Base(file)
	}
	switch {
	case file != "" && line > 0:
		return fmt.Sprintf("at %s (%s:%d)", name, file, line)
	case file != "":
		return fmt.Sprintf("at %s (%s)", name, file)
	case line > 0:
		return fmt.Sprintf("at %s (line %d)", name, line)
	}
	return "at " + name
}

func normalizeRepeat(r int) int {
	if r < 1 {
		return 1
	}
	return r
}

// CollapseFrames merges consecutive identical frames into one with accumulated Repeat.
func CollapseFrames(frames []StackFrame) []StackFrame {
	out := make([]StackFrame, 0, len(frames))
	for _, f := range frames {
		r := normalizeRepeat(f.Repeat)
		if n := len(out); n > 0 && out[n-1].Name == f.Name && out[n-1].CallLine == f.CallLine && out[n-1].File == f.File && out[n-1].Module == f.Module {
			out[n-1].Repeat += r
			continue
		}
		f.Repeat = r
		out = append(out, f)
	}
	return out
}

// RenderDestructorFailure formats a contained destructor cleanup failure: prefix + class/message + real frames only (no uncaught header, no top-level line).
func RenderDestructorFailure(className string, err Error) string {
	var sb strings.Builder
	sb.WriteString("destructor for ")
	sb.WriteString(className)
	sb.WriteString(": ")
	sb.WriteString(err.Inspect())
	if len(err.TraceFrames) > 0 {
		writeFrames(&sb, CollapseFrames(err.TraceFrames), err.ErrorLine)
	}
	return sb.String()
}

// WithModuleFrame records that err escaped a module's top level during import; the importer supplies the top-level line.
func WithModuleFrame(err Error, module, file string) Error {
	err.TraceFrames = append(append([]StackFrame(nil), err.TraceFrames...), StackFrame{Name: "<module " + module + ">", CallLine: err.TopLevelLine, FrameSource: FrameSource{Module: module, File: TraceSourcePath(file)}})
	err.TopLevelLine = 0
	err.TopLevelSource = FrameSource{}
	return err
}
