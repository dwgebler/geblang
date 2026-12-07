package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeExportSiteDonors(t *testing.T, dir string) {
	t.Helper()
	donors := map[string]string{
		"esa.gb": `module esa;
export let limit = 3;
export let live = 0;
export const NAME = "a";
export let tags = [1];
export func bump(): void { live = live + 1; }
export func grow(): void { tags.push(tags.length() + 1); }
export class Thing {
    static int made = 0;
    func Thing() { Thing.made = Thing.made + 1; }
}
export enum Color { Red, Green }
init {
    live = 10;
}
`,
		"esb.gb": `module esb;
export let limit = 7;
export let live = 100;
export const NAME = "b";
`,
		"esc.gb": `module esc;
import esa as inner;
export func both(): string {
    return "${inner.limit} ${inner.live}";
}
`,
	}
	for name, source := range donors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestParityModuleExportSiteReadsStayLive(t *testing.T) {
	dir := t.TempDir()
	writeExportSiteDonors(t, dir)
	source := `import io;
import esa;
import esa as again;
import esb;
import esc;
from esa import live, limit;

int total = 0;
for (int i = 0; i < 4; i++) {
    total = total + esa.limit;
    esa.bump();
    io.println("${esa.live} ${again.live} ${live} ${limit} ${esc.both()}");
}
io.println(total);
for (int i = 0; i < 2; i++) {
    io.println("${esb.limit} ${esb.live} ${esb.NAME} ${again.NAME} ${esa.NAME}");
}
`
	want := "11 11 11 3 3 11\n12 12 12 3 3 12\n13 13 13 3 3 13\n14 14 14 3 3 14\n12\n7 100 b a a\n7 100 b a a\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityModuleExportSiteReadsSharedValuesAndTypes(t *testing.T) {
	dir := t.TempDir()
	writeExportSiteDonors(t, dir)
	source := `import io;
import esa;

for (int i = 0; i < 2; i++) {
    esa.grow();
    io.println(esa.tags);
    let t = esa.Thing();
    io.println(esa.Thing.made);
    io.println(esa.Color.Green);
}
`
	want := "[1, 2]\n1\nColor.Green\n[1, 2, 3]\n2\nColor.Green\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityModuleExportSiteReadsInGeneratorsAndLateImports(t *testing.T) {
	dir := t.TempDir()
	writeExportSiteDonors(t, dir)
	source := `import io;
import esa;

func gen(): generator<int> {
    for (int i = 0; i < 3; i++) {
        yield esa.live;
    }
}

func late(): string {
    import esa as lateAlias;
    return "${lateAlias.live} ${lateAlias.limit}";
}

for (int v in gen()) {
    esa.bump();
    io.println(v);
}
for (int i = 0; i < 2; i++) {
    io.println(late());
    esa.bump();
}
`
	want := "10\n11\n12\n13 3\n14 3\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
