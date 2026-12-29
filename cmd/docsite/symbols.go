package main

import (
	"html"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

const functionIndexFile = "function-index.html"

var (
	// A definition is the run of code spans that opens a table row, a list item or a heading.
	definitionPattern = regexp.MustCompile(`(<tr>\s*<td[^>]*>|<li>\s*(?:<p>)?|<h[2-4] id="[^"]*">)\s*((?:<code>[^<]*</code>(?:\s*(?:/|,|\band\b|\bor\b)\s*)*)+)`)
	codePattern       = regexp.MustCompile(`<code>([^<]*)</code>`)
	firstHeader       = regexp.MustCompile(`<th[^>]*>([^<]*)</th>`)
	symbolPattern     = regexp.MustCompile(`^@?[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*`)
)

// nameTables are the first-column titles of tables whose bare dotted names are API, not settings, events or files.
var nameTables = map[string]bool{
	"API": true, "Accessor": true, "Constant": true, "Decorator": true, "Function": true,
	"Helper": true, "Interface": true, "Surface": true, "Type": true,
}

// sectionSymbols lists the functions, decorators and qualified names a section documents.
func sectionSymbols(content string) []string {
	var symbols []string
	seen := map[string]bool{}
	for _, m := range definitionPattern.FindAllStringSubmatchIndex(content, -1) {
		namesAllowed := true
		if strings.HasPrefix(content[m[2]:m[3]], "<tr") {
			namesAllowed = nameTables[tableHeader(content[:m[0]])]
		}
		for _, code := range codePattern.FindAllStringSubmatch(content[m[4]:m[5]], -1) {
			if name := documentedSymbol(html.UnescapeString(code[1]), namesAllowed); name != "" && !seen[name] {
				seen[name] = true
				symbols = append(symbols, name)
			}
		}
	}
	return symbols
}

func tableHeader(before string) string {
	if m := firstHeader.FindStringSubmatch(before[max(strings.LastIndex(before, "<table"), 0):]); m != nil {
		return m[1]
	}
	return ""
}

func documentedSymbol(code string, namesAllowed bool) string {
	name := symbolPattern.FindString(code)
	if name == "" {
		return ""
	}
	rest := code[len(name):]
	qualified := strings.Contains(name, ".")
	switch {
	case strings.HasPrefix(rest, "("),
		strings.HasPrefix(rest, "<") && (qualified || strings.Contains(rest, "(")),
		rest == "" && strings.HasPrefix(name, "@"),
		rest == "" && qualified && namesAllowed && !isFileName(name):
		return name
	}
	return ""
}

func isFileName(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".gb", ".go", ".yaml", ".yml", ".json", ".md", ".html", ".sql", ".sh", ".lock", ".env", ".txt":
		return true
	}
	return false
}

// documentsSymbols reports whether a page is reference prose, not release notes, tutorials, generated source listings or examples.
func documentsSymbols(p page) bool {
	base := path.Base(p.Output)
	dir, _, _ := strings.Cut(p.Output, "/")
	return !isAgentsPage(p) && base != "release-notes.html" && base != "internals.html" && base != functionIndexFile && !strings.HasPrefix(base, "tutorial-") && dir != "api" && dir != "releases" && dir != "examples" && dir != "guides"
}

type symbolUse struct {
	Symbol, Page, Heading, URL string
}

// functionIndexPage lists every documented symbol A to Z, linked to the section that documents it.
func functionIndexPage(entries []searchEntry) (page, bool) {
	byLetter := map[string][]symbolUse{}
	seen := map[string]bool{}
	for _, e := range entries {
		for _, symbol := range e.Symbols {
			if key := symbol + " " + e.URL; !seen[key] {
				seen[key] = true
				letter := strings.ToUpper(lastSegment(symbol)[:1])
				if !unicode.IsLetter(rune(letter[0])) {
					letter = "_"
				}
				byLetter[letter] = append(byLetter[letter], symbolUse{symbol, e.Title, e.Heading, e.URL})
			}
		}
	}
	if len(byLetter) == 0 {
		return page{}, false
	}
	letters := make([]string, 0, len(byLetter))
	for letter := range byLetter {
		letters = append(letters, letter)
	}
	sort.Strings(letters)
	var body strings.Builder
	body.WriteString(`<h1 id="function-index">Function index</h1><p>Every function, method, decorator and constant with a reference entry in this manual, in alphabetical order. Each one links to the section that describes it.</p>`)
	for _, letter := range letters {
		uses := byLetter[letter]
		sort.SliceStable(uses, func(i, j int) bool {
			a, b := strings.ToLower(lastSegment(uses[i].Symbol)), strings.ToLower(lastSegment(uses[j].Symbol))
			if a != b {
				return a < b
			}
			return uses[i].Symbol < uses[j].Symbol
		})
		body.WriteString(`<h2 id="letter-` + strings.ToLower(letter) + `">` + letter + `</h2><ul class="symbol-index">`)
		for _, use := range uses {
			where := use.Page
			if use.Heading != "" && use.Heading != use.Page {
				where += ": " + use.Heading
			}
			body.WriteString(`<li><a href="` + html.EscapeString(use.URL) + `"><code>` + html.EscapeString(use.Symbol) + `</code></a> <span>` + html.EscapeString(where) + `</span></li>`)
		}
		body.WriteString(`</ul>`)
	}
	return page{Source: "function-index", Output: functionIndexFile, Title: "Function index", HTML: body.String(), NavGroup: apiNavGroup}, true
}

func lastSegment(symbol string) string {
	return strings.TrimPrefix(symbol[strings.LastIndex(symbol, ".")+1:], "@")
}
