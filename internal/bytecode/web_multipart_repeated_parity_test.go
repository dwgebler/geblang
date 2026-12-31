package bytecode_test

import "testing"

func TestParityWebMultipartRepeatedNames(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import web;

string body = "";
for (value in ["b", "a"]) {
    body = body + "--B\r\nContent-Disposition: form-data; name=\"tag\"\r\n\r\n" + value + "\r\n";
    body = body + "--B\r\nContent-Disposition: form-data; name=\"doc\"; filename=\"" + value + ".txt\"\r\n\r\n" + value + "\r\n";
}
let parsed = web.parseMultipart({"headers": {"Content-Type": "multipart/form-data; boundary=B"}, "body": body + "--B--\r\n"});
io.println("${parsed["fieldValues"]} ${parsed["fields"]}");
for (file in parsed["fileValues"]["doc"]) {
    io.println(file["filename"]);
}
io.println(parsed["files"]["doc"]["filename"]);
`)
	want := "{\"tag\": [\"b\", \"a\"]} {\"tag\": \"a\"}\nb.txt\na.txt\na.txt\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator: %q\nVM: %q\nwant: %q", ev, vm, want)
	}
}
