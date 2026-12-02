package bytecode_test

import "testing"

func TestParityArchiveSafeNameRejectsWindowsUnsafeNames(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import archive;
let names = ["ok.txt", "a. /x", "b./x", "c ", "d:e", "CON", "logs/aux.txt", "com3.log", "LPT1", "com10", "console"];
list<dict<string, any>> entries = [];
for (string n in names) {
    entries.push({"name": n, "data": "x"});
}
for (dict<string, any> e in archive.tarRead(archive.tarWrite(entries))) {
    io.println("${e["name"]}=${e["safeName"]}");
}
`)
	want := "CON=false\nLPT1=false\na. /x=false\nb./x=false\nc =false\ncom10=true\ncom3.log=false\nconsole=true\nd:e=false\nlogs/aux.txt=false\nok.txt=true\n"
	if ev != want || vm != want {
		t.Fatalf("archive windows names:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
