//go:build !windows

package main

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The handler runs until the test writes the release marker, which it does only after the cut-off line.
const cutoffApp = `import http;
import io;
import sys;

string released = "@@DIR@@/released";
string returned = "@@DIR@@/returned";

export func handle(Request req): Response {
    io.stderrPrintln("slow started");
    while (!io.exists(released)) {
        sys.sleep(20);
    }
    io.writeText(returned, "x");
    return http.response("late");
}

export func shutdown(): void {
    if (io.exists(returned)) {
        io.stderrPrintln("shutdown after the handler returned");
    } else {
        io.stderrPrintln("shutdown while the handler ran");
    }
}
`

func cutoffSite(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	marks := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.gb"), strings.ReplaceAll(cutoffApp, "@@DIR@@", marks))
	return dir, marks
}

func startSlowRequest(t *testing.T, p *serveProc, base string) <-chan error {
	t.Helper()
	clientErr := make(chan error, 1)
	go func() {
		res, err := insecureClient.Get(base + "/")
		if err == nil {
			res.Body.Close()
		}
		clientErr <- err
	}()
	p.awaitStderr("slow started")
	return clientErr
}

func (p *serveProc) awaitExit() int {
	p.t.Helper()
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		p.t.Fatalf("serve did not stop: %s", p.stderrText())
	}
	return p.cmd.ProcessState.ExitCode()
}

func (p *serveProc) awaitStderr(text string) {
	p.t.Helper()
	deadline := time.After(15 * time.Second)
	for !strings.Contains(p.stderrText(), text) {
		select {
		case <-p.notify:
		case <-deadline:
			p.t.Fatalf("no %q on stderr: %s", text, p.stderrText())
		}
	}
}

func TestServe_RequestOutlivingTheDrain_IsCutOffAndShutdownWaitsForIt(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir, marks := cutoffSite(t)
	out := filepath.Join(t.TempDir(), "app")
	if data, err := exec.Command(bin, "build", "--serve", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	runs := map[string][]string{
		"vm":        {bin, "serve", filepath.Join(dir, "app.gb"), "--port", "0"},
		"evaluator": {bin, "serve", "--disable-vm", filepath.Join(dir, "app.gb"), "--port", "0"},
		"dev":       {bin, "serve", "--dev", filepath.Join(dir, "app.gb"), "--port", "0"},
		"built":     {out, "--port", "0"},
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			for _, mark := range []string{"released", "returned"} {
				_ = os.Remove(filepath.Join(marks, mark))
			}
			p := startServe(t, args[0], args[1:]...)
			clientErr := startSlowRequest(t, p, "http://"+p.awaitListeners(1, 1)["http"])

			if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			p.awaitStderr("geblang serve: requests still running after 5s were cut off")
			err := <-clientErr
			beforeRelease := p.stderrText()
			writeFile(t, filepath.Join(marks, "released"), "x")
			code := p.awaitExit()

			if err == nil {
				t.Fatal("the cut-off request got a response")
			}
			if strings.Contains(beforeRelease, "shutdown ") || strings.Count(p.stderrText(), "shutdown after the handler returned") != 1 || strings.Contains(p.stderrText(), "shutdown while") {
				t.Fatalf("stderr: %s", p.stderrText())
			}
			if code != 0 || strings.Contains(p.stderrText(), "uncaught") {
				t.Fatalf("exit %d: %s", code, p.stderrText())
			}
		})
	}
}

func TestServe_Dev_ReloadRunsShutdownAfterTheOldHandlersReturn(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			dir, marks := cutoffSite(t)
			p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), filepath.Join(dir, "app.gb"), "--port", "0")...)
			clientErr := startSlowRequest(t, p, "http://"+p.awaitListeners(1, 1)["http"])

			rewrite(t, filepath.Join(dir, "app.gb"), `"late"`, `"later"`)
			p.awaitStderr("geblang serve: requests still running after 5s were cut off")
			err := <-clientErr
			beforeRelease := p.stderrText()
			writeFile(t, filepath.Join(marks, "released"), "x")
			p.awaitListeners(1, 2)
			code := p.terminate()

			if err == nil {
				t.Fatal("the cut-off request got a response")
			}
			if strings.Contains(beforeRelease, "shutdown ") || !strings.Contains(p.stderrText(), "shutdown after the handler returned") || strings.Contains(p.stderrText(), "shutdown while") {
				t.Fatalf("stderr: %s", p.stderrText())
			}
			if code != 0 {
				t.Fatalf("exit %d: %s", code, p.stderrText())
			}
		})
	}
}

const failingShutdown = `import io;

export func shutdown(): void {
    io.println("cleaning up");
    throw RuntimeError("cleanup failed");
}
`

