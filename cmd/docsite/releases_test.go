package main

import (
	"strings"
	"testing"
)

func manualPages(t *testing.T, files map[string]string) []page {
	t.Helper()
	pages, err := loadPages(writeManual(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

func releaseManual() map[string]string {
	files := map[string]string{
		"18-notes.md":          "# Notes\n\n<!-- docsite:latest-releases -->\n",
		"19-other.md":          "# Other\n\ntext\n",
		"releases/00-index.md": "# All releases\n\n<!-- docsite:all-releases -->\n",
	}
	for _, v := range []string{"1.8.0", "1.9.0", "1.9.1", "1.9.2", "1.10.0"} {
		files["releases/"+v+".md"] = "# App " + v + "\n\nSummary of " + v + ", see [other](../19-other.md#x).\n\n## Fixed\n\n- A bug.\n"
	}
	return files
}

func TestReleaseListsShowTheNewestFourAndLinkTheRest(t *testing.T) {
	chapters, releases, err := takeReleases(manualPages(t, releaseManual()))
	if err != nil {
		t.Fatal(err)
	}

	notes, last := chapters[0], -1
	for _, v := range []string{"1.10.0", "1.9.2", "1.9.1", "1.9.0"} {
		at := strings.Index(notes.HTML, `<a href="releases/`+v+`.html">`+v+`</a>`)
		if at <= last {
			t.Errorf("%s is missing or out of order: %s", v, notes.HTML)
		}
		last = at
	}
	if strings.Contains(notes.HTML, "1.8.0") {
		t.Errorf("a fifth release is listed: %s", notes.HTML)
	}
	if !strings.Contains(notes.HTML, `<a href="other.html#x">`) {
		t.Errorf("summary links are not relative to the notes page: %s", notes.HTML)
	}
	if notes.Moved["180"] != "releases/1.8.0.html" {
		t.Errorf("old section link not forwarded: %v", notes.Moved)
	}
	index := releases[len(releases)-1]
	if !strings.Contains(index.HTML, `<td>1.9</td><td><a href="1.9.2.html">1.9.2</a>, <a href="1.9.1.html">1.9.1</a>, <a href="1.9.0.html">1.9.0</a></td>`) {
		t.Errorf("releases are not grouped by series: %s", index.HTML)
	}
}

func TestReleasePagesStayOutOfTheSidebar(t *testing.T) {
	chapters, releases, err := takeReleases(manualPages(t, releaseManual()))
	if err != nil {
		t.Fatal(err)
	}
	pages := append(chapters, releases...)

	nav := navHTML(pages, releases[0])

	if strings.Contains(nav, "1.10.0") || !strings.Contains(nav, `active" href="../notes.html"`) {
		t.Errorf("sidebar on a release page: %s", nav)
	}
	if up := parentLinkHTML(pages, releases[0]); !strings.Contains(up, `href="../notes.html"`) {
		t.Errorf("no link back to the notes: %s", up)
	}
}

func TestRecentReleaseNeedsASummary(t *testing.T) {
	files := releaseManual()
	files["releases/1.10.0.md"] = "# App 1.10.0\n\n## Fixed\n\nA bug.\n"

	_, _, err := takeReleases(manualPages(t, files))

	if err == nil || !strings.Contains(err.Error(), "summary") {
		t.Fatalf("got %v", err)
	}
}
