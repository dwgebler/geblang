package bytecode_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

const proxyFromEnvChildVar = "GEBLANG_TEST_PROXY_FROM_ENV_CHILD"

// Go reads the proxy variables once per process, so the cases run in a fresh test process.
func TestParityHTTPClient_ProxyFromEnvSelectsEnvironmentProxy(t *testing.T) {
	// Arrange
	cmd := exec.Command(os.Args[0], "-test.run=^TestParityHTTPClient_ProxyFromEnvChild$", "-test.v")
	cmd.Env = append(os.Environ(), proxyFromEnvChildVar+"=1")

	// Act
	out, err := cmd.CombinedOutput()

	// Assert
	if err != nil || !strings.Contains(string(out), "--- PASS: TestParityHTTPClient_ProxyFromEnvChild") {
		t.Fatalf("child run failed: %v\n%s", err, out)
	}
}

func TestParityHTTPClient_ProxyFromEnvChild(t *testing.T) {
	if os.Getenv(proxyFromEnvChildVar) == "" {
		t.Skip("runs only as the child of TestParityHTTPClient_ProxyFromEnvSelectsEnvironmentProxy")
	}
	// Arrange
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "env proxy %s", r.URL.Host)
	}))
	defer proxy.Close()
	explicit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "explicit proxy %s", r.URL.Host)
	}))
	defer explicit.Close()
	for _, name := range []string{"HTTP_PROXY", "http_proxy"} {
		t.Setenv(name, proxy.URL)
	}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(name, "")
	}
	source := `import io;
import http;
func show(string label, func(): string fetch): void {
    try {
        io.println(label + ": " + fetch());
    } catch (IOError e) {
        io.println(label + ": direct");
    }
}
string target = "http://proxy-target.invalid/";
show("module default", func(): string { return http.get(target).text(); });
show("client default", func(): string { return http.newClient().get(target).text(); });
show("fromEnv true", func(): string { return http.newClient({"proxyFromEnv": true}).get(target).text(); });
show("fromEnv false", func(): string { return http.newClient({"proxyFromEnv": false}).get(target).text(); });
show("fromEnv false async", func(): string {
    return (await http.newClient({"proxyFromEnv": false}).getAsync(target)).text();
});
show("explicit proxy", func(): string {
    return http.newClient({"proxy": "` + explicit.URL + `", "proxyFromEnv": false}).get(target).text();
});
show("blocked via env proxy", func(): string {
    return http.newClient({"proxyFromEnv": true, "blockPrivateNetworks": true}).get("http://93.184.216.34/").text();
});
try {
    http.newClient({"proxyFromEnv": true, "blockPrivateNetworks": true}).get("http://10.0.0.1/");
    io.println("private target sent");
} catch (Error e) {
    io.println(e.message.contains("non-public address 10.0.0.1"));
}
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "module default: env proxy proxy-target.invalid\n" +
		"client default: env proxy proxy-target.invalid\n" +
		"fromEnv true: env proxy proxy-target.invalid\n" +
		"fromEnv false: direct\n" +
		"fromEnv false async: direct\n" +
		"explicit proxy: explicit proxy proxy-target.invalid\n" +
		"blocked via env proxy: env proxy 93.184.216.34\n" +
		"true\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q vm %q, want %q", eval, vm, want)
	}
}
