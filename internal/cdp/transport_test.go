package cdp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func launchLive(t *testing.T, args ...string) *Browser {
	t.Helper()
	chrome := FindChrome()
	if chrome == "" {
		t.Skip("no Chrome available (set GEBLANG_CHROME)")
	}
	b, err := Launch(LaunchOptions{Executable: chrome, Headless: true, Args: append(args, "--no-sandbox"), Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("launch: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	return b
}

func evalString(t *testing.T, p *Page, js string) string {
	t.Helper()
	res, err := p.Send("Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true})
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	return string(res)
}

func TestTransports_CarryMessagesOfAnySize(t *testing.T) {
	for name, pipe := range map[string]bool{"pipe": true, "port": false} {
		t.Run(name, func(t *testing.T) {
			if pipe && runtime.GOOS == "windows" {
				t.Skip("no pipe on Windows")
			}
			before := usePipe
			usePipe = pipe
			defer func() { usePipe = before }()
			p, err := launchLive(t).NewPage()
			if err != nil {
				t.Fatal(err)
			}
			big := strings.Repeat("x", 3<<20)

			res := evalString(t, p, "'"+big+"' + 'end'")

			if !strings.Contains(res, big+"end") {
				t.Fatalf("got %d bytes back", len(res))
			}
		})
	}
}

func TestLaunch_AcceptsTheProgramsOwnDebuggingPort(t *testing.T) {
	b := launchLive(t, "--remote-debugging-port=0")

	version, err := b.Version()

	if err != nil || version == "" {
		t.Fatalf("version: %q %v", version, err)
	}
}

func TestLaunch_FailureNamesTheReasonAndLeavesNoProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	cases := map[string]struct{ script, want string }{
		"exits":  {"exit 1", "exited before it was ready"},
		"silent": {"exec cat <&3", "timed out after 200ms"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			exe := filepath.Join(t.TempDir(), "chrome")
			if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+tc.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			timeout := 20 * time.Second
			if name == "silent" {
				timeout = 200 * time.Millisecond
			}

			_, err := Launch(LaunchOptions{Executable: exe, Timeout: timeout})

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, "geblang-chrome-*")); len(left) != 0 {
				t.Fatalf("profiles left: %v", left)
			}
		})
	}
}
