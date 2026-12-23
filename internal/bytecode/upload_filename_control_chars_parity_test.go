package bytecode_test

import "testing"

func TestParityDecodedFileNames_LoseControlAndBidiCharacters(t *testing.T) {
	// Arrange
	source := `import io;
import web;
import json;
import mailparse;
for (string encoded in ["=?UTF-8?Q?a=0D=0Ab.txt?=", "=?UTF-8?Q?a=09b=7F=C2=85.txt?=", "=?UTF-8?Q?=E2=80=AEtxt.exe?=", "=?UTF-8?Q?=E2=81=A6a=E2=81=A9.txt?=", "=?UTF-8?Q?.=0A.?="]) {
    let request = {
        "headers": {"Content-Type": "multipart/form-data; boundary=XX"},
        "body": "--XX\r\nContent-Disposition: form-data; name=\"f\"; filename=\"" + encoded + "\"\r\nContent-Type: text/plain\r\n\r\nhi\r\n--XX--\r\n",
    };
    string raw = "From: a@example.com\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"m\"\r\n\r\n--m\r\nContent-Type: text/plain\r\n\r\nhi\r\n--m\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=\"" + encoded + "\"\r\n\r\nx\r\n--m--\r\n";
    io.println("${json.stringify(web.parseMultipart(request)["files"]["f"]["filename"])} ${json.stringify(mailparse.parse(raw).attachments()[0].filename)}");
}
`
	want := "\"ab.txt\" \"ab.txt\"\n\"ab.txt\" \"ab.txt\"\n\"txt.exe\" \"txt.exe\"\n\"a.txt\" \"a.txt\"\n\"\" \"\"\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
