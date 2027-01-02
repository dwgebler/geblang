package main

import (
	"bufio"
	"crypto/tls"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type serveProc struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdout *strings.Builder
	mu     sync.Mutex
	lines  []string
	notify chan struct{}
	done   chan struct{}
}

func startServe(t *testing.T, bin string, args ...string) *serveProc {
	t.Helper()
	cmd := exec.Command(bin, args...)
	stdout := &strings.Builder{}
	cmd.Stdout = stdout
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	p := &serveProc{t: t, cmd: cmd, stdout: stdout, notify: make(chan struct{}, 1), done: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			p.mu.Lock()
			p.lines = append(p.lines, scanner.Text())
			p.mu.Unlock()
			select {
			case p.notify <- struct{}{}:
			default:
			}
		}
		_ = cmd.Wait()
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-p.done
	})
	return p
}

func (p *serveProc) stderrText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.lines, "\n")
}

var listeningLine = regexp.MustCompile(`listening on (https?)://(\S+)`)

// awaitListeners waits for the nth set of banner lines (n counts reloads) and returns scheme -> address.
func (p *serveProc) awaitListeners(want, generation int) map[string]string {
	p.t.Helper()
	deadline := time.After(20 * time.Second)
	for {
		p.mu.Lock()
		var found []map[string]string
		current := map[string]string{}
		for _, line := range p.lines {
			if m := listeningLine.FindStringSubmatch(line); m != nil {
				current[m[1]] = m[2]
				if len(current) == want {
					found = append(found, current)
					current = map[string]string{}
				}
			}
		}
		p.mu.Unlock()
		if len(found) >= generation {
			return found[generation-1]
		}
		select {
		case <-p.notify:
		case <-p.done:
			p.t.Fatalf("serve exited before listening: %s", p.stderrText())
		case <-deadline:
			p.t.Fatalf("serve did not listen: %s", p.stderrText())
		}
	}
}

func fetch(t *testing.T, method, url, body string) (int, string, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := insecureClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(data), res.Header
}

func (p *serveProc) terminate() int {
	p.t.Helper()
	stop := func() error { return p.cmd.Process.Signal(syscall.SIGTERM) }
	if runtime.GOOS == "windows" {
		stop = p.cmd.Process.Kill
	}
	if err := stop(); err != nil {
		p.t.Fatal(err)
	}
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		p.t.Fatalf("serve did not stop: %s", p.stderrText())
	}
	return p.cmd.ProcessState.ExitCode()
}

var insecureClient = &http.Client{
	Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}
