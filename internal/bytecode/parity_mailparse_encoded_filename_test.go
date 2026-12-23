package bytecode_test

import "testing"

func TestParityMailparse_EncodedFilenamesAreDecodedBeforeTheBaseName(t *testing.T) {
	// Arrange
	source := `import io;
import mailparse;
func attachment(string partHeaders): string {
    string raw = "From: a@example.com\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"m\"\r\n\r\n--m\r\nContent-Type: text/plain\r\n\r\nhi\r\n--m\r\n" + partHeaders + "\r\n\r\nx\r\n--m--\r\n";
    return mailparse.parse(raw).attachments()[0].filename;
}
string octet = "Content-Type: application/octet-stream\r\nContent-Disposition: attachment; ";
io.println("[" + attachment(octet + "filename=\"=?UTF-8?Q?..=2F..=2Fx?=\"") + "]");
io.println("[" + attachment(octet + "filename=\"=?UTF-8?B?w6l0w6kucGRm?=\"") + "]");
io.println("[" + attachment(octet + "filename*=UTF-8''..%2F..%2Fy") + "]");
io.println("[" + attachment("Content-Type: application/pdf; name=\"=?UTF-8?Q?..=2Fw?=\"") + "]");
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	want := "[x]\n[\u00e9t\u00e9.pdf]\n[y]\n[w]\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm   %q\nwant %q", eval, vm, want)
	}
}
