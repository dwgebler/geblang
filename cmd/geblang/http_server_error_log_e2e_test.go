package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPServerErrorLog_DefaultsToStderr_OnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	script := filepath.Join(t.TempDir(), "server.gb")
	src := `import http;
import sockets;
import time;
let server = http.listen("127.0.0.1:0", func(dict<string, any> r): dict<string, any> {
    return {"status": 200, "body": "ok"};
}, {"tls": {"selfSigned": true}});
let conn = sockets.dial("127.0.0.1", http.serverAddr(server).split(":")[1] as int);
conn.write("not a tls handshake\r\n\r\n");
time.sleep(200);
conn.close();
time.sleep(200);
http.close(server);
`
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, runtimeFlag := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		cmd := exec.Command(bin, append(runtimeFlag, script)...)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		err := cmd.Run()

		if err != nil || !strings.Contains(stderr.String(), "http.listen: http: TLS handshake error") {
			t.Fatalf("%v: err %v, stderr %q", runtimeFlag, err, stderr.String())
		}
	}
}
