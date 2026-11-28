package bytecode_test

import "testing"

func TestParityArchiveEntriesReportSafeName(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import archive;
let entries = archive.zipRead(archive.zipWrite([{"name": "a/b.txt", "data": "x"}, {"name": "../up.txt", "data": "y"}]));
for (dict<string, any> e in entries) { io.println("${e["name"]} ${e["safeName"]}"); }
`)
	want := "a/b.txt true\n../up.txt false\n"
	if ev != want || vm != want {
		t.Fatalf("archive safeName:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
