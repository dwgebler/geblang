package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckCommandReportsInheritanceCyclePromptly(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "cycle.gb")
	src := "import io;\nclass A extends B {\n    func a(): int { return 1; }\n}\nclass B extends A {\n    func b(): int { return 2; }\n}\nio.println(A().b());\n"
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result checkResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := checkGeblangPath(checkConfig{Path: file, Lint: true})
		done <- outcome{result, err}
	}()
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		found := false
		for _, d := range got.result.Diagnostics {
			if strings.Contains(d.Message, "inheritance cycle: A -> B -> A") && d.Line == 2 {
				found = true
			}
		}
		if !found || !got.result.HasErrors() {
			t.Fatalf("expected an inheritance cycle error on line 2, got %+v", got.result.Diagnostics)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("geblang check did not return within 20s on an inheritance cycle")
	}
}
