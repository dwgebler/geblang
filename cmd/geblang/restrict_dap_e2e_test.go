package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// debugOutput runs script under geblang dap without breakpoints and returns every output event, one line each with its category.
func debugOutput(t *testing.T, bin, script string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "dap")
	cmd.Dir = filepath.Dir(script)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	for i, request := range []map[string]any{
		{"command": "initialize", "arguments": map[string]any{"adapterID": "geblang"}},
		{"command": "launch", "arguments": map[string]any{"program": script}},
		{"command": "configurationDone"},
	} {
		request["seq"], request["type"] = i+1, "request"
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fmt.Fprintf(stdin, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			t.Fatal(err)
		}
	}
	var output strings.Builder
	reader := textproto.NewReader(bufio.NewReader(stdout))
	for {
		header, err := reader.ReadMIMEHeader()
		if err != nil {
			t.Fatalf("the session ended early: %v\n%s", err, output.String())
		}
		size, _ := strconv.Atoi(header.Get("Content-Length"))
		body := make([]byte, size)
		if _, err := io.ReadFull(reader.R, body); err != nil {
			t.Fatal(err)
		}
		var message struct {
			Event string
			Body  struct{ Category, Output string }
		}
		if err := json.NewDecoder(bytes.NewReader(body)).Decode(&message); err != nil {
			t.Fatal(err)
		}
		switch message.Event {
		case "output":
			fmt.Fprintf(&output, "%s: %s", message.Body.Category, message.Body.Output)
		case "terminated":
			return output.String()
		}
	}
}

func TestRestrictedProgramUnderTheDebugger(t *testing.T) {
	isolatedBytecodeCache(t)
	const program = `import io;
import sys;
for (f in [func(): any { return io.readText("secret.txt"); }, func(): any { return sys.getenv("HOME"); }, func(): any { import http; return 1; }]) {
    try { f(); io.println("allowed"); } catch (PermissionError e) { io.println(e.message); }
}
io.println(sys.restricted());
`
	const denied = "io.readText is not available in restricted mode (pure)\nsys.getenv is not available in restricted mode (pure)\nmodule \"http\" is not available in restricted mode (pure)\ntrue\n"
	bin := buildGeblangBinary(t, false)
	debug := func(manifest string) string {
		dir := writeProject(t, map[string]string{"geblang.yaml": manifest, "app.gb": program, "secret.txt": "TOP SECRET"})
		return strings.ReplaceAll(debugOutput(t, bin, filepath.Join(dir, "app.gb")), "stdout: ", "")
	}

	restricted := debug("name: app\nrestrict: {preset: pure}\n")
	limited := debug("name: app\nrestrict: {preset: pure, limits: {time: 1ms, output: 1}}\n")
	open := debug("name: app\n")

	if restricted != denied {
		t.Fatalf("got:\n%s\nwant:\n%s", restricted, denied)
	}
	if want := "console: limits are not applied while debugging: time 1ms, output 1\n" + denied; limited != want {
		t.Fatalf("got:\n%s\nwant:\n%s", limited, want)
	}
	if open != "allowed\nallowed\nallowed\nfalse\n" {
		t.Fatalf("without the block:\n%s", open)
	}
}
