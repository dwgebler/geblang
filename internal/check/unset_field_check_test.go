package check_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/check"
)

const unsetFieldSource = `interface Shape {
    func area(): int;
}

enum Color { Red, Green }

class Leaf {
    int v = 1;
}

class Tree {
    Leaf leaf;
    Shape shape;
    Color color;
    ?Leaf maybe;
    Leaf preset = Leaf();
    int count;
    list<Leaf> leaves;
    static Leaf shared;
    func Tree() {}
}

class Planted {
    Leaf leaf;
    func Planted() {
        if (true) {
            this.leaf = Leaf();
        }
    }
}

class Base {
    Leaf root;
    func Base() { this.root = Leaf(); }
}

class Child extends Base {
    Leaf branch;
    func Child() {
        parent();
        this.branch = Leaf();
    }
}

class Inherits extends Base {
    Leaf extra;
}

class Record {
    Leaf leaf;
}

class Box<T> {
    T item;
}

func keep(any target): any { return target; }

@keep
class Decorated {
    Leaf leaf;
}
`

func unsetFieldWarnings(t *testing.T, lint bool) map[int]string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "unset.gb")
	_, diags := check.Source(file, unsetFieldSource, check.Options{Lint: lint, Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int]string{}
	for _, d := range diags {
		if d.Rule == "unset-field" {
			if d.Severity != check.SeverityWarning {
				t.Errorf("line %d: unset-field is %v, want a warning", d.Line, d.Severity)
			}
			got[d.Line] = d.Message
		}
	}
	return got
}

func TestCheckWarnsOnUnsetClassFields(t *testing.T) {
	got := unsetFieldWarnings(t, true)
	want := map[int]string{
		12: "Tree.leaf has no initialiser and no constructor assigns it",
		13: "Tree.shape has no initialiser",
		14: "Tree.color has no initialiser",
		46: "Inherits.extra has no initialiser",
	}
	for line, msg := range want {
		if !strings.Contains(got[line], msg) {
			t.Errorf("line %d: want %q, got %q", line, msg, got[line])
		}
	}
	if !strings.Contains(got[12], "declare it ?Leaf") {
		t.Errorf("warning should suggest the nullable type, got %q", got[12])
	}
	if len(got) != len(want) {
		t.Errorf("unexpected unset-field warnings: %v", got)
	}
}

func TestUnsetFieldWarningIsCheckOnly(t *testing.T) {
	if got := unsetFieldWarnings(t, false); len(got) != 0 {
		t.Fatalf("unset-field reported outside check: %v", got)
	}
}

func TestUnsetFieldWarningSkipsForeignParents(t *testing.T) {
	dir := t.TempDir()
	donor := "module unsetdonor;\n\nexport class Leaf {\n    int v = 1;\n}\n\nexport class Base {\n    Leaf root;\n    func Base() { this.root = Leaf(); }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "unsetdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	source := "import unsetdonor as donor;\n\nclass Child extends donor.Base {\n    donor.Leaf extra;\n}\n\nclass Own {\n    donor.Leaf leaf;\n    func Own() {}\n}\n\nlet c = Child();\nlet o = Own();\n"
	_, diags := check.Source(file, source, check.Options{Lint: true, Resolver: check.NewDefaultResolver(file), CrossModule: true})
	got := map[int]string{}
	for _, d := range diags {
		if d.Rule == "unset-field" {
			got[d.Line] = d.Message
		}
	}
	if _, flagged := got[4]; flagged {
		t.Errorf("field of a class with a foreign parent flagged: %q", got[4])
	}
	if !strings.Contains(got[8], "Own.leaf has no initialiser") {
		t.Errorf("imported class-typed field: want a warning, got %v", got)
	}
}
