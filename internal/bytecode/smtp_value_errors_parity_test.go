package bytecode_test

import "testing"

func TestParitySMTP_WrongTypedConfigAndMessageRaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import smtp;
let ok = {"from": "a@example.com", "to": "b@example.com", "text": "hi"};
let cfg = {"host": "127.0.0.1", "port": 9};
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println("ValueError " + e.message);
    } catch (Error e) {
        io.println("${typeof(e)} " + e.message);
    }
}
for (bad in [{"username": 1}, {"password": true}, {"from": ["x"]}, {"hello": null}, {"insecureSkipVerify": "yes"}]) {
    show(func(): any { return smtp.send({...cfg, ...bad}, ok); });
}
for (bad in [{"subject": 5}, {"text": null}, {"html": 1}, {"replyTo": 2}, {"from": 3}, {"to": 4}, {"cc": [1]},
        {"headers": "x"}, {"headers": {1: "v"}}, {"headers": {"X-A": 1}}, {"headers": {"X-A": [1]}}, {"headers": {"Bad Name": "v"}},
        {"attachments": "x"}, {"attachments": [1]}, {"attachments": [{"filename": 1, "content": "c"}]},
        {"attachments": [{"filename": "f", "content": 1}]}, {"attachments": [{"filename": "f", "content": "c", "inline": "no"}]},
        {"attachments": [{"filename": "f", "content": "c", "contentType": 1}]},
        {"attachments": [{"filename": "f", "content": "c", "contentType": "not a type"}]},
        {"attachments": [{"filename": "f", "content": "c", "contentId": 1}]}, {"attachments": [{"path": 1, "content": "c", "filename": "f"}]},
        {"to": "not an address"}]) {
    show(func(): any { return smtp.message({...ok, ...bad}); });
}
show(func(): any { return smtp.message("x"); });
show(func(): any { return smtp.send(cfg, {...ok, "bcc": [true]}); });
show(func(): any { return smtp.message({"to": "b@example.com"}); });
show(func(): any { return smtp.message({...ok, "attachments": [{"filename": "f"}]}); });
show(func(): any { return smtp.message({...ok, "attachments": [{"content": "c"}]}); });
show(func(): any { return smtp.send(cfg, {"to": "b@example.com", "text": "hi"}); });
`
	want := `ValueError smtp.send config.username must be a string
ValueError smtp.send config.password must be a string
ValueError smtp.send config.from must be a string
ValueError smtp.send config.hello must be a string
ValueError smtp.send config.insecureSkipVerify must be a bool
ValueError smtp.message message.subject must be a string
ValueError smtp.message message.text must be a string
ValueError smtp.message message.html must be a string
ValueError smtp.message message.replyTo must be a string
ValueError smtp.message message.from must be a string
ValueError smtp.message message.to must be string or list<string>
ValueError smtp.message message.cc entries must be strings
ValueError smtp.message message.headers must be dict
ValueError smtp.message message.headers keys must be strings
ValueError smtp.message message.headers values must be strings or list<string>
ValueError smtp.message message.headers list values must be strings
ValueError smtp.message invalid header name "Bad Name"
ValueError smtp.message message.attachments must be list<dict>
ValueError smtp.message message.attachments entries must be dict
ValueError smtp.message attachment.filename must be a string
ValueError smtp.message attachment.content must be bytes or string
ValueError smtp.message attachment.inline must be a bool
ValueError smtp.message attachment.contentType must be a string
ValueError smtp.message attachment contentType "not a type" is not a valid media type
ValueError smtp.message attachment.contentId must be a string
ValueError smtp.message attachment.path must be a string
ValueError smtp.message invalid to address "not an address": mail: no angle-addr
ValueError smtp.message message must be dict
ValueError smtp.send message.bcc entries must be strings
RuntimeError smtp.message message must include text, html, or attachments
RuntimeError smtp.message attachment requires path or content
RuntimeError smtp.message attachment.filename is required when content is used directly
RuntimeError smtp.send message.from or config.from is required
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
