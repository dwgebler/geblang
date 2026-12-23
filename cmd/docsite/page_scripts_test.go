package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var scriptTagPattern = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

func inlineExecutableScripts(page string) []string {
	var found []string
	for _, m := range scriptTagPattern.FindAllStringSubmatch(page, -1) {
		if strings.Contains(m[1], `type="application/ld+json"`) {
			continue
		}
		if strings.Contains(m[1], "src=") && strings.TrimSpace(m[2]) == "" {
			continue
		}
		found = append(found, m[0])
	}
	return found
}

func TestInlineExecutableScriptsSkipsOnlyDataAndExternalScripts(t *testing.T) {
	page := `<script type="application/ld+json">{}</script><script src="a.js" defer></script><script>run()</script><script src="b.js">run()</script>`

	got := inlineExecutableScripts(page)

	if len(got) != 2 {
		t.Fatalf("want the two scripts with inline code, got %q", got)
	}
}

func TestGeneratedPagesHaveNoInlineExecutableScript(t *testing.T) {
	withSiteChrome(t, `<header class="site-bar"></header>`, "<footer></footer>", "/site-chrome.css", "https://example.com/", "Home")
	pages := []page{
		{Output: "index.html", Title: "Index", HTML: "<h1>Index</h1>"},
		{Output: "stdlib/json.html", Title: "json", HTML: `<h1>json</h1><pre><code class="language-gb">let x = 1;</code></pre>`},
	}
	for _, p := range pages {
		got := layout(pages, p, nil, nil)
		if scripts := inlineExecutableScripts(got); len(scripts) > 0 {
			t.Fatalf("%s has inline executable scripts: %q", p.Output, scripts)
		}
	}
	nested := layout(pages, pages[1], nil, nil)
	for _, want := range []string{`<script src="../theme.js"></script>`, `<script src="../manual.js" defer></script>`} {
		if !strings.Contains(nested, want) {
			t.Fatalf("nested page missing %q", want)
		}
	}
}

func TestWriteAssetsWritesStylesheetAndScripts(t *testing.T) {
	dir := t.TempDir()

	if err := writeAssets(dir); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		manualCSSFile:    manualCSS + searchCSS,
		themeScriptFile:  themeScript,
		manualScriptFile: manualScript,
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("%s content differs from its source", name)
		}
	}
}
