//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDocRootStatic_RootReachedThroughAJunctionBundlesOnlyItsOwnFiles(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{real, outside} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "a.css"), []byte("css"), 0o644); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(base, "site")
	for link, target := range map[string]string{site: real, filepath.Join(real, "leak"): outside} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v\n%s", err, out)
		}
	}

	root, err := serveDocRootPath(site)
	if err != nil {
		t.Fatal(err)
	}
	static, err := docRootStatic(root)

	if err != nil {
		t.Fatal(err)
	}
	if len(static) != 1 || string(static[docRootBundleDir+"/a.css"]) != "css" {
		t.Errorf("bundled %v, want only a.css", len(static))
	}
}

func TestDocRootStatic_FollowsJunctionedFoldersInsideTheRootAndStopsAtCycles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	for _, dir := range []string{"assets", "_lib"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for path, body := range map[string]string{
		filepath.Join(root, "assets", "a.css"): "css", filepath.Join(root, "_lib", "key.txt"): "k",
		filepath.Join(outside, "secret.txt"): "s",
	} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"static": filepath.Join(root, "assets"), filepath.Join("assets", "again"): filepath.Join(root, "assets"),
		"private": filepath.Join(root, "_lib"), "leak": outside,
	}
	for link, target := range links {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, link), target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v\n%s", err, out)
		}
	}

	static, err := docRootStatic(root)

	if err != nil {
		t.Fatal(err)
	}
	_, assets := static[docRootBundleDir+"/assets/"]
	_, linked := static[docRootBundleDir+"/static/"]
	if len(static) != 4 || !assets || !linked || string(static[docRootBundleDir+"/assets/a.css"]) != "css" || string(static[docRootBundleDir+"/static/a.css"]) != "css" {
		t.Errorf("bundled %v, want assets/a.css and static/a.css with their folders", static)
	}
}
