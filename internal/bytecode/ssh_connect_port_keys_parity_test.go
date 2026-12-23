package bytecode_test

import (
	"fmt"
	"testing"
)

func TestParitySSH_PortRangeUnknownKeysAndSftpModeRaiseValueError(t *testing.T) {
	// Arrange
	srv := startSSHTestServer(t)
	defer srv.stop()
	source := fmt.Sprintf(`import io;
import ssh;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (Error e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
func opts(string key, any value): dict<string, any> {
    dict<string, any> o = {"port": %s, "password": "secret", "insecureSkipHostKey": true};
    o[key] = value;
    return o;
}
show(func(): any { return ssh.connect("alice@127.0.0.1", opts("port", 0)); });
show(func(): any { return ssh.connect("alice@127.0.0.1", opts("port", -22)); });
show(func(): any { return ssh.connect("alice@127.0.0.1", opts("port", 65536)); });
show(func(): any { return ssh.connect("alice@127.0.0.1", opts("prot", 22)); });
show(func(): any { return ssh.connect("alice@127.0.0.1", opts("maxOutputBytes", 1)); });
let c = ssh.connect("alice@127.0.0.1", opts("timeoutMs", 5000));
show(func(): any { return c.sftpOpen("/tmp/x", "rw"); });
show(func(): any { return c.sftpOpen("/tmp/x", ""); });
c.close();
io.println("done");
`, srv.port())
	want := `ValueError ssh.connect options.port 0 is out of range 1-65535
ValueError ssh.connect options.port -22 is out of range 1-65535
ValueError ssh.connect options.port 65536 is out of range 1-65535
ValueError ssh.connect: unknown option "prot"
ValueError ssh.connect: unknown option "maxOutputBytes"
ValueError SSHClient.sftpOpen mode must be "r", "w", or "a"
ValueError SSHClient.sftpOpen mode must be "r", "w", or "a"
done
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
