//go:build !windows

package main

import (
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func postForm(t *testing.T, target string, fields url.Values) (int, string) {
	t.Helper()
	res, err := insecureClient.PostForm(target, fields)
	if err != nil {
		t.Fatalf("POST %s: %v", target, err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode, res.Header.Get("Location")
}

// notesSiteMismatches drives the documented notes site and reports every way it misbehaves.
func notesSiteMismatches(t *testing.T, base string) []string {
	var bad []string
	expect := func(what string, ok bool, got any) {
		if !ok {
			bad = append(bad, fmt.Sprintf("%s: got %v", what, got))
		}
	}
	formStatus, location := postForm(t, base+"/new", url.Values{"title": {"Hello <b>"}, "body": {"First note"}})
	expect("POST /new redirects to the note", formStatus == 302 && location == "/note/1", fmt.Sprint(formStatus, " ", location))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			postForm(t, base+"/new", url.Values{"title": {fmt.Sprint("t", i)}, "body": {"b"}})
		}(i)
	}
	wg.Wait()
	_, note, _ := fetch(t, "GET", base+"/note/1", "")
	expect("note page escapes the title", strings.Contains(note, "<h1>Hello &lt;b&gt;</h1><p>First note</p>"), note)
	_, index, _ := fetch(t, "GET", base+"/", "")
	expect("index lists every note", strings.Count(index, "<li>") == 21, strings.Count(index, "<li>"))
	missingStatus, _, _ := fetch(t, "GET", base+"/note/999", "")
	expect("unknown note is 404", missingStatus == 404, missingStatus)
	libStatus, _, _ := fetch(t, "GET", base+"/_lib/db", "")
	expect("_lib is never served", libStatus == 404, libStatus)
	formPage, form, _ := fetch(t, "GET", base+"/new", "")
	expect("GET /new shows the form", formPage == 200 && strings.Contains(form, "<form method=\"post\">"), form)
	return bad
}

func TestServeDocRoot_DatabaseExample_SharesOnePoolAcrossPages(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	site := docRootSite(t, "docroot_db")
	out := filepath.Join(t.TempDir(), "notes")
	if data, err := exec.Command(bin, "build", "--serve", "--out", out, site).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, data)
	}
	runs := map[string][]string{
		"vm":        {bin, "serve", site, "--port", "0"},
		"evaluator": {bin, "serve", "--disable-vm", site, "--port", "0"},
		"built":     {out, "--port", "0"},
	}

	results := map[string][]string{}
	codes := map[string]int{}
	logs := map[string]string{}
	for name, args := range runs {
		t.Setenv("NOTES_DB", filepath.Join(t.TempDir(), "notes.sqlite"))
		p := startServe(t, args[0], args[1:]...)
		results[name] = notesSiteMismatches(t, "http://"+p.awaitListeners(1, 1)["http"])
		codes[name] = p.terminate()
		logs[name] = p.stderrText()
	}

	for name, bad := range results {
		if len(bad) > 0 || codes[name] != 0 {
			t.Errorf("%s (exit %d):\n%s\n%s", name, codes[name], strings.Join(bad, "\n"), logs[name])
		}
	}
}
