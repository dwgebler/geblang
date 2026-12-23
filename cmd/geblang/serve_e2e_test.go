//go:build !windows

package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var serveRuntimes = map[string][]string{"vm": nil, "evaluator": {"--disable-vm"}}

type serveProc struct {
	t      *testing.T
	cmd    *exec.Cmd
	stdout *strings.Builder
	mu     sync.Mutex
	lines  []string
	notify chan struct{}
	done   chan struct{}
}

func serveFixture(t *testing.T, parts ...string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "tests", "serve"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func copyServeFixture(t *testing.T, dir string) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(serveFixture(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(serveFixture(t, dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dst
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

func (p *serveProc) terminate() int {
	p.t.Helper()
	if err := p.cmd.Process.Signal(syscall.SIGTERM); err != nil {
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

func TestServe_BasicEntry_ServesIsolatedRequestsAndShutsDownOnSigterm(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			args := append([]string{"serve"}, runtimeFlags...)
			args = append(args, serveFixture(t, "basic", "app.gb"), "--port=0", "--", "one", "two")
			p := startServe(t, bin, args...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			_, first, _ := fetch(t, "GET", base+"/a", "")
			_, second, _ := fetch(t, "GET", base+"/b", "")
			_, argsBody, _ := fetch(t, "GET", base+"/args", "")
			tooLong, _, _ := fetch(t, "POST", base+"/a", "0123456789")
			boomStatus, boomBody, _ := fetch(t, "GET", base+"/boom", "")
			code := p.terminate()

			if first != "hello /a hits=1" || second != "hello /b hits=1" {
				t.Fatalf("requests not isolated: %q, %q", first, second)
			}
			if argsBody != `args ["one", "two"]` {
				t.Fatalf("script args: %q", argsBody)
			}
			if tooLong != http.StatusRequestEntityTooLarge {
				t.Fatalf("serverOptions maxBodyBytes not applied: status %d", tooLong)
			}
			if boomStatus != 500 || strings.Contains(boomBody, "boom") {
				t.Fatalf("handler error leaked without --dev: %d %q", boomStatus, boomBody)
			}
			if code != 0 || strings.Count(p.stdout.String(), "shutdown") != 1 {
				t.Fatalf("exit %d, stdout %q", code, p.stdout.String())
			}
		})
	}
}

func TestServe_SharedHandlerAndCallableHandle_OnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			shared := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), serveFixture(t, "shared", "counter.gb"), "--port", "0")...)
			sharedBase := "http://" + shared.awaitListeners(1, 1)["http"]
			_, _, _ = fetch(t, "GET", sharedBase+"/", "")
			_, second, _ := fetch(t, "GET", sharedBase+"/", "")

			routed := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), serveFixture(t, "routed", "site.gb"), "--port", "0")...)
			status, body, _ := fetch(t, "PUT", "http://"+routed.awaitListeners(1, 1)["http"]+"/x", "")

			if second != "hits=2" {
				t.Fatalf("shareHandler from serverOptions not applied: %q", second)
			}
			if status != 201 || body != "routed PUT /x" {
				t.Fatalf("callable handle: %d %q", status, body)
			}
		})
	}
}

