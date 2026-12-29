package main

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	splitFromMarker  = regexp.MustCompile(`(?m)^<!--\s*docsite:split-from\s+(\S+)\s*-->\s*$`)
	sectionIDPattern = regexp.MustCompile(`<(?:h[1-6]|a)[^>]* id="([^"]+)"`)
)

func sectionIDs(body string) []string {
	var ids []string
	for _, m := range sectionIDPattern.FindAllStringSubmatch(body, -1) {
		ids = append(ids, html.UnescapeString(m[1]))
	}
	return ids
}

// recordSplits lets a chapter forward links to the sections that moved to pages marked `<!-- docsite:split-from FILE.md -->`.
func recordSplits(pages []page) error {
	at := map[string]int{}
	for i, p := range pages {
		at[p.Output] = i
	}
	for _, p := range pages {
		for _, source := range p.SplitFrom {
			i, ok := at[path.Join(path.Dir(p.Output), string(rewriteMarkdownLink(source)))]
			if !ok {
				return fmt.Errorf("%s: docsite:split-from names %s, which is not a page", p.Source, source)
			}
			forwardSections(&pages[i], p)
		}
	}
	return nil
}

func forwardSections(old *page, p page) {
	if old.Moved == nil {
		old.Moved = map[string]string{}
	}
	stayed := map[string]bool{}
	for _, id := range sectionIDs(old.HTML) {
		stayed[id] = true
	}
	for _, id := range sectionIDs(p.HTML) {
		if _, taken := old.Moved[id]; !taken && !stayed[id] {
			old.Moved[id] = p.Output + "#" + id
		}
	}
}

func movedScriptName(p page) string {
	return strings.TrimSuffix(path.Base(p.Output), ".html") + ".moved.js"
}

func movedAttribute(p page) string {
	if len(p.Moved) == 0 {
		return ""
	}
	return ` data-moved="` + html.EscapeString(movedScriptName(p)) + `"`
}

// writeMovedScript is loaded only when a link names a section the page does not have.
func writeMovedScript(outDir string, p page) error {
	if len(p.Moved) == 0 {
		return nil
	}
	targets := make(map[string]string, len(p.Moved))
	for id, target := range p.Moved {
		file, anchor, hasAnchor := strings.Cut(target, "#")
		targets[id] = relHref(p.Output, file)
		if hasAnchor {
			targets[id] += "#" + anchor
		}
	}
	data, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	name := filepath.Join(outDir, filepath.Dir(filepath.FromSlash(p.Output)), movedScriptName(p))
	return os.WriteFile(name, []byte("window.__moved="+string(data)+";\n"), 0o644)
}

const movedSectionScript = `(function () {
  var article = document.querySelector("article[data-moved]");
  if (!article) { return; }
  function follow() {
    var id = "";
    try { id = decodeURIComponent(location.hash.slice(1)); } catch (e) {}
    if (!id || document.getElementById(id)) { return; }
    function go() {
      if (Object.prototype.hasOwnProperty.call(window.__moved, id)) { location.replace(window.__moved[id]); }
    }
    if (window.__moved) { go(); return; }
    var script = document.createElement("script");
    script.src = article.getAttribute("data-moved");
    script.onload = go;
    document.head.appendChild(script);
  }
  window.addEventListener("hashchange", follow);
  follow();
})();
`
