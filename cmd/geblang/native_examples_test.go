package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const exampleTimeLimit = 10 * time.Second

var measuredTime = regexp.MustCompile(`~\d+ ms`)

// TestNativeBuild_Examples builds every example script as a native program and compares what it prints with geblang run; GEBLANG_NATIVE_SUITE turns it on.
func TestNativeBuild_Examples(t *testing.T) {
	if os.Getenv("GEBLANG_NATIVE_SUITE") == "" {
		t.Skip("set GEBLANG_NATIVE_SUITE=1 to build every example")
	}
	suite := newNativeSuite(t)
	files, err := filepath.Glob(filepath.Join(suite.root, "examples", "*.gb"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples: %v", err)
	}
	for _, file := range files {
		// The number of file events watch_basic prints depends on timing.
		if strings.HasSuffix(file, "_test.gb") || filepath.Base(file) == "watch_basic.gb" {
			continue
		}
		t.Run(filepath.Base(file), func(t *testing.T) {
			run := func(name string, args ...string) (string, bool) {
				ctx, cancel := context.WithTimeout(context.Background(), exampleTimeLimit)
				defer cancel()
				command := exec.CommandContext(ctx, name, args...)
				command.Dir, command.WaitDelay = suite.root, 2*time.Second
				var stdout bytes.Buffer
				command.Stdout = &stdout
				err := command.Run()
				return measuredTime.ReplaceAllString(stdout.String(), "~N ms"), ctx.Err() == nil && err == nil
			}
			first, ok := run(suite.bin, file)
			second, okAgain := run(suite.bin, file)
			if !ok || !okAgain || first != second {
				t.Skip("needs a service or input, runs without end, or prints something different each time")
			}
			out := filepath.Join(suite.work, "example"+executableSuffix())
			defer os.Remove(out)
			name := strings.TrimSuffix(filepath.Base(file), ".gb")
			if text, err := exec.Command(suite.bin, "build", "--runtime", suite.engine, "--entry", name, "--out", out, filepath.Dir(file)).CombinedOutput(); err != nil {
				t.Fatalf("build: %v\n%s", err, text)
			}

			got, ok := run(out)

			if !ok || got != first {
				t.Errorf("the built program printed\n%s\nwant\n%s", got, first)
			}
		})
	}
}
