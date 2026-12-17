package bytecode_test

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// startGreetingServer accepts connections and writes greeting to each, then holds them open.
func startGreetingServer(t *testing.T, greeting string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = conn.Write([]byte(greeting))
				buf := make([]byte, 4096)
				for {
					if _, err := conn.Read(buf); err != nil {
						return
					}
				}
			}()
		}
	}()
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	return port
}

func TestParitySMTPReplyCapAndTimeout(t *testing.T) {
	longPort := startGreetingServer(t, strings.Repeat("220-"+strings.Repeat("g", 996)+"\r\n", 1100))
	silentPort := startGreetingServer(t, "")
	src := fmt.Sprintf(`import io;
import smtp;
func attempt(string port, dict<string, any> extra): void {
    dict<string, any> config = {"host": "127.0.0.1", "port": port as int, "startTLS": false, ...extra};
    try {
        smtp.send(config, {"from": "a@example.com", "to": "b@example.com", "text": "t"});
        io.println("sent");
    } catch (IOError e) {
        io.println("${typeof(e)}" + (e instanceof TimeoutError ? "" : " " + e.message));
    }
}
attempt("%s", {});
attempt("%s", {"timeoutMs": 200});
`, longPort, silentPort)

	ev, vm := parityOutputsStdlib(t, src)

	want := "IOError smtp.send server reply exceeds 1048576 bytes\nTimeoutError\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParitySSHExecOutputCapAndTimeout(t *testing.T) {
	srv := startSSHTestServer(t)
	defer srv.stop()
	src := fmt.Sprintf(`import io;
import ssh;
let c = ssh.connect("alice@127.0.0.1", {"port": %s, "password": "secret", "insecureSkipHostKey": true});
func attempt(string cmd, dict<string, any> opts): void {
    try {
        io.println("ok ${c.exec(cmd, opts).stdout.length()}");
    } catch (IOError e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
attempt("emit 1000", {"maxOutputBytes": 1000});
attempt("emit 1001", {"maxOutputBytes": 1000});
attempt("emit 67108865", {});
attempt("emit 2000000", {});
attempt("hang", {"timeoutMs": 200});
c.close();
`, srv.port())

	ev, vm := parityOutputsStdlib(t, src)

	want := "ok 1000\nIOError ssh exec output exceeds 1000 bytes\nIOError ssh exec output exceeds 67108864 bytes\nok 2000000\nTimeoutError ssh exec did not finish within timeoutMs (200ms)\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityProcessStreamLineCap(t *testing.T) {
	src := `import io;
import proc;
func firstLine(string script): void {
    let p = proc.spawn("sh", ["-c", script]);
    try {
        io.println("ok ${(p.stdout.readLine() as string).length()}");
    } catch (IOError e) {
        io.println("IOError ${e.message}");
    }
    p.kill();
    p.wait();
}
firstLine("head -c 1048576 /dev/zero | tr '\\0' a; echo");
firstLine("head -c 1048577 /dev/zero | tr '\\0' a; echo");
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "ok 1048576\nIOError line exceeds 1048576 bytes\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}

func TestParityRequestStreamEventCapAndIdleTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher := w.(http.Flusher)
		if r.URL.Path == "/idle" {
			_, _ = w.Write([]byte("first\n"))
			flusher.Flush()
			time.Sleep(800 * time.Millisecond)
			_, _ = w.Write([]byte("second\n"))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(strings.Repeat("data: "+strings.Repeat("x", 400)+"\n", 3) + "\n"))
	}))
	defer srv.Close()
	src := fmt.Sprintf(`import io;
import http;
func event(dict<string, any> opts): void {
    let s = http.requestStream(opts);
    try {
        io.println("ok ${(s.nextEvent() as dict<string, string>)["data"].length()}");
    } catch (IOError e) {
        io.println("${typeof(e)} ${e.message} ${s.done()}");
    }
}
func idle(dict<string, any> opts): void {
    let s = http.requestStream(opts);
    try {
        io.println("ok ${s.read()} ${s.read()}");
    } catch (IOError e) {
        io.println("${typeof(e)}");
    }
    s.close();
}
event({"url": "%[1]s/"});
event({"url": "%[1]s/", "maxEventBytes": 1000});
idle({"url": "%[1]s/idle", "idleTimeoutMs": 200});
idle({"url": "%[1]s/idle", "idleTimeoutMs": 0});
`, srv.URL)

	ev, vm := parityOutputsStdlib(t, src)

	want := "ok 1202\nIOError server-sent event data exceeds 1000 bytes true\nTimeoutError\nok first second\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
