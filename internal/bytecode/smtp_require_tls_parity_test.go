package bytecode_test

import "testing"

func TestParitySMTPRequireTLSOption(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import smtp;
import mailer;
try {
    smtp.send({"host": "127.0.0.1", "port": 1, "requireTLS": 1}, {"from": "a@example.com", "to": "b@example.com", "subject": "s", "text": "t"});
} catch (Error e) { io.println(e.message); }
let transport = mailer.smtpTransport("mail.example.com", 587, "u", "p");
io.println([transport.toDict()["requireTLS"], transport.withRequireTLS(false).toDict()["requireTLS"]]);
`)
	want := "smtp.send config.requireTLS must be bool\n[true, false]\n"
	if ev != want || vm != want {
		t.Fatalf("smtp requireTLS:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
