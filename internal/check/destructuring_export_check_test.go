package check

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/modules"
)

func TestCheckSeesExportedDestructuredNames(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "dn.gb", "module dn;\nexport const [a, b] = [1, 2];\nexport let {x} = {\"x\": 3};\nexport let p, q = [4, 5];\nlet [hidden, gone] = [6, 7];\n")
	main := `import io;
import dn;
import dn as m;
from dn import a, x, q as qq;
io.println("${dn.a} ${m.b} ${a} ${x} ${dn.p} ${qq}");
io.println(dn.hidden);
x = 1;
a = 2;
`
	opts := Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true, NativeSymbols: evaluator.NativeModuleSymbols()}
	_, diags := Source(filepath.Join(dir, "main.gb"), main, opts)
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, d.String())
		}
	}
	want := []string{
		`6:15: error[import]: dn has no exported member hidden`,
		`7:1: error[semantic]: cannot assign to imported name "x"`,
		`8:1: error[semantic]: cannot assign to imported name "a"`,
	}
	if len(got) != len(want) {
		t.Fatalf("errors = %v, want %v", got, want)
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			if strings.HasSuffix(g, "main.gb:"+w) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q in %v", w, got)
		}
	}
}
