package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const xmlDictE2EDonor = `module shelf;
import xml;

export class Book {
    string title = "";
    int pages = 0;
}

export class Shelf {
    dict<string, Book> books = {};
}

export func parse(string text, any target): any {
    return xml.parseAs(text, target);
}
`

const xmlDictE2EBody = `
enum Tag { Old, New }

class Library extends shelf.Shelf {
    dict<string, int> counts = {};
    dict<string, Tag> tags = {};
    dict<string, list<int>> ids = {};
    list<int> one = [];
}
`

const xmlDictE2ERun = `    let book = shelf.Book();
    book.pages = 12;
    let lib = Library();
    lib.books = {"b": book};
    lib.counts = {"x": 2};
    lib.tags = {"t": Tag.New};
    lib.ids = {"i": [4]};
    lib.one = [9];
    let text = xml.stringify(lib);
    let back = shelf.parse(text, Library);
    io.println("${back.books["b"] instanceof shelf.Book} ${back.books["b"].pages} ${back.counts} ${back.tags} ${back.ids} ${back.one}");
    let empty = xml.parseAs(xml.stringify(Library()), Library);
    io.println("${empty.books} ${empty.counts} ${xml.stringify(back) == text}");
`

const xmlDictE2EWant = "true 12 {\"x\": 2} {\"t\": Tag.New} {\"i\": [4]} [9]\n{} {} true"

func writeXMLDictFile(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestXMLDictFieldsCachedRun covers a fresh and a .gbc-cached run of an entry script.
func TestXMLDictFieldsCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "shelf.gb", xmlDictE2EDonor)
	writeXMLDictFile(t, dir, "main.gb", "import io;\nimport xml;\nimport shelf;\n"+xmlDictE2EBody+
		"func main(): void {\n"+xmlDictE2ERun+"}\nmain();\n")
	for run := 1; run <= 2; run++ {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %d: %v\n%s", run, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != xmlDictE2EWant {
			t.Fatalf("run %d output = %q, want %q", run, got, xmlDictE2EWant)
		}
	}
}

// TestXMLDictFieldsBuiltBinary covers a geblang build binary.
func TestXMLDictFieldsBuiltBinary(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeXMLDictFile(t, dir, "geblang.yaml", "name: app\nversion: 0.0.0\n")
	writeXMLDictFile(t, dir, "shelf.gb", xmlDictE2EDonor)
	writeXMLDictFile(t, dir, "app.gb", "module app;\nimport io;\nimport xml;\nimport shelf;\n"+xmlDictE2EBody+
		"export func main(): int {\n"+xmlDictE2ERun+"    return 0;\n}\n")
	out := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = dir
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	combined, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("run built binary: %v\n%s", err, combined)
	}
	if got := strings.TrimSpace(string(combined)); got != xmlDictE2EWant {
		t.Errorf("built binary output = %q, want %q", got, xmlDictE2EWant)
	}
}
