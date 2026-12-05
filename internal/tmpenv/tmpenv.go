// Package tmpenv points the OS temporary directory, for this process and its children, at another directory.
package tmpenv

import (
	"os"
	"runtime"
	"strings"
)

// vars lists the environment variables os.TempDir and child processes read on this platform.
func vars() []string {
	if runtime.GOOS == "windows" {
		return []string{"TMPDIR", "TMP", "TEMP"}
	}
	return []string{"TMPDIR"}
}

// Set points this process's temp dir, and that of children it starts, at dir.
func Set(dir string) error {
	for _, name := range vars() {
		if err := os.Setenv(name, dir); err != nil {
			return err
		}
	}
	return nil
}

// Isolate points the temp dir at a fresh directory and returns a func that removes it.
func Isolate(pattern string) (func(), error) {
	dir, err := os.MkdirTemp("", pattern)
	if err != nil {
		return nil, err
	}
	if err := Set(dir); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	return func() { os.RemoveAll(dir) }, nil
}

// With returns env with every temp-dir variable replaced by dir.
func With(env []string, dir string) []string {
	out := make([]string, 0, len(env)+3)
	for _, kv := range env {
		if !isTempVar(kv) {
			out = append(out, kv)
		}
	}
	for _, name := range vars() {
		out = append(out, name+"="+dir)
	}
	return out
}

func isTempVar(kv string) bool {
	for _, name := range vars() {
		if len(kv) <= len(name) || kv[len(name)] != '=' {
			continue
		}
		// Windows environment names are case-insensitive.
		if kv[:len(name)] == name || runtime.GOOS == "windows" && strings.EqualFold(kv[:len(name)], name) {
			return true
		}
	}
	return false
}
