package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityTestRootHelpersResolveFromTests(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: tally\nversion: 0.1.0\nsource: src\n",
		"src/shapes.gb": `module tally.shapes;

export class Shape {
    string name;

    func Shape(string name) {
        this.name = name;
    }

    func describe(): string {
        return this.name + " with area " + (this.area() as string);
    }

    func area(): int {
        return 0;
    }
}
`,
		"tests/support/shapes.gb": `module tally.tests.support.shapes;
import tally.shapes as shapes;

export class Square extends shapes.Shape {
    int side;

    func Square(int side) {
        parent("square");
        this.side = side;
    }

    func area(): int {
        return this.side * this.side;
    }
}

export func sample(): Square {
    return Square(3);
}
`,
	}
	for rel, body := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ev, vm := parityOutputsModulesDir(t, filepath.Join(root, "tests"), `import io;
import tally.shapes as shapes;
import tally.tests.support.shapes as fixtures;

let square = fixtures.sample();
io.println(square.describe());
io.println(square instanceof shapes.Shape);
`)

	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if want := "square with area 9\ntrue\n"; ev != want {
		t.Fatalf("got %q, want %q", ev, want)
	}
}
