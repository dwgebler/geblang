//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"geblang/internal/cdp"
)

// fakeChrome answers the first command over the DevTools pipe and, like Chrome, ends with its children when the pipe closes.
const fakeChrome = `sleep 300 &
child=$!
[ -n "$FAKE_CHROME_SILENT" ] || printf '{"id":1,"result":{}}\0' >&4
cat <&3 >/dev/null
kill $child
`

type chromeRun struct {
	t    *testing.T
	temp string
	pids string
	cmd  *exec.Cmd
	out  *bufio.Reader
}

// startWithChrome runs bin with a Chrome that records its process id; an empty chrome means the fake.
func startWithChrome(t *testing.T, chrome string, env []string, bin string, args ...string) *chromeRun {
	t.Helper()
	// Chrome keeps a socket below its temp directory, and a socket's path must be short.
	dir, err := os.MkdirTemp("", "gb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	r := &chromeRun{t: t, temp: filepath.Join(dir, "tmp"), pids: filepath.Join(dir, "pids")}
	if err := os.Mkdir(r.temp, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho $$ >> '" + r.pids + "'\n"
	if chrome == "" {
		script += fakeChrome
	} else {
		script += "exec '" + chrome + "' --no-sandbox \"$@\"\n"
	}
	wrapper := filepath.Join(dir, "chrome")
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r.cmd = exec.Command(bin, args...)
	r.cmd.Env = append(append(os.Environ(), "GEBLANG_CHROME="+wrapper, "TMPDIR="+r.temp), env...)
	r.cmd.Stderr = os.Stderr
	stdout, err := r.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r.out = bufio.NewReader(stdout)
	t.Cleanup(func() {
		_ = r.cmd.Process.Kill()
		for _, pid := range r.chromes() {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	})
	return r
}

func (r *chromeRun) waitUntil(what string, done func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("still waiting for %s", what)
		}
	}
}

func (r *chromeRun) chromes() []int {
	data, _ := os.ReadFile(r.pids)
	var pids []int
	for _, line := range strings.Fields(string(data)) {
		pid, _ := strconv.Atoi(line)
		pids = append(pids, pid)
	}
	return pids
}

func (r *chromeRun) waitReady() {
	r.t.Helper()
	line, err := r.out.ReadString('\n')
	if err != nil || line != "ready\n" {
		r.t.Fatalf("program did not get ready: %q %v", line, err)
	}
}

// signal sends sig to the program and returns what it printed afterwards and how it ended.
func (r *chromeRun) signal(sig syscall.Signal) (string, syscall.WaitStatus) {
	r.t.Helper()
	if err := r.cmd.Process.Signal(sig); err != nil {
		r.t.Fatal(err)
	}
	rest, _ := io.ReadAll(r.out)
	_ = r.cmd.Wait()
	return string(rest), r.cmd.ProcessState.Sys().(syscall.WaitStatus)
}

// expectNoChrome waits for every process in each Chrome's group to end.
func (r *chromeRun) expectNoChrome(count int) {
	r.t.Helper()
	pids := r.chromes()
	if len(pids) != count {
		r.t.Fatalf("%d Chromes started, want %d", len(pids), count)
	}
	for _, pid := range pids {
		r.waitUntil(fmt.Sprintf("Chrome %d to end", pid), func() bool { return syscall.Kill(-pid, 0) == syscall.ESRCH })
	}
}

func (r *chromeRun) profiles() []string {
	var found []string
	for _, pattern := range []string{"geblang-chrome-*", "*/geblang-chrome-*"} {
		matches, _ := filepath.Glob(filepath.Join(r.temp, pattern))
		found = append(found, matches...)
	}
	return found
}

func writeBrowserProgram(t *testing.T, source string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "main.gb")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const twoBrowsers = `import browser; import io; import sys;
let a = browser.launch();
let b = browser.launch();
io.println("ready");
sys.sleep(60000);
io.println("not ended");
`

func TestSignal_EndsChromeWithTheProgram(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	program := writeBrowserProgram(t, twoBrowsers)
	chromes := map[string]string{"fake": ""}
	if real := cdp.FindChrome(); real != "" {
		chromes["real"] = real
	}
	for name, chrome := range chromes {
		for _, backend := range []string{"--vm-strict", "--disable-vm"} {
			for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP, syscall.SIGKILL} {
				t.Run(fmt.Sprintf("%s %s %v", name, backend, sig), func(t *testing.T) {
					r := startWithChrome(t, chrome, nil, bin, "--allow-browser", backend, program)
					r.waitReady()

					rest, status := r.signal(sig)

					if !status.Signaled() || status.Signal() != sig || rest != "" {
						t.Fatalf("ended with status %#x and output %q", status, rest)
					}
					r.expectNoChrome(2)
					if left := r.profiles(); sig != syscall.SIGKILL && len(left) != 0 {
						t.Fatalf("profiles left: %v", left)
					}
				})
			}
		}
	}
}

