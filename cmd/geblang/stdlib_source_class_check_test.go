package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func stdlibSourceClassFiles() map[string]string {
	return map[string]string{
		"donor.gb": "module donor;\nimport cli.widgets as widgets;\nexport class DonorBar extends widgets.ProgressBar {\n    func DonorBar(int total) {\n        parent(total);\n    }\n}\n",
		"main.gb": `import io;
import sockets;
import strings;
import donor;

func port(sockets.Listener l): string {
    return l.localAddr.split(":")[1];
}

func render(strings.StringBuilder b): string {
    let f = b.build;
    io.println(f());
    return b.toText();
}

func step(donor.DonorBar bar): void {
    bar.advance();
    bar.nosuch();
}

class LocalBar extends donor.DonorBar {
    func LocalBar() {
        parent(2);
    }
}

LocalBar().finish();
LocalBar().missing();
io.println(port(sockets.serve("127.0.0.1", 0, func(sockets.Socket s): void {})));
`,
	}
}

func TestCheck_StdlibSourceClasses_FlagUnknownMembersAndMethodValues(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	writeCheckFiles(t, dir, stdlibSourceClassFiles())

	// Act
	errs := checkErrors(t, filepath.Join(dir, "main.gb"))

	// Assert
	want := []struct {
		line    int
		message string
	}{
		{7, "l.localAddr is a method value (func), which has no method split; call it first: l.localAddr()"},
		{13, "strings.StringBuilder has no method toText"},
		{18, "donor.DonorBar has no method nosuch"},
		{28, "LocalBar has no method missing"},
	}
	if len(errs) != len(want) {
		t.Fatalf("got %d errors, want %d: %+v", len(errs), len(want), errs)
	}
	for _, w := range want {
		found := false
		for _, d := range errs {
			if d.Line == w.line && strings.Contains(d.Message, w.message) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing line %d %q in %+v", w.line, w.message, errs)
		}
	}
}

func TestRun_StdlibSourceClassMethodValue_RejectedOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{"app.gb": "import io;\nimport sockets;\nfunc port(sockets.Listener l): string {\n    return l.localAddr.split(\":\")[1];\n}\nio.println(\"started\");\nio.println(port(sockets.serve(\"127.0.0.1\", 0, func(sockets.Socket s): void {})));\n"})
	want := "l.localAddr is a method value (func), which has no method split"

	for _, args := range [][]string{{"--disable-vm", "app.gb"}, {"app.gb"}, {"app.gb"}} {
		// Act
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		// Assert
		if err == nil || !strings.Contains(string(out), want) || strings.Contains(string(out), "started") {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}
