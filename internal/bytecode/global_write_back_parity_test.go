package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const globalWriteDonor = `module gwdonor;
export string label = "a";
export string echoed = "e";
export int count = 0;
export int solo = 10;
export int stepped = 100;
export int other = 5;
export float ratio = 1.0f;
export decimal money = 1.0;
export ?string maybe = null;
export list<int> items = [0];
export func appendLiteral(): void { label += "b"; }
export func appendLiteralValue(): string { return echoed += "f"; }
export func postInc(): void { solo++; }
export func preDec(): void { --solo; }
export func compound(): void { count += 3; count -= 1; }
export func operands(): void { let n = 2; stepped += n; stepped += other; stepped = stepped + 1; }
export func numeric(): void { ratio += 0.5f; money += 0.25; }
export func coalesce(): void { maybe ??= "set"; }
export func indexWrite(): void { items[0] += 1; }
export func snapshot(): string { return "${label} ${echoed} ${count} ${solo} ${stepped} ${ratio} ${money} ${maybe} ${items}"; }
`

func TestModuleGlobalWritesPersistAcrossCallsOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gwdonor.gb"), []byte(globalWriteDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import gwdonor as d;
for (i in 0..2) {
    d.appendLiteral();
    d.appendLiteralValue();
    d.postInc();
    d.postInc();
    d.preDec();
    d.compound();
    d.operands();
    d.numeric();
    d.coalesce();
    d.indexWrite();
    io.println(d.snapshot());
    io.println("${d.label} ${d.echoed} ${d.solo} ${d.count}");
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "ab ef 2 11 108 1.5 1.25 set [1]\nab ef 11 2\nabb eff 4 12 116 2 1.5 set [2]\nabb eff 12 4\nabbb efff 6 13 124 2.5 1.75 set [3]\nabbb efff 13 6\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestEntryGlobalWritesFromFunctionsOnBothBackends(t *testing.T) {
	source := `import io;
string label = "a";
int solo = 0;
func appendLiteral(): void { label += "b"; }
func appendLiteralValue(): string { return label += "c"; }
func postInc(): void { solo++; }
func preDec(): void { --solo; }
class W { func write(): void { label += "m"; solo++; } }
appendLiteral();
appendLiteral();
io.println(appendLiteralValue());
postInc();
postInc();
preDec();
W().write();
io.println("${label} ${solo}");
`
	ev, vm := parityOutputs(t, source)
	if ev != vm || strings.TrimSpace(ev) != "abbc\nabbcm 2" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
