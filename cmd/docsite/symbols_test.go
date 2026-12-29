package main

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

const symbolPageHTML = `<h1 id="data">Data formats</h1><p>Call <code>json.parse(text)</code> first.</p>` +
	`<h2 id="json">json</h2><ul><li><code>parse(text, opts = {})</code> reads a document.</li><li><code>data.gb</code> is a file.</li></ul>` +
	`<h2 id="csv">csv</h2><table><tr><th><code>head(x)</code></th></tr><tr><td><code>csv.parse(text)</code></td><td><code>list(x)</code></td></tr><tr><td><code>delimiter</code></td></tr></table>` +
	`<h2 id="rules">Rules</h2><h3 id="hidden"><code>@Hidden</code></h3><p>Hides a field.</p>`

func TestDefinitionRowsYieldOnlyApiNames(t *testing.T) {
	row := func(header, cell string) string {
		return "<table><thead><tr><th>" + header + "</th></tr></thead><tbody><tr><td>" + cell + "</td></tr></tbody></table>"
	}
	for _, c := range []struct{ content, want string }{
		{row("Function", "<code>gcd(a, b)</code> / <code>lcm(a, b)</code>, <code>mod(a)</code> and <code>div(a)</code>"), "gcd lcm mod div"},
		{row("Function", "<code>one(a)</code> takes <code>two(b)</code>"), "one"},
		{row("Call", "<code>this.json(value)</code>"), "this.json"},
		{row("Type", "<code>list&lt;T&gt;</code>"), ""},
		{row("Type", "<code>seq.Stream&lt;T&gt;</code>"), "seq.Stream"},
		{row("Function", "<code>identity&lt;T&gt;(v)</code>"), "identity"},
		{row("Constant", "<code>curses.RED</code>"), "curses.RED"},
		{row("Setting", "<code>geblang.executablePath</code>"), ""},
		{row("Event", "<code>auth.login</code>"), ""},
		{row("Type", "<code>io.Buffer</code>") + row("Event", "<code>app.start</code>"), "io.Buffer"},
		{"<ul><li><code>data.gb</code> is a file.</li></ul>", ""},
	} {
		if got := strings.Join(sectionSymbols(c.content), " "); got != c.want {
			t.Errorf("%s documents %q, want %q", c.content, got, c.want)
		}
	}
}

func symbolPages() []page {
	return []page{
		{Output: "data.html", Title: "Data formats", HTML: symbolPageHTML},
		{Output: "lists.html", Title: "Lists", HTML: `<h2 id="parse">How we parse and parse again</h2><p>parse parse csv.parse</p>`},
		{Output: "stdlib/io.html", Title: "Files", HTML: `<h2 id="whole">Whole files</h2><ul><li><code>readText(path)</code></li></ul>`},
		{Output: "async.html", Title: "Async", HTML: `<h2 id="async-json">async.json</h2><ul><li><code>parse(text)</code></li></ul>`},
		{Output: "api/lib.html", Title: "API", HTML: `<h2 id="f">f</h2><ul><li><code>parse(x)</code></li></ul>`},
	}
}

func TestSectionsRecordTheFunctionsTheyDocument(t *testing.T) {
	got := map[string]string{}
	for _, e := range buildSearchIndex(symbolPages()) {
		got[e.URL] = strings.Join(e.Symbols, " ")
	}
	want := map[string]string{
		"data.html#data": "", "data.html#json": "parse", "data.html#csv": "csv.parse",
		"data.html#rules": "", "data.html#hidden": "@Hidden", "lists.html#parse": "", "api/lib.html#f": "",
	}
	for url, symbols := range want {
		if got[url] != symbols {
			t.Errorf("%s documents %q, want %q", url, got[url], symbols)
		}
	}
}

func TestFunctionIndexLinksEverySymbolToItsSection(t *testing.T) {
	index, ok := functionIndexPage(buildSearchIndex(symbolPages()))
	if !ok {
		t.Fatal("no function index")
	}
	for _, want := range []string{
		`<h2 id="letter-h">H</h2>`,
		`<a href="data.html#hidden"><code>@Hidden</code></a>`,
		`<a href="data.html#json"><code>parse</code></a> <span>Data formats: json</span>`,
		`<a href="data.html#csv"><code>csv.parse</code></a>`,
	} {
		if !strings.Contains(index.HTML, want) {
			t.Errorf("function index lacks %q in %s", want, index.HTML)
		}
	}
	if _, ok := functionIndexPage(buildSearchIndex([]page{{Output: "a.html", Title: "A", HTML: "<p>x</p>"}})); ok {
		t.Error("a manual with no functions should have no function index")
	}
}

func TestSearchPutsAFunctionsOwnEntryFirst(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	entries, err := json.Marshal(buildSearchIndex(symbolPages()))
	if err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"json.parse":       "data.html#json",
		"async.json.parse": "async.html#async-json",
		"io.readText":      "stdlib/io.html#whole",
		"json.parse(":      "data.html#json",
		"CSV.parse":        "data.html#csv",
		"@hidden":          "data.html#hidden",
		"Lists parse":      "lists.html#parse",
	} {
		quoted, _ := json.Marshal(query)
		script := searchRankScript + "var r = docsearchRank(docsearchPrepare(" + string(entries) + "), " + string(quoted) + "); console.log(r.hits.length ? r.hits[0].e.u : 'none');"
		out, err := exec.Command(node, "-e", script).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", query, err, out)
		}
		if got := strings.TrimSpace(string(out)); got != want {
			t.Errorf("search %q puts %s first, want %s", query, got, want)
		}
	}
}
