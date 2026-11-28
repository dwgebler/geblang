package bytecode_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestParityIoAccessPredicates(t *testing.T) {
	dir := t.TempDir()
	readOnly := filepath.Join(dir, "ro.txt")
	if err := os.WriteFile(readOnly, []byte("x"), 0o444); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := strconv.FormatBool(os.Geteuid() == 0)
	source := `import io;
import pathlib;
let dir = ` + strconv.Quote(dir) + `;
let plain = ` + strconv.Quote(plain) + `;
let ro = ` + strconv.Quote(readOnly) + `;
io.println([io.isReadable(plain), io.isWritable(plain), io.isReadable(ro), io.isWritable(ro)]);
io.println([io.isReadable(dir), io.isWritable(dir), io.isReadable(dir + "/missing"), io.isWritable(dir + "/missing")]);
let p = pathlib.Path(ro);
io.println([p.isReadable(), p.isWritable(), p.isFile(), pathlib.Path(dir).isFile()]);
class Probe { func check(string target): bool { return io.isReadable(target) && pathlib.Path(target).isReadable(); } }
io.println(Probe().check(plain));
`
	want := "[true, true, true, " + root + "]\n[true, true, false, false]\n[true, " + root + ", true, false]\ntrue\n"
	stdlib, err := filepath.Abs("../../stdlib")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, stdlib, source)
	if ev != want || vm != want {
		t.Fatalf("io access parity:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
