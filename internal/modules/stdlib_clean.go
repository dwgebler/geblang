package modules

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"geblang/internal/privdir"
)

var extractedStdlibName = regexp.MustCompile(`^stdlib-[0-9]+\.[0-9]+\.[0-9]+-[0-9a-f]{16}$`)

// RemoveUnusedStdlib deletes the standard libraries other Geblang builds extracted into the user's cache folder and returns their paths.
func RemoveUnusedStdlib() ([]string, error) {
	path := privdir.UserRootPath()
	if info, err := os.Lstat(path); err != nil || !privdir.Private(info) {
		return nil, nil
	}
	own, err := ownStdlibName()
	if err != nil {
		return nil, err
	}
	// Deleting through an os.Root cannot reach outside the folder, even if an entry is swapped for a link meanwhile.
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	var removed []string
	var failed []error
	for _, entry := range entries {
		name := entry.Name()
		if name == own || !extractedStdlibName.MatchString(name) {
			continue
		}
		if info, err := root.Lstat(name); err != nil || !privdir.Private(info) {
			continue
		}
		if err := root.RemoveAll(name); err != nil {
			failed = append(failed, fmt.Errorf("remove %s: %w", filepath.Join(path, name), err))
			continue
		}
		removed = append(removed, filepath.Join(path, name))
	}
	return removed, errors.Join(failed...)
}
