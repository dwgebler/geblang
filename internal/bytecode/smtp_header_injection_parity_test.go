package bytecode_test

import "testing"

func TestParitySMTPMessagesRejectHeaderInjection(t *testing.T) {
	// Arrange
	source := `import io;
import smtp;

func attempt(dict<string, any> extra): string {
    dict<string, any> m = {"from": "app@example.com", "to": ["ops@example.com"], "subject": "s", "text": "hello", "headers": {"X-B": "2", "X-A": "1"}};
    for (k, v in extra) { m[k as string] = v; }
    try {
        string out = smtp.message(m) as string;
        list<string> names = [];
        for (line in out.split("\r\n\r\n")[0].split("\r\n")) {
            if (!line.startsWith("Date:")) { names.push(line.split(":")[0]); }
        }
        return names.join(",");
    } catch (Error e) {
        return e.message;
    }
}

io.println(attempt({"replyTo": "victim@example.com\r\nBcc: attacker@evil.example"}));
io.println(attempt({"headers": {"X-Tag\r\nBcc: attacker@evil.example": "v"}}));
io.println(attempt({"cc": ["ops@example.com (x\r\nBcc: attacker@evil.example)"]}));
io.println(attempt({"replyTo": "Jo <jo@example.com>"}));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "smtp.message invalid replyTo address \"victim@example.com\\r\\nBcc: attacker@evil.example\": contains a line break\n" +
		"smtp.message invalid header name \"X-Tag\\r\\nBcc: attacker@evil.example\"\n" +
		"smtp.message invalid cc address \"ops@example.com (x\\r\\nBcc: attacker@evil.example)\": contains a line break\n" +
		"Content-Transfer-Encoding,Content-Type,From,Mime-Version,Reply-To,Subject,To,X-A,X-B\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
