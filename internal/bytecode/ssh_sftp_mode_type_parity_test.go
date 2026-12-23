package bytecode_test

import (
	"fmt"
	"testing"
)

func TestParitySSH_SftpModeOfWrongTypeRaisesValueError(t *testing.T) {
	// Arrange
	srv := startSSHTestServer(t)
	defer srv.stop()
	source := fmt.Sprintf(`import io;
import ssh;
import sshnative;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (Error e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
let c = ssh.connect("alice@127.0.0.1", {"port": %s, "password": "secret", "insecureSkipHostKey": true, "timeoutMs": 5000});
any badOpen = 5;
any badMkdir = "0755";
show(func(): any { return sshnative.sftpOpen(c.handle, "/tmp/x", badOpen); });
show(func(): any { return sshnative.sftpMkdir(c.handle, "/tmp/x", badMkdir); });
c.close();
io.println("done");
`, srv.port())
	want := `ValueError sshnative.sftpOpen mode must be string
ValueError sshnative.sftpMkdir mode must be int
done
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
