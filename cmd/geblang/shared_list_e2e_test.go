package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const sharedListGrowthScript = `import async;
import io;

class Box { list<string> items = []; }
let box = Box();
list<any> tasks = [];
for (t in 0..<8) {
    int id = t;
    tasks.push(async.run(func(): void {
        for (round in 0..<100) {
            for (i in 0..<3000) {
                box.items.push("v${id}-${i}");
            }
            box.items = [];
        }
    }));
}
int reads = 0;
for (r in 0..<1000000) {
    let items = box.items;
    int n = items.length();
    if (n > 0) {
        let v = items.get(n - 1);
        if (v != null && v.length() > 0) {
            reads += 1;
        }
    }
}
for (task in tasks) {
    async.await(task);
}
io.println(reads >= 0);
`

func TestSharedList_ReadsWhileTasksGrowIt_DoNotCrash(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	path := filepath.Join(t.TempDir(), "growth.gb")
	if err := os.WriteFile(path, []byte(sharedListGrowthScript), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		// Arrange
		cmd := exec.Command(bin, append(flags, path)...)

		// Act
		out, err := cmd.CombinedOutput()

		// Assert
		if err != nil || string(out) != "true\n" {
			t.Fatalf("%v: err %v, output %q, want \"true\\n\"", flags, err, out)
		}
	}
}
