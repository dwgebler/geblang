package main

import (
	"fmt"
	"html"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const latestReleaseCount = 4

var (
	latestReleasesMarker = regexp.MustCompile(`<!--\s*docsite:latest-releases\s*-->`)
	allReleasesMarker    = regexp.MustCompile(`<!--\s*docsite:all-releases\s*-->`)
	releaseFilePattern   = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	firstParagraph       = regexp.MustCompile(`(?s)^\s*<h1[^>]*>.*?</h1>\s*(<p>.*?</p>)`)
)

func releaseVersion(p page) string {
	if v := strings.TrimSuffix(path.Base(p.Output), ".html"); releaseFilePattern.MatchString(v) {
		return v
	}
	return ""
}

func versionLess(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m < n
		}
	}
	return false
}

// takeReleases fills the release lists from the release files and returns those pages apart, newest first, so the sidebar never lists them.
func takeReleases(pages []page) (chapters, releases []page, err error) {
	var notes, all *page
	for _, p := range pages {
		switch {
		case releaseVersion(p) != "":
			releases = append(releases, p)
		case allReleasesMarker.MatchString(p.HTML):
			all = &p
		default:
			chapters = append(chapters, p)
			if latestReleasesMarker.MatchString(p.HTML) {
				notes = &chapters[len(chapters)-1]
			}
		}
	}
	if notes == nil && all == nil && len(releases) == 0 {
		return pages, nil, nil
	}
	if notes == nil || all == nil || len(releases) == 0 {
		return nil, nil, fmt.Errorf("release files need a page marked docsite:latest-releases and one marked docsite:all-releases")
	}
	// Appending to chapters may have moved the backing array since notes was taken.
	for i := range chapters {
		if chapters[i].Output == notes.Output {
			notes = &chapters[i]
		}
	}
	sort.Slice(releases, func(i, j int) bool { return versionLess(releaseVersion(releases[j]), releaseVersion(releases[i])) })

	var latest, series strings.Builder
	notes.Moved = map[string]string{}
	open := ""
	for i := range releases {
		r := &releases[i]
		version := releaseVersion(*r)
		r.Parent = notes.Output
		anchor := strings.ReplaceAll(version, ".", "")
		if i < latestReleaseCount {
			summary := firstParagraph.FindStringSubmatch(r.HTML)
			if summary == nil {
				return nil, nil, fmt.Errorf("%s: a recent release needs a one-paragraph summary under its title", r.Source)
			}
			latest.WriteString(`<h2 id="` + anchor + `"><a href="` + relHref(notes.Output, r.Output) + `">` + version + `</a></h2>` + relocateLinks(summary[1], r.Output, notes.Output))
		} else {
			r.NoSearch = true
			notes.Moved[anchor] = r.Output
		}
		minor := version[:strings.LastIndex(version, ".")]
		if minor != open {
			if open != "" {
				series.WriteString(`</td></tr>`)
			}
			series.WriteString(`<tr><td>` + minor + `</td><td>`)
			open = minor
		} else {
			series.WriteString(`, `)
		}
		series.WriteString(`<a href="` + relHref(all.Output, r.Output) + `">` + version + `</a>`)
	}
	table := `<div class="table-responsive"><table class="table table-bordered table-sm"><thead><tr><th>Series</th><th>Releases</th></tr></thead><tbody>` + series.String() + `</td></tr></tbody></table></div>`
	notes.HTML = latestReleasesMarker.ReplaceAllLiteralString(notes.HTML, latest.String())
	all.HTML = allReleasesMarker.ReplaceAllLiteralString(all.HTML, table)
	all.Parent = notes.Output
	all.NoSearch = true
	return chapters, append(releases, *all), nil
}

var relativeHref = regexp.MustCompile(`href="([^"#:/][^":]*)"`)

// relocateLinks keeps relative links working when a fragment of one page is shown on another.
func relocateLinks(fragment, from, to string) string {
	return relativeHref.ReplaceAllStringFunc(fragment, func(attr string) string {
		target, anchor, hasAnchor := strings.Cut(html.UnescapeString(relativeHref.FindStringSubmatch(attr)[1]), "#")
		href := relHref(to, path.Join(path.Dir(from), target))
		if hasAnchor {
			href += "#" + anchor
		}
		return `href="` + html.EscapeString(href) + `"`
	})
}
