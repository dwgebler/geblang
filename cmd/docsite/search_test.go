package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchIndexSplitsPagesIntoLinkedSections(t *testing.T) {
	pages := []page{
		{Output: "types.html", Title: "Types", HTML: `<p>Lead &amp; intro.</p><h2 id="nullability">Nullability</h2><p>Use <code>?string</code> for null.</p><h3 id="coalescing">Coalescing</h3><p>The ?? operator.</p>`},
		{Output: "AGENTS.html", Title: "Agents", HTML: `<h2 id="x">Hidden</h2><p>agent text</p>`},
	}
	entries := buildSearchIndex(pages)
	if len(entries) != 3 {
		t.Fatalf("want lead + two sections, got %+v", entries)
	}
	if entries[0].URL != "types.html" || entries[0].Text != "Lead & intro." {
		t.Fatalf("lead entry wrong: %+v", entries[0])
	}
	if entries[1].URL != "types.html#nullability" || entries[1].Heading != "Nullability" || entries[1].Text != "Use ?string for null." {
		t.Fatalf("section entry wrong: %+v", entries[1])
	}
	if entries[2].URL != "types.html#coalescing" {
		t.Fatalf("subsection entry wrong: %+v", entries[2])
	}
}

func TestSearchIndexScriptIsLoadableData(t *testing.T) {
	js, err := searchIndexJS([]searchEntry{{Title: "T", Heading: "H", URL: "a.html#h", Text: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	const prefix = "window.__docsearch="
	if !strings.HasPrefix(js, prefix) || !strings.HasSuffix(js, ";\n") {
		t.Fatalf("unexpected wrapper: %q", js)
	}
	var decoded []map[string]string
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(js, prefix), ";\n")), &decoded); err != nil {
		t.Fatalf("index payload is not JSON: %v", err)
	}
	if decoded[0]["u"] != "a.html#h" {
		t.Fatalf("payload keys wrong: %v", decoded)
	}
}

func TestNavbarSearchUsesClientBoxUnlessServerSearchConfigured(t *testing.T) {
	old := searchURL
	defer func() { searchURL = old }()
	searchURL = ""
	nested := navbarSearchHTML(page{Output: "stdlib/async.html"})
	if !strings.Contains(nested, `data-root="../"`) || !strings.Contains(nested, `src="../search.js"`) {
		t.Fatalf("nested page must resolve the index from the manual root: %s", nested)
	}
	if top := navbarSearchHTML(page{Output: "types.html"}); !strings.Contains(top, `data-root=""`) {
		t.Fatalf("top-level page root wrong: %s", top)
	}
	searchURL = "/search"
	if form := navbarSearchHTML(page{Output: "types.html"}); !strings.Contains(form, `action="/search"`) || strings.Contains(form, "docsearch") {
		t.Fatalf("server search must keep the form: %s", form)
	}
}

func TestSearchScriptRunsAQueryFromTheURL(t *testing.T) {
	for _, want := range []string{`new URLSearchParams(window.location.search).get("q")`, `input.value = preset;`, `render(search(preset))`} {
		if !strings.Contains(searchScript, want) {
			t.Errorf("search script lacks %q", want)
		}
	}
}

func TestSearchIndexLinksH4Subsections(t *testing.T) {
	entries := buildSearchIndex([]page{{Output: "security.html", Title: "Security", HTML: `<h3 id="jwt">JWT</h3><p>Sign tokens.</p><h4 id="why">Why it failed</h4><p>Call jwtVerifyDetailed.</p>`}})
	if len(entries) != 2 || entries[1].URL != "security.html#why" || entries[1].Heading != "Why it failed" || entries[1].Text != "Call jwtVerifyDetailed." {
		t.Fatalf("h4 subsection not indexed as its own entry: %+v", entries)
	}
}

func TestSearchIndexKeepsTextPastTheLimit(t *testing.T) {
	long := strings.Repeat("filler words here ", 600) + "deepTermAtTheEnd"
	entries := buildSearchIndex([]page{{Output: "p.html", Title: "P", HTML: `<h2 id="s">S</h2><p>` + long + `</p>`}})
	if len(entries) < 2 {
		t.Fatalf("long section should span several entries, got %d", len(entries))
	}
	var joined []string
	for _, e := range entries {
		if e.URL != "p.html#s" || e.Heading != "S" {
			t.Fatalf("chunk lost its section link: %+v", e)
		}
		if len(e.Text) > searchTextLimit {
			t.Fatalf("chunk over the limit: %d bytes", len(e.Text))
		}
		joined = append(joined, e.Text)
	}
	if got := strings.Join(joined, " "); got != strings.TrimSpace(long) {
		t.Fatalf("chunks drop or alter text: got %d bytes, want %d", len(got), len(strings.TrimSpace(long)))
	}
}

func TestSplitSearchTextCutsLongWordsOnRuneBoundaries(t *testing.T) {
	word := strings.Repeat("é", searchTextLimit)
	chunks := splitSearchText(word)
	if strings.Join(chunks, "") != word {
		t.Fatal("chunks do not reassemble the word")
	}
	for _, c := range chunks {
		if !utf8.ValidString(c) || len(c) > searchTextLimit {
			t.Fatalf("bad chunk: valid=%v len=%d", utf8.ValidString(c), len(c))
		}
	}
}

func TestSearchScriptShowsOneResultPerSection(t *testing.T) {
	for _, want := range []string{`var seen = byUrl[e.u];`, `if (score > seen.score) { seen.e = e; seen.score = score; }`} {
		if !strings.Contains(searchRankScript, want) {
			t.Errorf("search script lacks %q", want)
		}
	}
}
