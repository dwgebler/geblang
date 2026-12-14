package bytecode_test

import "testing"

func TestParityMailAttachmentContentTypeMustBeAMediaType(t *testing.T) {
	// Arrange
	source := `import io;
import mailer;

func render(string contentType): string {
    let m = mailer.Message("hi").fromAddress("a@example.com").toAddress("b@example.com").withText("body")
        .attach(mailer.Attachment("a.txt", "data").withContentType(contentType));
    try {
        for (line in m.render().split("\r\n")) {
            if (line.startsWith("Content-Type: ") && line.contains("name=")) {
                return line;
            }
        }
        return "no attachment part";
    } catch (Error e) {
        return e.message;
    }
}
io.println(render("text/csv; charset=UTF-8"));
io.println(render("text/plain\r\nContent-Disposition: inline\r\n\r\nINJECTED"));
io.println(render("not a type"));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "Content-Type: text/csv; charset=UTF-8; name=\"a.txt\"\n" +
		"smtp.message attachment contentType \"text/plain\\r\\nContent-Disposition: inline\\r\\n\\r\\nINJECTED\" is not a valid media type\n" +
		"smtp.message attachment contentType \"not a type\" is not a valid media type\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
