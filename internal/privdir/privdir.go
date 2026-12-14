package privdir

import (
	"os"
	"path/filepath"
	"strconv"
)

// UserRootPath is where geblang's per-user cache lives; it is not created.
func UserRootPath() string {
	if cache, err := os.UserCacheDir(); err == nil && cache != "" {
		return filepath.Join(cache, "geblang")
	}
	return filepath.Join(os.TempDir(), "geblang-"+strconv.Itoa(os.Geteuid()))
}

// UserRoot returns the per-user cache directory, or "" when no directory only this user can write is available.
func UserRoot() string {
	return Ensure(UserRootPath())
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