func TestServe_ShutdownThatThrows_ExitsOneWithOneLine(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	entryDir := t.TempDir()
	writeFile(t, filepath.Join(entryDir, "app.gb"), "import http;\n\nexport func handle(Request req): Response {\n    return http.response(\"ok\");\n}\n\n"+failingShutdown)
	site := t.TempDir()
	writeFile(t, filepath.Join(site, "index.gb"), "import http;\n\nexport func handle(Request req): Response {\n    return http.response(\"ok\");\n}\n")
	writeFile(t, filepath.Join(site, "_serve.gb"), failingShutdown)
	builtEntry := filepath.Join(t.TempDir(), "app")
	builtSite := filepath.Join(t.TempDir(), "site")
	for _, build := range [][]string{
		{"build", "--serve", "--entry", "app", "--out", builtEntry, entryDir},
		{"build", "--serve", "--out", builtSite, site},
	} {
		if data, err := exec.Command(bin, build...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", build, err, data)
		}
	}
	runs := map[string][]string{
		"entry vm":        {bin, "serve", filepath.Join(entryDir, "app.gb"), "--port", "0"},
		"entry evaluator": {bin, "serve", "--disable-vm", filepath.Join(entryDir, "app.gb"), "--port", "0"},
		"entry built":     {builtEntry, "--port", "0"},
		"folder vm":       {bin, "serve", site, "--port", "0"},
		"folder built":    {builtSite, "--port", "0"},
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			p.awaitListeners(1, 1)

			code := p.terminate()

			stderr := p.stderrText()
			if code != 1 || !strings.Contains(stderr, "geblang serve: shutdown() failed: cleanup failed") || strings.Contains(stderr, "uncaught") {
				t.Fatalf("exit %d, stderr: %s", code, stderr)
			}
			if !strings.Contains(p.stdout.String(), "cleaning up") {
				t.Fatalf("shutdown() did not run: %q", p.stdout.String())
			}
		})
	}
}

const listenerProbeApp = `import http;
import io;

export func handle(Request req): Response {
    if (req.path == "/probe") {
        return http.response("probe");
    }
    io.stderrPrintln("slow started");
    string probe = req.header("X-Probe");
    while (true) {
        try {
            http.get(probe);
        } catch (Error e) {
            break;
        }
    }
    return http.response("drained");
}
`

// The slow HTTPS request can only finish once the plain listener refuses connections, so it drains in time only if both stop together.
func TestServe_StopsEveryListenerBeforeTheDrain(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.gb"), listenerProbeApp)
	out := filepath.Join(t.TempDir(), "app")
	if data, err := exec.Command(bin, "build", "--serve", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	tlsArgs := []string{"--port", "0", "--https-port", "0", "--self-signed"}
	runs := map[string][]string{
		"vm":        append([]string{bin, "serve", filepath.Join(dir, "app.gb")}, tlsArgs...),
		"evaluator": append([]string{bin, "serve", "--disable-vm", filepath.Join(dir, "app.gb")}, tlsArgs...),
		"built":     append([]string{out}, tlsArgs...),
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			addrs := p.awaitListeners(2, 1)
			type result struct {
				body string
				err  error
			}
			got := make(chan result, 1)
			go func() {
				req, _ := http.NewRequest("GET", "https://"+addrs["https"]+"/slow", nil)
				req.Header.Set("X-Probe", "http://"+addrs["http"]+"/probe")
				res, err := insecureClient.Do(req)
				if err != nil {
					got <- result{err: err}
					return
				}
				defer res.Body.Close()
				data, err := io.ReadAll(res.Body)
				got <- result{body: string(data), err: err}
			}()
			p.awaitStderr("slow started")

			code := p.terminate()

			r := <-got
			if code != 0 || r.err != nil || r.body != "drained" || strings.Contains(p.stderrText(), "cut off") {
				t.Fatalf("exit %d, body %q, err %v, stderr: %s", code, r.body, r.err, p.stderrText())
			}
		})
	}
}

const openWebSocketApp = `import io;
import websocket;

export func handle(dict<string, any> req): dict<string, any> {
    return websocket.upgrade(func(any conn): void {
        io.stderrPrintln("ws open");
        try {
            websocket.readText(conn);
        } catch (Error e) {
        }
        io.stderrPrintln("ws ended");
    });
}

export func shutdown(): void {
    io.stderrPrintln("shutdown ran");
}
`

func TestServe_OpenWebSocketAtTheDeadline_IsClosedBeforeShutdown(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "app.gb"), openWebSocketApp)
	out := filepath.Join(t.TempDir(), "app")
	if data, err := exec.Command(bin, "build", "--serve", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	runs := map[string][]string{
		"vm":        {bin, "serve", filepath.Join(dir, "app.gb"), "--port", "0"},
		"evaluator": {bin, "serve", "--disable-vm", filepath.Join(dir, "app.gb"), "--port", "0"},
		"built":     {out, "--port", "0"},
	}

	for name, args := range runs {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, args[0], args[1:]...)
			conn, _, err := websocket.DefaultDialer.Dial("ws://"+p.awaitListeners(1, 1)["http"]+"/", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			p.awaitStderr("ws open")

			code := p.terminate()

			stderr := p.stderrText()
			ended, ran := strings.Index(stderr, "ws ended"), strings.Index(stderr, "shutdown ran")
			if code != 0 || !strings.Contains(stderr, "were cut off") || ended < 0 || ran < ended {
				t.Fatalf("exit %d, stderr: %s", code, stderr)
			}
		})
	}
}
