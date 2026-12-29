package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManual(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func groupedManual(t *testing.T, files map[string]string) ([]page, error) {
	t.Helper()
	pages, err := loadPages(writeManual(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return groupPages(pages)
}

func outputs(pages []page) string {
	var names []string
	for _, p := range pages {
		names = append(names, p.Output)
	}
	return strings.Join(names, " ")
}

var groupedFiles = map[string]string{
	"00-index.md":         "# Manual\n\nSee [types](02-types.md).\n\n## Chapters\n\n<!-- docsite:nav-groups -->\n\n### Tools\n\n- [Testing](03-testing.md): tests, and [types](02-types.md) too.\n\n### Language\n\n| Chapter | Covers |\n|---|---|\n| [Types](02-types.md) | x |\n| [Start](01-start.md) | x |\n\n## Status\n\n- [Start](01-start.md)\n",
	"01-start.md":         "# Start\n",
	"02-types.md":         "# Types\n",
	"03-testing.md":       "# Testing\n",
	"guides/00-index.md":  "# Guides\n",
	"guides/01-python.md": "# For Python\n",
	"lib/00-index.md":     "# Library\n\n<!-- docsite:nav-groups -->\n\n### Data\n\n- [Database](data/01-db.md#connect): x\n- [Testing](../03-testing.md): x\n",
	"lib/data/01-db.md":   "# Database\n",
}

func TestSidebarFollowsTheGroupsOnTheIndexPages(t *testing.T) {
	pages, err := groupedManual(t, groupedFiles)
	if err != nil {
		t.Fatal(err)
	}
	want := "index.html testing.html types.html start.html guides/index.html guides/python.html lib/index.html lib/data/db.html"
	if got := outputs(pages); got != want {
		t.Fatalf("reading order\n got %s\nwant %s", got, want)
	}
	var types page
	for _, p := range pages {
		if p.Output == "types.html" {
			types = p
		}
	}
	nav := navHTML(pages, types)
	for _, want := range []string{
		`<a class="list-group-item list-group-item-action" href="index.html">Manual</a><details class="nav-group"><summary>Tools</summary>`,
		`<details class="nav-group" open><summary>Language</summary>`,
		`list-group-item-action active" href="types.html"`,
		`<summary>Guides</summary><a class="list-group-item list-group-item-action nav-depth-1" href="guides/index.html">`,
		`<summary>Data</summary><a class="list-group-item list-group-item-action nav-depth-2" href="lib/data/db.html">Database</a></details>`,
	} {
		if !strings.Contains(nav, want) {
			t.Errorf("sidebar lacks %q in %s", want, nav)
		}
	}
	if strings.Count(nav, " open>") != 1 {
		t.Errorf("only the current page's group should be open: %s", nav)
	}
}

func TestAChapterOutsideEveryGroupFailsTheBuild(t *testing.T) {
	files := map[string]string{"04-lost.md": "# Lost\n"}
	for name, content := range groupedFiles {
		files[name] = content
	}
	if _, err := groupedManual(t, files); err == nil || !strings.Contains(err.Error(), "04-lost.md is in no nav group") {
		t.Fatalf("want an error naming the chapter, got %v", err)
	}
}

func TestAGroupLinkToAMissingChapterFailsTheBuild(t *testing.T) {
	_, err := groupedManual(t, map[string]string{
		"00-index.md": "# Manual\n\n<!-- docsite:nav-groups -->\n\n### Tools\n\n- [Gone](09-gone.md): x\n",
	})
	if err == nil || !strings.Contains(err.Error(), "09-gone.md, which is not a page") {
		t.Fatalf("want an error naming the link, got %v", err)
	}
}

func TestAnIndexWithoutGroupsKeepsAFlatSidebar(t *testing.T) {
	pages, err := groupedManual(t, map[string]string{"00-index.md": "# Manual\n", "01-start.md": "# Start\n"})
	if err != nil {
		t.Fatal(err)
	}
	if nav := navHTML(pages, pages[1]); strings.Contains(nav, "<details") || outputs(pages) != "index.html start.html" {
		t.Fatalf("ungrouped manual changed: %s", nav)
	}
}
