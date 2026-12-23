package bytecode_test

import (
	"os"
	"testing"
)

func TestHTTPPerCallTLSOptionsCloseConnectionsParity(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("needs /proc/self/fd")
	}
	source := `
import http;
import io;
import sys;

func openFiles(): int {
    return io.listDir("/proc/self/fd").length();
}

let server = http.listen("127.0.0.1:0", func(Request req): any { return "ok"; }, {"tls": {"selfSigned": true}});
string url = "https://" + http.serverAddr(server) + "/";
let options = {"tls": {"caCerts": http.serverCert(server)}};
int before = openFiles();
for (_ in 0..<30) {
    http.get(url, {}, options).text();
}
bool settled = false;
for (_ in 0..<100) {
    if (openFiles() <= before + 4) {
        settled = true;
        break;
    }
    sys.sleep(50);
}
http.shutdown(server, 2000);
io.println("settled ${settled}");
`
	evalOut, vmOut := parityOutputsStdlib(t, source)

	if evalOut != "settled true\n" || vmOut != evalOut {
		t.Fatalf("evaluator %q, vm %q", evalOut, vmOut)
	}
}
