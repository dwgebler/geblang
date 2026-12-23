package bytecode_test

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// tls12OnlyServer serves "ok" over TLS with 1.2 as the highest version.
func tls12OnlyServer(t *testing.T) string {
	t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "ok")
	}))
	server.TLS = &tls.Config{MaxVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server.URL
}

// tls12ProbeServer answers /probe?addr=host:port with the outcome of a TLS 1.2-only handshake to addr.
func tls12ProbeServer(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := tls.DialWithDialer(&net.Dialer{}, "tcp", r.URL.Query().Get("addr"), &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}) //nolint:gosec
		if err != nil {
			fmt.Fprint(w, "refused")
			return
		}
		conn.Close()
		fmt.Fprint(w, "accepted")
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestParityTLSMinVersion_ClientRefusesAServerBelowIt(t *testing.T) {
	// Arrange
	url := tls12OnlyServer(t)
	source := strings.ReplaceAll(`import io;
import http;
string url = "URL";
io.println(http.newClient({"tls": {"verify": false, "minVersion": "1.2"}}).get(url).text());
for (call in ["client", "request", "stream"]) {
    try {
        if (call == "client") {
            http.newClient({"tls": {"verify": false, "minVersion": "1.3"}}).get(url);
        } else if (call == "request") {
            http.requestWithOptions({"url": url, "tls": {"verify": false, "minVersion": "1.3"}});
        } else {
            http.requestStream({"url": url, "tls": {"verify": false, "minVersion": "1.3"}});
        }
        io.println("connected");
    } catch (Error e) {
        io.println("${call} refused ${e.message.contains("protocol version")}");
    }
}
for (bad in ["1.1", "1.4", 1.3]) {
    try {
        http.newClient({"tls": {"minVersion": bad}});
    } catch (ValueError e) {
        io.println(e.message);
    }
}
`, "URL", url)
	want := "ok\nclient refused true\nrequest refused true\nstream refused true\n" +
		strings.Repeat("http.newClient tls.minVersion must be \"1.2\" or \"1.3\"\n", 3)

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityTLSMinVersion_ServerRefusesAClientBelowIt(t *testing.T) {
	// Arrange
	probe := tls12ProbeServer(t)
	source := strings.ReplaceAll(`import io;
import http;
for (min in ["1.2", "1.3"]) {
    let server = http.listen("127.0.0.1:0", func(Request req): any { return "ok"; }, {"tls": {"selfSigned": true, "minVersion": min}});
    io.println("${min} ${http.get("PROBE/probe?addr=" + http.serverAddr(server)).text()}");
    http.shutdown(server, 2000);
}
try {
    http.listen("127.0.0.1:0", func(Request req): any { return "ok"; }, {"tls": {"selfSigned": true, "minVersion": "tls1.3"}});
} catch (ValueError e) {
    io.println(e.message);
}
`, "PROBE", probe)
	want := "1.2 accepted\n1.3 refused\nhttp.listen tls.minVersion must be \"1.2\" or \"1.3\"\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