func TestSignal_EndsChromeThatIsStillStarting(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	program := writeBrowserProgram(t, twoBrowsers)
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		t.Run(sig.String(), func(t *testing.T) {
			r := startWithChrome(t, "", []string{"FAKE_CHROME_SILENT=1"}, bin, "--allow-browser", program)
			r.waitUntil("Chrome to start", func() bool { return len(r.chromes()) == 1 })

			rest, status := r.signal(sig)

			if !status.Signaled() || status.Signal() != sig || rest != "" {
				t.Fatalf("ended with status %#x and output %q", status, rest)
			}
			r.expectNoChrome(1)
			if left := r.profiles(); sig != syscall.SIGKILL && len(left) != 0 {
				t.Fatalf("profiles left: %v", left)
			}
		})
	}
}

func TestSignal_LeavesTheProgramsOwnHandlerInCharge(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cases := []struct {
		name, source, output string
		exit                 int
		signaled             bool
	}{
		{"handler that exits", `sys.onSignal("SIGTERM", func(string s): void { io.println(s); sys.exit(7); });
io.println("ready"); sys.sleep(60000);`, "SIGTERM\n", 7, false},
		{"handler that carries on", `import store; let st = store.Store();
sys.onSignal("SIGTERM", func(string s): void { io.println(s); st.set("got", true); });
io.println("ready");
while (!st.has("got")) { sys.sleep(5); }
b.close(); io.println("end");`, "SIGTERM\nend\n", 0, false},
		{"handler that was cleared", `sys.onSignal("SIGTERM", func(string s): void { io.println("handled"); });
sys.clearSignal("SIGTERM");
io.println("ready"); sys.sleep(60000);`, "", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			program := writeBrowserProgram(t, "import browser; import io; import sys;\nlet b = browser.launch();\n"+tc.source)
			r := startWithChrome(t, "", nil, bin, "--allow-browser", program)
			r.waitReady()

			rest, status := r.signal(syscall.SIGTERM)

			if rest != tc.output || status.Signaled() != tc.signaled || (!tc.signaled && status.ExitStatus() != tc.exit) {
				t.Fatalf("ended with status %#x and output %q", status, rest)
			}
			r.expectNoChrome(1)
			if left := r.profiles(); len(left) != 0 {
				t.Fatalf("profiles left: %v", left)
			}
		})
	}
}

func TestSignal_EndsChromeOfParallelTestWorkers(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	file := `import browser; import sys; import test;
class HangsTest extends test.Test {
    @test func hangs(): void { let b = browser.launch(); sys.sleep(60000); b.close(); }
}
`
	corpus := writeTestCorpus(t, map[string]string{"a_test.gb": file, "b_test.gb": file})
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGKILL} {
		t.Run(sig.String(), func(t *testing.T) {
			r := startWithChrome(t, "", nil, bin, "test", "--allow-browser", "--jobs", "2", corpus)
			r.waitUntil("both Chromes to start", func() bool { return len(r.chromes()) == 2 })

			_, status := r.signal(sig)

			if sig == syscall.SIGINT {
				if status.ExitStatus() != 1 {
					t.Fatalf("ended with status %#x", status)
				}
			} else if !status.Signaled() || status.Signal() != sig {
				t.Fatalf("ended with status %#x", status)
			}
			r.expectNoChrome(2)
			r.waitUntil("profiles to go", func() bool { return len(r.profiles()) == 0 })
		})
	}
}

func TestLimit_EndsChromeAndRemovesItsProfile(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	program := writeBrowserProgram(t, `import browser; import io;
let b = browser.launch();
while (true) { io.println("more"); }
`)
	r := startWithChrome(t, "", nil, bin, "--allow-browser", "--max-output", "1kb", program)

	_, _ = io.Copy(io.Discard, r.out)
	_ = r.cmd.Wait()

	if code := r.cmd.ProcessState.ExitCode(); code != 123 {
		t.Fatalf("exit code %d, want 123", code)
	}
	r.expectNoChrome(1)
	if left := r.profiles(); len(left) != 0 {
		t.Fatalf("profiles left: %v", left)
	}
}

func TestSignal_BuiltBinaryEndsChrome(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := writeTestCorpus(t, map[string]string{
		"geblang.yaml": "name: app\n",
		"main.gb":      "module main;\nimport browser; import io; import sys;\nexport func main(list<string> args): int { let b = browser.launch(); io.println(\"ready\"); sys.sleep(60000); return 0; }\n",
	})
	built := filepath.Join(t.TempDir(), "app")
	if out, err := exec.Command(bin, "build", "--entry", "main", "--allow-browser", "--out", built, app).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		t.Run(sig.String(), func(t *testing.T) {
			r := startWithChrome(t, "", nil, built)
			r.waitReady()

			_, status := r.signal(sig)

			if !status.Signaled() || status.Signal() != sig {
				t.Fatalf("ended with status %#x", status)
			}
			r.expectNoChrome(1)
			if left := r.profiles(); sig != syscall.SIGKILL && len(left) != 0 {
				t.Fatalf("profiles left: %v", left)
			}
		})
	}
}
