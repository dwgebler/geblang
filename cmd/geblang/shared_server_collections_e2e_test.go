package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const sharedHTTPServerScript = `import http;
import io;
import sys;

dict<string, int> hits = {};
set<string> seen = {};
let server = http.listen("127.0.0.1:0", func(Request req): Response {
    string key = req.query("k") ?? "none";
    hits[key] = (hits.get(key) ?? 0) + 1;
    seen.add(key);
    return http.response("${hits.length()} ${seen.length()}");
}, {"shareHandler": true});
io.println(http.serverAddr(server));
sys.sleep(60000);
`

const sharedNetServerScript = `import net;
import io;
import sys;

dict<string, int> hits = {};
set<string> seen = {};
let srv = net.serve("127.0.0.1", 0, func(dict<string, any> sock): void {
    let key = io.readLine(sock["stream"]) ?? "";
    hits[key] = (hits.get(key) ?? 0) + 1;
    seen.add(key);
    net.write(sock["handle"], "${hits.length()} ${seen.length()}\n");
}, {"shareHandler": true});
io.println(srv["localAddr"]);
sys.sleep(60000);
`

// startSharedServer runs script and returns the address it prints plus a func that reports whether it died.
func startSharedServer(t *testing.T, bin string, script string, flags []string) (string, func() string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.gb")
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, append(flags, path)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("%v: no address: %v, stderr %q", flags, err, stderr.String())
	}
	died := func() string {
		select {
		case <-exited:
			return "server exited: " + stderr.String()
		default:
			return ""
		}
	}
	return strings.TrimSpace(line), died
}

func hammer(n int, send func(i int) error) error {
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for w := 0; w < 32; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := w; i < n; i += 32 {
				if err := send(i); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	return <-errs
}

func TestSharedHTTPServer_ConcurrentCollectionWrites_KeepServing(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	client := &http.Client{Timeout: 5 * time.Second}
	for _, flags := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		// Arrange
		addr, died := startSharedServer(t, bin, sharedHTTPServerScript, flags)

		// Act
		err := hammer(3000, func(i int) error {
			resp, err := client.Get(fmt.Sprintf("http://%s/?k=%d", addr, i%500))
			if err != nil {
				return err
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			return resp.Body.Close()
		})
		var final string
		if err == nil {
			resp, getErr := client.Get("http://" + addr + "/?k=final")
			if getErr == nil {
				body, _ := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				final = string(body)
			}
		}

		// Assert
		if msg := died(); msg != "" || err != nil {
			t.Fatalf("%v: err %v; %s", flags, err, msg)
		}
		if final != "501 501" {
			t.Fatalf("%v: final count %q, want \"501 501\"", flags, final)
		}
	}
}

func TestSharedNetServer_ConcurrentCollectionWrites_KeepServing(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, flags := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		// Arrange
		addr, died := startSharedServer(t, bin, sharedNetServerScript, flags)
		send := func(key string) (string, error) {
			conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
			if err != nil {
				return "", err
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			if _, err := fmt.Fprintf(conn, "%s\n", key); err != nil {
				return "", err
			}
			return bufio.NewReader(conn).ReadString('\n')
		}

		// Act
		err := hammer(1500, func(i int) error {
			_, err := send(fmt.Sprintf("k%d", i%500))
			return err
		})
		final := ""
		if err == nil {
			final, err = send("final")
		}

		// Assert
		if msg := died(); msg != "" || err != nil {
			t.Fatalf("%v: err %v; %s", flags, err, msg)
		}
		if strings.TrimSpace(final) != "501 501" {
			t.Fatalf("%v: final count %q, want \"501 501\"", flags, final)
		}
	}
}
