//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDocRootStatic_FollowsLinkedFoldersInsideTheRootAndStopsAtCycles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, dir := range []string{"plain/sub", "a", "b", "_lib"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		"plain/a.txt": "a", "a/x.txt": "x", "b/y.txt": "y", "_lib/key.txt": "k",
		"geblang.yaml": "name: site", "geblang.lock": "", "plain/geblang.lock": "", "plain/Geblang.YAML": "",
		"geblang.yml": "", "plain/geblang.json": "{}", "plain/Geblang.JSON": "{}",
	} {
		writeFile(t, filepath.Join(root, path), body)
	}
	writeFile(t, filepath.Join(outside, "secret.txt"), "s")
	links := map[string]string{
		"linked": "plain", "plain/again": "plain", "plain/sub/up": "plain", "a/tob": "b", "b/toa": "a",
		"private": "_lib", "self": ".", "a/manifest.txt": "geblang.yaml",
	}
	for name, target := range links {
		if err := os.Symlink(filepath.Join(root, target), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "shelf")); err != nil {
		t.Fatal(err)
	}

	static, err := docRootStatic(root)

	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range static {
		got = append(got, k)
	}
	slices.Sort(got)
	want := []string{
		"docroot/a/", "docroot/a/tob/", "docroot/a/tob/toa/", "docroot/a/tob/toa/x.txt", "docroot/a/tob/y.txt", "docroot/a/x.txt",
		"docroot/b/", "docroot/b/toa/", "docroot/b/toa/tob/", "docroot/b/toa/tob/y.txt", "docroot/b/toa/x.txt", "docroot/b/y.txt",
		"docroot/linked/", "docroot/linked/a.txt", "docroot/linked/sub/", "docroot/plain/", "docroot/plain/a.txt", "docroot/plain/sub/",
	}
	if !slices.Equal(got, want) {
		t.Errorf("bundled %v\nwant    %v", got, want)
	}
}
