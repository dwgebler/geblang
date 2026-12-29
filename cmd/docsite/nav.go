package main

import (
	"fmt"
	"html"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	apiNavGroup      = "API reference"
	examplesNavGroup = "Examples"
)

var (
	navGroupsMarker  = regexp.MustCompile(`(?m)^<!--\s*docsite:nav-groups\s*-->\s*$`)
	navGroupLinkLine = regexp.MustCompile(`^\s*(?:-|\|)\s*\[[^\]]+\]\(([^)#]+\.md)(?:#[^)]*)?\)`)
)

type navGroup struct {
	Title   string
	Sources []string
}

// parseNavGroups reads the `###` groups of chapter links that follow a `<!-- docsite:nav-groups -->` marker, up to the next h2.
func parseNavGroups(content []byte) []navGroup {
	at := navGroupsMarker.FindIndex(content)
	if at == nil {
		return nil
	}
	var groups []navGroup
	for _, line := range strings.Split(string(content[at[1]:]), "\n") {
		if strings.HasPrefix(line, "## ") {
			break
		}
		if title, ok := strings.CutPrefix(line, "### "); ok {
			groups = append(groups, navGroup{Title: strings.TrimSpace(title)})
			continue
		}
		if m := navGroupLinkLine.FindStringSubmatch(line); m != nil && len(groups) > 0 {
			last := &groups[len(groups)-1]
			last.Sources = append(last.Sources, m[1])
		}
	}
	return groups
}

func isIndexPage(p page) bool {
	return path.Base(p.Output) == "index.html"
}

// nearestIndex is the index page that introduces p: the one in its own directory or the closest above it.
func nearestIndex(p page, indexes map[string]page) (page, bool) {
	for dir := path.Dir(p.Output); ; dir = path.Dir(dir) {
		if index, ok := indexes[dir]; ok {
			return index, true
		}
		if dir == "." || dir == "/" {
			return page{}, false
		}
	}
}

// groupPages puts chapters in the order and groups their index gives, so the sidebar and the previous/next links agree.
func groupPages(pages []page) ([]page, error) {
	indexes := map[string]page{}
	known := map[string]bool{}
	for _, p := range pages {
		known[p.Output] = true
		if isIndexPage(p) {
			indexes[path.Dir(p.Output)] = p
		}
	}
	groupOf := map[string]string{}
	position := map[string]int{}
	for _, index := range pages {
		for _, group := range index.NavGroups {
			for _, source := range group.Sources {
				output := path.Join(path.Dir(index.Output), string(rewriteMarkdownLink(source)))
				if !known[output] {
					return nil, fmt.Errorf("%s: nav group %q links to %s, which is not a page", index.Source, group.Title, source)
				}
				if _, taken := groupOf[output]; !taken && !isIndexPage(page{Output: output}) {
					groupOf[output] = group.Title
					position[output] = len(position)
				}
			}
		}
	}
	members := map[string][]page{}
	var ordered []page
	for _, p := range pages {
		index, ok := nearestIndex(p, indexes)
		if !ok || isAgentsPage(p) || isIndexPage(p) && len(p.NavGroups) > 0 || path.Dir(index.Output) == "." && len(index.NavGroups) == 0 {
			ordered = append(ordered, p)
			for _, group := range p.NavGroups {
				ordered = append(ordered, page{NavGroup: group.Title})
			}
			continue
		}
		p.NavGroup = groupOf[p.Output]
		if p.NavGroup == "" {
			if len(index.NavGroups) > 0 {
				return nil, fmt.Errorf("%s is in no nav group of %s", p.Source, index.Source)
			}
			p.NavGroup = index.Title
			ordered = append(ordered, p)
			continue
		}
		members[p.NavGroup] = append(members[p.NavGroup], p)
	}
	for _, chapters := range members {
		sort.SliceStable(chapters, func(i, j int) bool { return position[chapters[i].Output] < position[chapters[j].Output] })
	}
	result := make([]page, 0, len(pages))
	for _, p := range ordered {
		if p.Output == "" {
			result = append(result, members[p.NavGroup]...)
			delete(members, p.NavGroup)
			continue
		}
		result = append(result, p)
	}
	return result, nil
}

func inNavGroup(pages []page, group string) []page {
	for i := range pages {
		pages[i].NavGroup = group
	}
	return pages
}

func navHTML(pages []page, current page) string {
	var nav strings.Builder
	open := ""
	closeGroup := func() {
		if open != "" {
			nav.WriteString(`</details>`)
			open = ""
		}
	}
	for _, p := range pages {
		if isAgentsPage(p) || p.Parent != "" {
			continue
		}
		if p.NavGroup != open {
			closeGroup()
			if p.NavGroup != "" {
				state := ""
				if p.NavGroup == current.NavGroup {
					state = " open"
				}
				nav.WriteString(`<details class="nav-group"` + state + `><summary>` + html.EscapeString(p.NavGroup) + `</summary>`)
				open = p.NavGroup
			}
		}
		class := "list-group-item list-group-item-action"
		if p.Output == current.Output || p.Output == current.Parent {
			class += " active"
		}
		if p.Depth > 0 && len(p.NavGroups) == 0 {
			class += fmt.Sprintf(" nav-depth-%d", p.Depth)
		}
		nav.WriteString(`<a class="` + class + `" href="` + relHref(current.Output, filepath.ToSlash(p.Output)) + `">` + html.EscapeString(p.Title) + `</a>`)
	}
	closeGroup()
	return nav.String()
}

// inParentGroup keeps the sidebar open at the parent while one of its hidden pages is shown.
func inParentGroup(hidden, pages []page) []page {
	for i := range hidden {
		for _, p := range pages {
			if p.Output == hidden[i].Parent {
				hidden[i].NavGroup = p.NavGroup
			}
		}
	}
	return hidden
}

func parentLinkHTML(pages []page, current page) string {
	for _, p := range pages {
		if current.Parent != "" && p.Output == current.Parent {
			return `<div class="page-parent"><a href="` + relHref(current.Output, p.Output) + `">&larr; ` + html.EscapeString(p.Title) + `</a></div>`
		}
	}
	return ""
}
