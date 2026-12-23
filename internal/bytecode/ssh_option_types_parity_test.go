package bytecode_test

import "testing"

func TestParitySSH_WrongTypedConnectOptionsRaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import ssh;
func show(dict<string, any> opts): void {
    try {
        ssh.connect("u@127.0.0.1", opts);
        io.println("accepted");
    } catch (Error e) {
        io.println("${typeof(e)} ${e.message}");
    }
}
show({"port": "22", "password": "p", "insecureSkipHostKey": true});
show({"port": 22.5, "password": "p", "insecureSkipHostKey": true});
show({"port": 9, "password": 1, "insecureSkipHostKey": true});
show({"port": 9, "privateKey": 1, "insecureSkipHostKey": true});
show({"port": 9, "privateKey": "k", "passphrase": 1, "insecureSkipHostKey": true});
show({"port": 9, "privateKeyFile": 1, "insecureSkipHostKey": true});
show({"port": 9, "agent": "yes", "insecureSkipHostKey": true});
show({"port": 9, "password": "p", "insecureSkipHostKey": "yes"});
show({"port": 9, "password": "p", "knownHostsFile": 1});
`
	want := `ValueError ssh.connect options.port must be int
ValueError ssh.connect options.port must be int
ValueError ssh: options.password must be string
ValueError ssh: options.privateKey must be string
ValueError ssh: options.passphrase must be string
ValueError ssh: options.privateKeyFile must be string
ValueError ssh: options.agent must be bool
ValueError ssh: options.insecureSkipHostKey must be bool
ValueError ssh: options.knownHostsFile must be string
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
