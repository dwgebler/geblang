package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const reflectOrderNames = `["Thing", "Zed", "Alpha", "Deep", "Beta", "Sub"]`

var reflectOrderModules = map[string]string{
	"deep.gb": "module deep;\nexport class Thing {}\nexport class Deep {}\n",
	"other.gb": `module other;
import deep;
import reflect;
export class Thing {}
export class Zed extends deep.Thing {}
export func names(): list<string> {
    list<string> out = [];
    for (cls in reflect.classes()) {
        string n = reflect.className(cls) as string;
        if (` + reflectOrderNames + `.contains(n)) {
            out.push(n);
        }
    }
    return out;
}
`,
	"second.gb": "module second;\nexport class Beta {}\n",
}

const reflectOrderSource = `import io;
import reflect;
import other;
import second;
class Thing {}
class Alpha {}
class Sub extends other.Thing {}
list<string> names = [];
for (cls in reflect.classes()) {
    string n = reflect.className(cls) as string;
    if (` + reflectOrderNames + `.contains(n)) {
        names.push(n);
    }
}
io.println("${names}");
io.println("${other.names()}");
io.println("${second.Beta()}");
`

func TestParityReflectClassesKeepsSameNamedClassesInImportOrder(t *testing.T) {
	dir := t.TempDir()
	for name, body := range reflectOrderModules {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ev, vm := parityOutputsModulesDir(t, dir, reflectOrderSource)
	order := `["Thing", "Alpha", "Sub", "Thing", "Zed", "Thing", "Deep", "Beta"]`
	want := order + "\n" + order + "\n<Beta>\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
