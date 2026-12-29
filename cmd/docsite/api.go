package main

import (
	"bytes"
	"fmt"
	"html"
	"path"
	"strings"

	"geblang/internal/sourcedoc"
)

func loadAPIPages(sources []string) ([]page, error) {
	pages := make([]page, 0, len(sources))
	for _, source := range sources {
		if strings.TrimSpace(source) == "" {
			continue
		}
		report, err := sourcedoc.Collect(source)
		if err != nil {
			return nil, fmt.Errorf("source api docs %s: %w", source, err)
		}
		title := "API: " + apiTitle(source)
		index := page{Source: source, Origin: source, Output: path.Join("api", apiSlug(source)+".html"), Title: title, Depth: 1}
		if len(report.Files) <= 1 {
			var markdown bytes.Buffer
			sourcedoc.WritePageMarkdown(&markdown, title, report)
			index.HTML = markdownToHTML(markdown.Bytes())
			pages = append(pages, index)
			continue
		}
		modules, err := apiModulePages(index, report)
		if err != nil {
			return nil, err
		}
		pages = append(append(pages, apiIndexPage(index, report, modules)), modules...)
	}
	return pages, nil
}

func apiModuleName(file sourcedoc.File) string {
	if file.Module != "" {
		return file.Module
	}
	return file.Path
}

func apiModulePages(index page, report sourcedoc.Report) ([]page, error) {
	dir := strings.TrimSuffix(index.Output, ".html")
	taken := map[string]bool{}
	pages := make([]page, 0, len(report.Files))
	for _, file := range report.Files {
		name := apiModuleName(file)
		slug := apiSlug(name)
		if taken[slug] {
			slug = apiSlug(strings.TrimSuffix(file.Path, ".gb"))
		}
		if taken[slug] {
			return nil, fmt.Errorf("api page %s/%s.html is wanted by two source files", dir, slug)
		}
		taken[slug] = true
		var markdown bytes.Buffer
		sourcedoc.WriteFileMarkdown(&markdown, file)
		pages = append(pages, page{
			Source: file.Path,
			Origin: file.Path,
			Output: path.Join(dir, slug+".html"),
			Title:  "API: " + name,
			HTML:   markdownToHTML(markdown.Bytes()),
			Depth:  2,
			Parent: index.Output,
		})
	}
	return pages, nil
}

func apiIndexPage(index page, report sourcedoc.Report, modules []page) page {
	var body strings.Builder
	body.WriteString(`<h1>` + html.EscapeString(index.Title) + `</h1><p>The declarations in each module, generated from the source and its doc comments.</p>`)
	body.WriteString(`<div class="table-responsive"><table class="table table-bordered table-sm"><thead><tr><th>Module</th><th>Source</th></tr></thead><tbody>`)
	for i, file := range report.Files {
		body.WriteString(`<tr><td><a href="` + relHref(index.Output, modules[i].Output) + `"><code>` + html.EscapeString(apiModuleName(file)) + `</code></a></td><td><code>` + html.EscapeString(file.Path) + `</code></td></tr>`)
	}
	body.WriteString(`</tbody></table></div>`)
	index.HTML = body.String()
	index.Moved = apiMovedSections(index.Title, report, modules)
	return index
}

// apiMovedSections maps the anchors the whole reference had on one page to the module pages; both render the same headings in the same order.
func apiMovedSections(title string, report sourcedoc.Report, modules []page) map[string]string {
	var markdown bytes.Buffer
	sourcedoc.WritePageMarkdown(&markdown, title, report)
	old := sectionIDs(markdownToHTML(markdown.Bytes()))[1:]
	moved := make(map[string]string, len(old))
	at := 0
	for _, module := range modules {
		for i, id := range sectionIDs(module.HTML) {
			if at == len(old) {
				return moved
			}
			target := module.Output + "#" + id
			if i == 0 {
				target = module.Output
			}
			moved[old[at]] = target
			at++
		}
	}
	return moved
}