func TestServe_InvalidEntryOrFlags_ExitWithUsageError(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(name, src string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	noHandle := write("nohandle.gb", "export func main(): void {}\n")
	both := write("both.gb", "import http;\nexport func handle(Request r): Response { return http.response(\"x\"); }\nexport func main(): void {}\n")
	collides := write("json.gb", "import http;\nexport func handle(Request r): Response { return http.response(\"x\"); }\n")
	app := serveFixture(t, "basic", "app.gb")
	cases := []struct {
		args []string
		want string
	}{
		{[]string{noHandle}, "does not export handle"},
		{[]string{both}, "exports both handle and main"},
		{[]string{collides}, "shares its name with the json module"},
		{[]string{}, "missing entry file"},
		{[]string{app, "extra"}, "pass script arguments after --"},
		{[]string{app, "--bogus"}, "unknown flag --bogus"},
		{[]string{app, "--port", "70000"}, "port number from 0 to 65535"},
		{[]string{app, "--dev=yes"}, "--dev does not take a value"},
		{[]string{app, "--self-signed"}, "a certificate flag needs --https-port"},
		{[]string{app, "--https-port", "8443"}, "--https-port needs"},
		{[]string{app, "--https-port", "8443", "--self-signed", "--autocert", "a.example"}, "give only one of"},
		{[]string{app, "--https-port", "8443", "--tls-cert", "c.pem"}, "must be given together"},
		{[]string{app, "--redirect-https"}, "--redirect-https needs --https-port"},
		{[]string{app, "--autocert-email", "a@example.com"}, "need --autocert"},
		{[]string{app, "--no-http"}, "--no-http needs --https-port"},
		{[]string{app, "--no-http", "--https-port", "8443", "--self-signed", "--port", "80"}, "cannot be combined"},
		{[]string{app, "--port", "8443", "--https-port", "8443", "--self-signed"}, "must differ from --port"},
		{[]string{app, "--https-port", "443", "--autocert", "a.example"}, "--autocert needs a public --host"},
	}
	for _, tc := range cases {
		cmd := exec.Command(bin, append([]string{"serve"}, tc.args...)...)
		out, err := cmd.CombinedOutput()

		if cmd.ProcessState.ExitCode() != 2 || !strings.Contains(string(out), tc.want) {
			t.Errorf("%v: exit %d (%v), output %q, want %q", tc.args, cmd.ProcessState.ExitCode(), err, out, tc.want)
		}
	}
}

func TestServe_HTTPS_SelfSignedCertFilesRedirectAndHTTPSOnly(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := serveFixture(t, "basic", "app.gb")
	certFile, keyFile := writeTestCert(t)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			redirecting := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), app, "--port", "0", "--https-port", "0", "--self-signed", "--redirect-https")...)
			addrs := redirecting.awaitListeners(2, 1)
			_, secureBody, _ := fetch(t, "GET", "https://"+addrs["https"]+"/s", "")
			redirectStatus, _, headers := fetch(t, "GET", "http://"+addrs["http"]+"/p?q=1", "")
			_, httpsPort, _ := net.SplitHostPort(addrs["https"])

			withFiles := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), app, "--no-http", "--https-port", "0", "--tls-cert", certFile, "--tls-key", keyFile)...)
			filesAddrs := withFiles.awaitListeners(1, 1)
			res, err := insecureClient.Get("https://" + filesAddrs["https"] + "/f")
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()

			if secureBody != "hello /s hits=1" {
				t.Fatalf("https body %q", secureBody)
			}
			if redirectStatus != http.StatusPermanentRedirect || headers.Get("Location") != "https://127.0.0.1:"+httpsPort+"/p?q=1" {
				t.Fatalf("redirect %d to %q", redirectStatus, headers.Get("Location"))
			}
			if _, ok := filesAddrs["http"]; ok || strings.Contains(withFiles.stderrText(), "http://") {
				t.Fatalf("--no-http still listened: %s", withFiles.stderrText())
			}
			if got := res.TLS.PeerCertificates[0].Subject.CommonName; got != "geblang-serve-test" {
				t.Fatalf("served certificate %q, want the --tls-cert one", got)
			}
		})
	}
}

func TestServe_Dev_ReloadsEditsKeepsOldCodeOnSyntaxErrorAndSendsTraces(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			got := observeDevReload(t, bin, runtimeFlags)

			if got.bodies != [4]string{"v1 one", "v2 one", "v2 two", "v2 two"} {
				t.Fatalf("bodies before edit, after entry edit, after module edit, after syntax error: %q", got.bodies)
			}
			if !strings.Contains(got.trace, "kaboom") {
				t.Fatalf("--dev did not override serverOptions debug: %q", got.trace)
			}
			if got.code != 0 || got.shutdowns != 3 {
				t.Fatalf("exit %d, shutdown calls %d", got.code, got.shutdowns)
			}
		})
	}
}

// The --dev watcher compiles while requests are served, so the scenario also runs under the race detector.
func TestServe_Dev_ReloadScenarioNoRace(t *testing.T) {
	if os.Getenv("GEBLANG_CONCURRENCY_REPRO") != "1" {
		t.Skip("set GEBLANG_CONCURRENCY_REPRO=1 to run the server concurrency check")
	}
	bin := buildGeblangBinary(t, true)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			got := observeDevReload(t, bin, runtimeFlags)

			if got.code != 0 || got.bodies[3] != "v2 two" {
				t.Fatalf("race build: exit %d, bodies %q", got.code, got.bodies)
			}
		})
	}
}

type devReloadResult struct {
	bodies    [4]string
	trace     string
	code      int
	shutdowns int
}

func observeDevReload(t *testing.T, bin string, runtimeFlags []string) devReloadResult {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "greet.gb"), "module greet;\nexport func word(): string { return \"one\"; }\n")
	writeFile(t, filepath.Join(dir, "site.gb"), `import http;
import io;
import greet;
export func handle(Request req): Response {
    if (req.path == "/boom") { throw ValueError("kaboom"); }
    return http.response("v1 " + greet.word());
}
export func serverOptions(): dict<string, any> { return {"debug": false}; }
export func shutdown(): void { io.println("shutdown"); }
`)
	p := startServe(t, bin, append(append([]string{"serve", "--dev"}, runtimeFlags...), filepath.Join(dir, "site.gb"), "--port", "0")...)
	base := "http://" + p.awaitListeners(1, 1)["http"]
	_, initial, _ := fetch(t, "GET", base+"/", "")
	_, trace, _ := fetch(t, "GET", base+"/boom", "")

	rewrite(t, filepath.Join(dir, "site.gb"), "v1 ", "v2 ")
	base = "http://" + p.awaitListeners(1, 2)["http"]
	_, afterEntryEdit, _ := fetch(t, "GET", base+"/", "")

	rewrite(t, filepath.Join(dir, "greet.gb"), `"one"`, `"two"`)
	base = "http://" + p.awaitListeners(1, 3)["http"]
	_, afterModuleEdit, _ := fetch(t, "GET", base+"/", "")

	rewrite(t, filepath.Join(dir, "greet.gb"), `return "two";`, `return "two"`)
	awaitStderr(t, p, "not reloading")
	_, afterSyntaxError, _ := fetch(t, "GET", base+"/", "")
	code := p.terminate()
	return devReloadResult{
		bodies:    [4]string{initial, afterEntryEdit, afterModuleEdit, afterSyntaxError},
		trace:     trace,
		code:      code,
		shutdowns: strings.Count(p.stdout.String(), "shutdown"),
	}
}

