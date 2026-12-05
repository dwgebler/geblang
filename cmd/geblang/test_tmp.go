package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"geblang/internal/filelock"
	"geblang/internal/tmpenv"
)

const (
	testRootPrefix   = "geblang-test-run-"
	testRootLockName = ".geblang-test-run.lock"
	// A root younger than this may belong to a run that has not locked it yet.
	testRootMinAge = 10 * time.Minute
)

// useTestTempRoot points the temp dir at a fresh per-run root and returns its cleanup; on failure the run keeps the real temp dir.
func useTestTempRoot() func() {
	parent := os.TempDir()
	sweepAbandonedTestRoots(parent, time.Now())
	root, err := os.MkdirTemp(parent, testRootPrefix)
	if err != nil {
		return func() {}
	}
	lockPath := filepath.Join(root, testRootLockName)
	lock, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err == nil {
		if ok, lockErr := filelock.Lock(lock, true, false); !ok || lockErr != nil {
			// An unheld lock file would let a later run sweep this live root.
			lock.Close()
			lock = nil
			_ = os.Remove(lockPath)
		}
	}
	if err := tmpenv.Set(root); err != nil {
		if lock != nil {
			lock.Close()
		}
		removeTree(root)
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			if lock != nil {
				lock.Close()
			}
			removeTree(root)
		})
	}
}

// sweepAbandonedTestRoots removes roots left by runs that were killed, recognised by an unheld lock file.
func sweepAbandonedTestRoots(parent string, now time.Time) {
	d, err := os.Open(parent)
	if err != nil {
		return
	}
	defer d.Close()
	for scanned := 0; scanned < bundleScanLimit; {
		entries, err := d.ReadDir(256)
		for _, entry := range entries {
			scanned++
			if entry.IsDir() && strings.HasPrefix(entry.Name(), testRootPrefix) {
				sweepTestRoot(filepath.Join(parent, entry.Name()), now)
			}
		}
		if err != nil {
			return
		}
	}
}

func sweepTestRoot(root string, now time.Time) {
	lockPath := filepath.Join(root, testRootLockName)
	info, err := os.Lstat(lockPath)
	if err != nil || !info.Mode().IsRegular() || now.Sub(info.ModTime()) < testRootMinAge {
		return
	}
	f, err := os.Open(lockPath)
	if err != nil {
		return
	}
	ok, err := filelock.Lock(f, true, false)
	f.Close()
	if ok && err == nil {
		removeTree(root)
	}
}

// removeTree is best-effort RemoveAll that also clears read-only directories a test left behind.
func removeTree(root string) {
	if os.RemoveAll(root) == nil {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(root)
}
