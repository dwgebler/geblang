package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSectionsOfASplitChapterAreForwarded(t *testing.T) {
	pages := manualPages(t, map[string]string{
		"03-types.md":     "# Types\n\n## Casts\n\ntext\n",
		"03a-generics.md": "# Generics\n\n<!-- docsite:split-from 03-types.md -->\n\n## Bounds\n\n<a id=\"old-name\"></a>\n\n## Casts\n\ntext\n",
	})

	if err := recordSplits(pages); err != nil {
		t.Fatal(err)
	}

	moved := pages[0].Moved
	if moved["bounds"] != "generics.html#bounds" || moved["old-name"] != "generics.html#old-name" {
		t.Errorf("moved sections: %v", moved)
	}
	if _, wrong := moved["casts"]; wrong {
		t.Errorf("a section that stayed is forwarded: %v", moved)
	}
	if got := layout(pages, pages[0], nil, nil); !strings.Contains(got, `data-moved="types.moved.js"`) {
		t.Error("the page does not name its forwarding script")
	}
	dir := t.TempDir()
	if err := writeMovedScript(dir, pages[0]); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, "types.moved.js"))
	if err != nil || !strings.Contains(string(script), `"bounds":"generics.html#bounds"`) {
		t.Errorf("script %q, error %v", script, err)
	}
}

func TestSplitFromAnUnknownPageIsAnError(t *testing.T) {
	pages := manualPages(t, map[string]string{"03a-generics.md": "# Generics\n\n<!-- docsite:split-from 03-types.md -->\n"})

	if err := recordSplits(pages); err == nil {
		t.Fatal("expected an error")
	}
}

func TestAPIReferenceHasAPagePerModule(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "lib")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"a.gb": "module web.a;\nexport func run(): int { return 1; }\n",
		"b.gb": "module web.b;\nexport func run(): int { return 2; }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pages, err := loadAPIPages([]string{dir})
	if err != nil {
		t.Fatal(err)
	}

	if len(pages) != 3 || pages[2].Title != "API: web.b" || pages[2].Parent != pages[0].Output {
		t.Fatalf("pages: %#v", pages)
	}
	if !strings.Contains(pages[0].HTML, `/web-b.html"><code>web.b</code></a>`) {
		t.Errorf("index does not link the module: %s", pages[0].HTML)
	}
	if got := pages[0].Moved["function-run-1"]; got != pages[2].Output+"#function-run" {
		t.Errorf("old anchor of the second run goes to %q", got)
	}
}
