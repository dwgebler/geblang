package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"geblang/internal/filelock"
	"geblang/internal/privdir"
)

const (
	bundleDirPrefix   = "geblang-"
	bundleLockName    = ".geblang-bundle.lock"
	bundleIdleLimit   = 30 * 24 * time.Hour
	bundleScanLimit   = 4096
	bundleEvictLimit  = 4
	bundleHoldRetries = 3
	privateSuffixLen  = 16
)

// bundleOwner is the resolved path of the running binary, recorded in each extraction it uses.
var bundleOwner = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
})

// bundleDirLock stays open for the process lifetime so evictors in other processes skip this extraction.
var bundleDirLock *os.File

// isBundleDirName matches geblang-<64 lowercase hex>, optionally followed by a private-extraction suffix -<16 lowercase hex>.
func isBundleDirName(name string) bool {
	rest, ok := strings.CutPrefix(name, bundleDirPrefix)
	if !ok || len(rest) < 64 || !isLowerHex(rest[:64]) {
		return false
	}
	suffix := rest[64:]
	return suffix == "" || len(suffix) == 1+privateSuffixLen && suffix[0] == '-' && isLowerHex(suffix[1:])
}

func isLowerHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

var errBundleDirNotPrivate = errors.New("bundle extraction directory is not private")

// extractBundleDir extracts into and holds root/name, or a fresh private sibling when that path is not a private directory of the current user.
func extractBundleDir(root, name string, extract func(dir string) error) (dir string, private bool, err error) {
	shared := filepath.Join(root, name)
	if err := holdBundleDir(shared, func() error { return extractPrivate(shared, extract) }); err == nil {
		return shared, false, nil
	}
	suffix := make([]byte, privateSuffixLen/2)
	if _, err := rand.Read(suffix); err != nil {
		return "", false, err
	}
	fresh := shared + "-" + hex.EncodeToString(suffix)
	if err := holdBundleDir(fresh, func() error { return extractPrivate(fresh, extract) }); err != nil {
		return "", false, err
	}
	return fresh, true, nil
}

// extractPrivate refuses dir before and after extraction unless it is a private directory, so a path planted by another user is never trusted.
func extractPrivate(dir string, extract func(dir string) error) error {
	if info, err := os.Lstat(dir); err == nil && !privdir.Private(info) {
		return errBundleDirNotPrivate
	}
	if err := extract(dir); err != nil {
		return err
	}
	if info, err := os.Lstat(dir); err != nil || !privdir.Private(info) {
		return errBundleDirNotPrivate
	}
	return nil
}

// holdBundleDir extracts dir if needed, then takes a shared lock on it and marks it used; failures leave the run unlocked.
func holdBundleDir(dir string, extract func() error) error {
	lockPath := filepath.Join(dir, bundleLockName)
	for range bundleHoldRetries {
		if err := extract(); err != nil {
			return err
		}
		f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o644)
		if err == nil {
			// Writing through the handle marks the dir used; Windows denies writes under a shared lock, so write first.
			_, _ = f.WriteAt([]byte(bundleOwner()+"\n"), 0)
		} else {
			f, err = os.Open(lockPath)
		}
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil
		}
		if ok, err := filelock.Lock(f, false, true); !ok || err != nil {
			f.Close()
			return nil
		}
		// An evictor may have moved the directory away while this run waited for the lock.
		if !sameOpenFile(f, lockPath) {
			f.Close()
			continue
		}
		bundleDirLock = f
		return nil
	}
	return nil
}

func sameOpenFile(f *os.File, path string) bool {
	open, err := f.Stat()
	if err != nil {
		return false
	}
	current, err := os.Lstat(path)
	return err == nil && os.SameFile(open, current)
}

// evictStaleBundleDirs removes other bundle extractions in root not locked by a running instance that are unused for bundleIdleLimit or were last used by owner.
func evictStaleBundleDirs(root, keep, owner string, now time.Time) int {
	d, err := os.Open(root)
	if err != nil {
		return 0
	}
	defer d.Close()
	scanned, evicted := 0, 0
	for scanned < bundleScanLimit && evicted < bundleEvictLimit {
		entries, err := d.ReadDir(256)
		for _, entry := range entries {
			scanned++
			if evicted >= bundleEvictLimit || !entry.IsDir() || entry.Name() == keep || !isBundleDirName(entry.Name()) {
				continue
			}
			if evictBundleDir(root, entry.Name(), owner, now) {
				evicted++
			}
		}
		if err != nil {
			break
		}
	}
	return evicted
}

// lockOwner reads the binary path recorded on the first line of a lock file.
func lockOwner(f *os.File) string {
	buf := make([]byte, 4096)
	n, _ := f.ReadAt(buf, 0)
	line, _, _ := strings.Cut(string(buf[:n]), "\n")
	return line
}

func evictBundleDir(root, name, owner string, now time.Time) bool {
	dir := filepath.Join(root, name)
	if info, err := os.Lstat(dir); err != nil || !privdir.Owned(info) {
		return false
	}
	lockPath := filepath.Join(dir, bundleLockName)
	// Extractions without a lock file predate locking and cannot prove they are unused.
	info, err := os.Lstat(lockPath)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(lockPath)
	if err != nil {
		return false
	}
	evictable := func(modTime time.Time) bool {
		return now.Sub(modTime) >= bundleIdleLimit || owner != "" && lockOwner(f) == owner
	}
	if !evictable(info.ModTime()) {
		f.Close()
		return false
	}
	if ok, err := filelock.Lock(f, true, false); !ok || err != nil {
		f.Close()
		return false
	}
	locked, err := f.Stat()
	if err != nil || !evictable(locked.ModTime()) || !sameOpenFile(f, lockPath) {
		f.Close()
		return false
	}
	grave := filepath.Join(root, ".geblang-evict-"+name[len(bundleDirPrefix):]+"-"+strconv.Itoa(os.Getpid()))
	// Where an open handle blocks the rename, a run that opened the lock after this close makes the rename fail.
	if filelock.OpenBlocksRename {
		f.Close()
		err = os.Rename(dir, grave)
	} else {
		err = os.Rename(dir, grave)
		f.Close()
	}
	if err != nil {
		return false
	}
	_ = os.RemoveAll(grave)
	return true
}
