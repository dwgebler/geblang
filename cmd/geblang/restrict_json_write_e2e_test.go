package main

import (
	"os"
	"path/filepath"
	"testing"
)

const restrictJSONWriteProgram = `module app;
import io;
import json;
import streams;

class Sink {
    string got = "";
    func __writeBytes(bytes data): int { this.got += data as string; return data.length(); }
}
class Plain { int handle = 1; }

func show(string label, callable body): void {
    try { io.println("${label}: ${body()}"); } catch (Error e) { io.println("${label}: ${e.message}"); }
}

export func main(): void {
    show("stdout", func(): any { return json.write({"a": 1}, io.stdout()); });
    show("stderr", func(): any { return json.write({"a": 1}, io.stderr()); });
    show("memory", func(): any { let m = io.memory(); json.write([1, 2], m); return io.toString(m); });
    show("capture", func(): any { let c = io.captureStdout(); json.write([3], c); let text = io.toString(c); io.close(c); return text; });
    show("own class", func(): any { let sink = Sink(); json.write([4], sink); return sink.got; });
    show("streams stdout", func(): any { return json.write([5], streams.stdout()); });
    show("streams memory", func(): any { let m = streams.memory(); json.write([6], m); return m.toString(); });
    show("streams copy", func(): any { let m = streams.memory(); streams.copy(io.memory("abc"), m); return m.toString(); });

    show("path", func(): any { return json.write([1], "made.txt"); });
    show("bytes path", func(): any { return json.write([1], ("made.txt" as bytes) as any); });
    show("streams path", func(): any { return json.write([1], streams.IOStream("made.txt")); });
    show("number", func(): any { return json.write([1], 1 as any); });
    show("dict", func(): any { return json.write([1], {"kind": "FileHandle", "id": 1, "handle": 1} as any); });
    show("plain object", func(): any { return json.write([1], Plain()); });
    show("closed", func(): any { let m = io.memory(); io.close(m); try { json.write([1], m); } catch (Error e) { return "refused"; } return "written"; });
    show("path to io", func(): any { return io.writeBytes("made.txt", "x" as bytes); });
}
`

const restrictJSONWriteWant = `{"a":1}stdout: 7
{"a":1}stderr: 7
memory: [1,2]
capture: [3]
own class: [4]
[5]streams stdout: 3
streams memory: [6]
streams copy: abc
path: json.write requires an open writable stream, not a path
bytes path: json.write expects io.FileHandle, got bytes
streams path: io.writeBytes is not available in restricted mode (pure)
number: json.write expects io.FileHandle, got int
dict: json.write expects io.FileHandle, got dict
plain object: json.write: stream has no write protocol
closed: refused
path to io: io.writeBytes is not available in restricted mode (pure)
`

func TestRestrictedJSONWrite_WritesOnlyToStreamsTheProgramHolds(t *testing.T) {
	// Arrange
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{"geblang.yaml": "name: app\n", "app.gb": restrictJSONWriteProgram})
	built := filepath.Join(dir, "app.bin")
	if msg, code := runCLI(t, dir, nil, "build", "--entry", "app", "--out", built, "--restrict", "pure", "."); code != 0 {
		t.Fatalf("build: %s", msg)
	}

	// Act
	vm, _ := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "app.gb")
	eval, _ := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "app.gb")
	binary, _ := runBinary(t, built, dir, nil)

	// Assert
	for name, got := range map[string]string{"VM": vm, "evaluator": eval, "built binary": binary} {
		if got != restrictJSONWriteWant {
			t.Fatalf("%s: %s", name, firstDifference(got, restrictJSONWriteWant))
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); !os.IsNotExist(err) {
		t.Fatalf("json.write made a file: %v", err)
	}
}
