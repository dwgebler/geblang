package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var manualMDLink = regexp.MustCompile(`\]\(([^)\s#]+\.md)(#[^)\s]*)?\)`)

func TestManualLinksTargetPublishedPages(t *testing.T) {
	root := filepath.Join("..", "..", "docs", "user")
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".md" || isUnpublishedPage(path) {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range manualMDLink.FindAllStringSubmatch(string(content), -1) {
			target := m[1]
			if strings.Contains(target, "://") {
				continue
			}
			resolved := filepath.Join(filepath.Dir(path), target)
			if isUnpublishedPage(resolved) {
				t.Errorf("%s links %s, which the site does not publish", path, target)
				continue
			}
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("%s links missing page %s", path, target)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
