package bytecode_test

import (
	"fmt"
	"testing"
)

func TestParitySSH_ArgumentOfWrongTypeRaisesValueError(t *testing.T) {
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
let s = c.spawn("cat");
any n = 5;
any text = "x";
show(func(): any { return sshnative.connect(n); });
show(func(): any { return sshnative.exec(c.handle, n); });
show(func(): any { return sshnative.spawn(c.handle, n); });
show(func(): any { return sshnative.sessionKill(s.handle, n); });
show(func(): any { return sshnative.upload(c.handle, n, "/tmp/x"); });
show(func(): any { return sshnative.upload(c.handle, "/tmp/x", n); });
show(func(): any { return sshnative.download(c.handle, n, "/tmp/x"); });
show(func(): any { return sshnative.download(c.handle, "/tmp/x", n); });
show(func(): any { return sshnative.sftpList(c.handle, n); });
show(func(): any { return sshnative.sftpRemove(c.handle, n); });
show(func(): any { return sshnative.sftpMkdir(c.handle, n); });
show(func(): any { return sshnative.sftpOpen(c.handle, n); });
show(func(): any { return sshnative.forwardLocal(c.handle, text, "127.0.0.1:1"); });
show(func(): any { return sshnative.forwardLocal(c.handle, 0, n); });
show(func(): any { return sshnative.forwardRemote(c.handle, text, "127.0.0.1:1"); });
show(func(): any { return sshnative.forwardRemote(c.handle, 0, n); });
s.stdin.close();
c.close();
io.println("done");
`, srv.port())
	want := `ValueError ssh.connect target must be string
ValueError sshnative.exec command must be string
ValueError sshnative.spawn command must be string
ValueError sshnative.sessionKill signal must be string
ValueError sshnative.upload localPath must be string
ValueError sshnative.upload remotePath must be string
ValueError sshnative.download remotePath must be string
ValueError sshnative.download localPath must be string
ValueError sshnative.sftpList remotePath must be string
ValueError sshnative.sftpRemove remotePath must be string
ValueError sshnative.sftpMkdir remotePath must be string
ValueError sshnative.sftpOpen remotePath must be string
ValueError sshnative.forwardLocal localPort must be int
ValueError sshnative.forwardLocal remoteTarget must be string
ValueError sshnative.forwardRemote remotePort must be int
ValueError sshnative.forwardRemote localTarget must be string
done
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
