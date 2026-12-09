package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStringEscapes_DecodeIdenticallyOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
int x = 7;
io.println(["\0", "\a", "\b", "\f", "\v", "\e", "\'", "\$", "\n", "\t", "\r", "\\", "\""].map(func(string s): int { return s.codePointAt(0); }));
io.println("a \${x} b");
io.println("lit \${x} and ${x}");
io.println("""tri \${x} ${x}""");
io.println("${"\e".length()}|${"\$"}|\u{41}");
io.println("nul[\0]".length());
`)

	want := "[0, 7, 8, 12, 11, 27, 39, 36, 10, 9, 13, 92, 34]\na ${x} b\nlit ${x} and 7\ntri ${x} 7\n1|$|A\n6\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestStringEscapes_DecodeIdenticallyAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := "module se_donor;\nexport const string ESC = \"\\e\";\nexport const string NUL = \"\\0\";\nexport func price(int n): string { return \"\\$${n}\"; }\n"
	if err := os.WriteFile(filepath.Join(dir, "se_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import se_donor;
io.println(se_donor.ESC.codePointAt(0));
io.println(se_donor.NUL.codePointAt(0));
io.println(se_donor.price(42));
`)

	want := "27\n0\n$42\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
