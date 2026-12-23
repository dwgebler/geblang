package bytecode_test

import (
	"os/exec"
	"testing"
)

func TestParitySMTPTLSMinVersion_RefusesOlderServersAndBadValues(t *testing.T) {
	// Arrange
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl is not available")
	}
	source := `import io;
import smtp;
import proc;
let message = {"from": "a@example.com", "to": "b@example.com", "subject": "s", "text": "t"};
func attempt(string min): string {
    let dir = io.tempDir("smtp-tls");
    let p = proc.spawn("sh", ["-c", "openssl req -x509 -newkey rsa:2048 -nodes -keyout k.pem -out c.pem -days 1 -subj /CN=localhost 2>/dev/null && exec openssl s_server -tls1_2 -naccept 1 -accept 127.0.0.1:0 -cert c.pem -key k.pem"], {"cwd": dir});
    int port = 0;
    while (port == 0) {
        let line = p.stdout.readLine() as string;
        if (line.startsWith("ACCEPT ")) {
            port = line.split(":")[1] as int;
        }
    }
    string got = "sent";
    try {
        smtp.send({"host": "127.0.0.1", "port": port, "tls": {"minVersion": min}, "insecureSkipVerify": true, "timeoutMs": 1500}, {"from": "a@example.com", "to": "b@example.com", "subject": "s", "text": "t"});
    } catch (Error e) {
        got = e.message.contains("protocol version") ? "refused" : typeof(e) as string;
    }
    p.kill();
    p.wait();
    return got;
}
io.println(attempt("1.3"));
io.println(attempt("1.2"));
for (key in ["tls", "startTLS"]) {
    try {
        smtp.send({"host": "127.0.0.1", "port": 1, key as string: {"minVersion": "1.1"}}, message);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    smtp.send({"host": "127.0.0.1", "port": 1, "tls": "yes"}, message);
} catch (Error e) {
    io.println(e.message);
}
`
	want := "refused\nTimeoutError\n" +
		"smtp.send config.tls.minVersion must be \"1.2\" or \"1.3\"\n" +
		"smtp.send config.startTLS.minVersion must be \"1.2\" or \"1.3\"\n" +
		"smtp.send config.tls must be bool or dict\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
