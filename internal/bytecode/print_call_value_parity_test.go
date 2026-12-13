package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const printCallValueProgram = `import io;
import io as out;

func returnsPrint(string x) {
    return io.println(x);
}

func pick(bool c, string a, string b): void {
    c ? io.println(a) : io.println(b);
    io.println("after");
}

func label(int n): string {
    match (n) { case 1 => io.println("one"); default => io.print("other\n"); }
    return "m${n}";
}

func spread(list<string> xs): int {
    for (string x in xs) { io.println(...[x]); }
    return xs.length();
}

let line = (string x) => io.println(x);
let part = (string x) => io.print(x);
let raw = (string x) => out.stdoutWrite(x);
for (int i in range(1, 2)) {
    line("line ${i}");
    part("part ${i}\n");
    raw("raw ${i}\n");
}
io.println(returnsPrint("first"));
io.println(returnsPrint("second"));
pick(true, "t", "f");
pick(false, "t", "f");
io.println(label(1));
io.println(label(2));
io.println(spread(["x", "y"]));
io.println([io.println("in list")]);
io.println(io.println("nested"));
`

const printCallValueOutput = "line 1\npart 1\nraw 1\nline 2\npart 2\nraw 2\nfirst\nnull\nsecond\nnull\nt\nafter\nf\nafter\none\nm1\nother\nm2\nx\ny\n2\nin list\n[null]\nnested\nnull\n"

func TestPrintCallsYieldNullAsValuesParity(t *testing.T) {
	// Arrange
	source := printCallValueProgram

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, t.TempDir(), source)

	// Assert
	if evOut != printCallValueOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, printCallValueOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}

func TestImportedPrintArrowsRunRepeatedlyParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := "module printlib;\nimport io;\nexport let say = (string x) => io.println(x);\nexport func echo(string x) { return io.print(x); }\n"
	if err := os.WriteFile(filepath.Join(dir, "printlib.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport printlib;\nfor (int i in range(1, 3)) { printlib.say(\"say ${i}\"); }\nio.println(printlib.echo(\"echo\\n\"));\nio.println(printlib.echo(\"again\\n\"));\n"
	want := "say 1\nsay 2\nsay 3\necho\nnull\nagain\nnull\n"

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evOut != want {
		t.Fatalf("evaluator output = %q, want %q", evOut, want)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
