package bytecode_test

import "testing"

func TestParityDataReadersRejectBareIntsAndReadFileHandles(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import csv;
import yaml;
import xml;
import file;
import streams;

dict<string, string> contents = {"json": "[1, 2]", "csv": "a,b\n1,2\n", "yaml": "a: 1\n", "xml": "<a>1</a>"};
func open(string format, any src): any {
    if (format == "json") { return json.reader(src); }
    if (format == "csv") { return csv.reader(src); }
    if (format == "yaml") { return yaml.reader(src); }
    return xml.reader(src);
}
func attempt(string format, any src): string {
    try {
        let r = open(format, src);
        int events = 0;
        while (r.hasNext()) {
            r.next();
            events += 1;
        }
        r.close();
        return "read ${events}";
    } catch (Error e) {
        return e.message;
    }
}
for (format in ["json", "csv", "yaml", "xml"]) {
    string path = io.tempFile(format);
    io.writeText(path, contents[format]);
    io.FileHandle handle = io.open(path, "r");
    io.println("${format} io.open: ${attempt(format, handle)}");
    io.println("${format} int: ${attempt(format, 3)}");
    io.println("${format} cast int: ${attempt(format, "3" as int)}");
    io.println("${format} streams.open: ${attempt(format, streams.open(path))}");
    io.println("${format} file.open: ${attempt(format, file.open(path))}");
    io.close(handle);
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := ""
	events := map[string]string{"json": "read 4", "csv": "read 2", "yaml": "read 4", "xml": "read 3"}
	for _, format := range []string{"json", "csv", "yaml", "xml"} {
		rejected := format + ".reader source must be string, bytes, IOBuffer, or IOStream (got int)"
		read := events[format]
		want += format + " io.open: " + read + "\n" + format + " int: " + rejected + "\n" + format + " cast int: " + rejected + "\n" +
			format + " streams.open: " + read + "\n" + format + " file.open: " + read + "\n"
	}
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
