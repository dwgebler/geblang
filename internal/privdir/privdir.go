package privdir

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

var (
	tempMu   sync.Mutex
	tempDirs []string
)

func userRootCandidates() []string {
	fallback := filepath.Join(os.TempDir(), "geblang-"+strconv.Itoa(os.Geteuid()))
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		return []string{filepath.Join(cache, "geblang"), fallback}
	}
	return []string{fallback}
}

// UserRootPath is the per-user cache root in use, without creating it.
func UserRootPath() string {
	candidates := userRootCandidates()
	for _, dir := range candidates {
		if info, err := os.Lstat(dir); err == nil && Private(info) {
			return dir
		}
	}
	return candidates[0]
}

// UserRoot returns the per-user cache directory, or "" when no directory only this user can write is available.
func UserRoot() string {
	for _, dir := range userRootCandidates() {
		if root := Ensure(dir); root != "" {
			return root
		}
	}
	return ""
}

// Ensure creates dir with mode 0700 and returns it only if it is private to this user.
func Ensure(dir string) string {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	if info, err := os.Lstat(dir); err != nil || !Private(info) {
		return ""
	}
	return dir
}

// TempDir creates a private temp directory that RemoveTemps deletes.
func TempDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", err
	}
	tempMu.Lock()
	tempDirs = append(tempDirs, dir)
	tempMu.Unlock()
	return dir, nil
}

// RemoveTemps deletes every directory TempDir created; call it before the process exits.
func RemoveTemps() {
	tempMu.Lock()
	dirs := tempDirs
	tempDirs = nil
	tempMu.Unlock()
	for _, dir := range dirs {
		_ = os.RemoveAll(dir)
	}
}
