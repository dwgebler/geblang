package dap

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunScriptChecksInferredArrowBodies(t *testing.T) {
	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "arrow.gb")
	if err := os.WriteFile(scriptPath, []byte(`import io;
io.println("side effect");
io.println([1].map((x) => { string s = x; return s; }));
`), 0o644); err != nil {
		t.Fatalf("write script: %v", err)
	}
	var out bytes.Buffer
	s := &Server{
		w:            &out,
		breakpoints:  map[string]map[int]breakpointInfo{},
		sourcePaths:  map[string]string{},
		terminatedCh: make(chan error, 1),
		scriptPath:   scriptPath,
	}
	s.runScript()

	err := <-s.terminatedCh
	if err == nil || !strings.Contains(err.Error(), "static analysis failed") {
		t.Fatalf("error: got %v", err)
	}
	if !strings.Contains(out.String(), "cannot assign int to string s") || strings.Contains(out.String(), "side effect") {
		t.Fatalf("debug console: %q", out.String())
	}
}