func TestServe_SecondRunLoadsCachedBytecode(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	cacheRoot := isolatedBytecodeCache(t)
	dir := copyServeFixture(t, "basic")
	var bodies []string
	var cached []int
	for run := 0; run < 2; run++ {
		p := startServe(t, bin, "serve", filepath.Join(dir, "app.gb"), "--port", "0")
		_, body, _ := fetch(t, "GET", "http://"+p.awaitListeners(1, 1)["http"]+"/c", "")
		bodies = append(bodies, body)
		p.terminate()
		cached = append(cached, countFiles(t, cacheRoot, ".gbc"))
	}

	if cached[0] == 0 || cached[1] != cached[0] {
		t.Fatalf("bytecode cache entries after each run: %v", cached)
	}
	if bodies[0] != "hello /c hits=1" || bodies[1] != bodies[0] {
		t.Fatalf("cached run differs: %q", bodies)
	}
}

func TestServe_BuildServeBinary_ServesAndRejectsDev(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := copyServeFixture(t, "routed")
	out := filepath.Join(t.TempDir(), "site")
	build := exec.Command(bin, "build", "--serve", "--entry", "site", "--out", out, "--docker", dir)
	if data, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	dockerfile, err := os.ReadFile(filepath.Join(filepath.Dir(out), "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}

	p := startServe(t, out, "--port", "0")
	status, body, _ := fetch(t, "GET", "http://"+p.awaitListeners(1, 1)["http"]+"/b", "")
	devOut, _ := exec.Command(out, "--dev").CombinedOutput()
	noHandle := t.TempDir()
	writeFile(t, filepath.Join(noHandle, "plain.gb"), "export func main(): void {}\n")
	refused, refusedErr := exec.Command(bin, "build", "--serve", "--entry", "plain", "--out", filepath.Join(t.TempDir(), "x"), noHandle).CombinedOutput()

	if status != 201 || body != "routed GET /b" {
		t.Fatalf("built binary: %d %q", status, body)
	}
	if !strings.Contains(string(devOut), "--dev is not available in a built binary") {
		t.Fatalf("built binary accepted --dev: %q", devOut)
	}
	if refusedErr == nil || !strings.Contains(string(refused), "does not export handle") {
		t.Fatalf("build without handle: %v %q", refusedErr, refused)
	}
	if !strings.Contains(string(dockerfile), `CMD ["--host", "0.0.0.0", "--port", "8080"]`) || !strings.Contains(string(dockerfile), "EXPOSE 8080") {
		t.Fatalf("Dockerfile:\n%s", dockerfile)
	}
}

func TestServe_HelpAndCompletionListServeFlags(t *testing.T) {
	bin := buildGeblangBinary(t, false)

	help, _ := exec.Command(bin, "serve", "--help").CombinedOutput()
	completion, _ := exec.Command(bin, "completion", "bash").CombinedOutput()

	for _, flag := range []string{"--host", "--port", "--https-port", "--tls-cert", "--tls-key", "--self-signed", "--autocert", "--autocert-cache", "--autocert-email", "--redirect-https", "--no-http", "--dev"} {
		if !strings.Contains(string(help), flag) || !strings.Contains(string(completion), flag) {
			t.Errorf("%s missing from help or completion", flag)
		}
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// rewrite edits a watched file; the mtime bump keeps same-size edits visible to the --dev poller.
func rewrite(t *testing.T, path, old, replacement string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), old) {
		t.Fatalf("%s does not contain %q", path, old)
	}
	writeFile(t, path, strings.Replace(string(data), old, replacement, 1))
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}
}

func awaitStderr(t *testing.T, p *serveProc, want string) {
	t.Helper()
	deadline := time.After(20 * time.Second)
	for !strings.Contains(p.stderrText(), want) {
		select {
		case <-p.notify:
		case <-deadline:
			t.Fatalf("stderr never contained %q: %s", want, p.stderrText())
		}
	}
}

func countFiles(t *testing.T, root, ext string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(path) == ext {
			n++
		}
		return nil
	})
	return n
}

func writeTestCert(t *testing.T) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "geblang-serve-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	writeFile(t, certFile, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	writeFile(t, keyFile, string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})))
	return certFile, keyFile
}
