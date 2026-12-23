package bytecode_test

import "testing"

func TestParityWebParseMultipart_DecodesEncodedWordFilenames(t *testing.T) {
	// Arrange
	source := `import io;
import web;
func upload(string disposition): dict<string, any> {
    return {"headers": {"Content-Type": "multipart/form-data; boundary=XX"},
        "body": "--XX\r\nContent-Disposition: form-data; name=\"f\"; " + disposition + "\r\n\r\nhi\r\n--XX\r\nContent-Disposition: form-data; name=\"t\"\r\n\r\nv\r\n--XX--\r\n"};
}
for (d in ["filename=\"=?UTF-8?Q?caf=C3=A9.txt?=\"", "filename=\"=?ISO-8859-1?Q?na=EFve.txt?=\"", "filename=\"=?UTF-8?B?Li4vLi4vZXRjL3Bhc3N3ZA==?=\"", "filename=\"plain.txt\"", "filename=\"=?x-unknown?Q?a?=\""]) {
    try {
        let form = web.parseMultipart(upload(d));
        io.println("${form["files"]["f"]["filename"]} ${form["fields"]["t"]}");
    } catch (Error e) {
        io.println(e.message);
    }
}
`
	want := "caf\u00e9.txt v\nna\u00efve.txt v\npasswd v\nplain.txt v\n" +
		"web.parseMultipart part \"f\" filename: unsupported charset: \"x-unknown\"\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm   %q\nwant %q", eval, vm, want)
	}
}
