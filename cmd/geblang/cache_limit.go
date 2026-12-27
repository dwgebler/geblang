package main

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"geblang/internal/privdir"
)

const (
	defaultCacheLimitMB = 512
	cacheCheckInterval  = time.Hour
	cacheCheckMarker    = "size-checked"
)

var (
	cacheEntryName = regexp.MustCompile(`^[0-9a-f]{64}\.gbc$`)
	cacheBuildDir  = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+`)

	// cacheBytesWritten counts what this process wrote since it last measured the cache.
	cacheBytesWritten atomic.Int64
)

// bytecodeCacheLimit is the most bytes the per-user cache keeps, or 0 for no limit.
func bytecodeCacheLimit() int64 {
	limit := int64(defaultCacheLimitMB)
	switch value := strings.ToLower(os.Getenv("GEBLANG_CACHE_LIMIT_MB")); value {
	case "off", "false":
		limit = 0
	default:
		if n, err := strconv.ParseInt(value, 10, 32); err == nil && n >= 0 {
			limit = n
		}
	}
	return limit << 20
}

// limitBytecodeCache trims the cache in root after an entry of size bytes was written, if a check is due.
func limitBytecodeCache(root string, size, limit int64, now time.Time) {
	if limit <= 0 {
		return
	}
	marker := filepath.Join(root, cacheCheckMarker)
	info, err := os.Lstat(marker)
	if err == nil && !info.Mode().IsRegular() {
		return
	}
	if err == nil && cacheBytesWritten.Add(size) < limit/8 {
		if age := now.Sub(info.ModTime()); age >= 0 && age < cacheCheckInterval {
			return
		}
	}
	cacheBytesWritten.Store(0)
	// Marked first, so programs started together do not all measure.
	if err != nil {
		file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		_ = file.Close()
	}
	if os.Chtimes(marker, now, now) != nil {
		return
	}
	trimBytecodeCache(root, limit)
}

type cacheEntryFile struct {
	path     string
	size     int64
	modified time.Time
}

// trimBytecodeCache removes the oldest entries in root until the rest fit in limit bytes.
func trimBytecodeCache(root string, limit int64) {
	entries, total := bytecodeCacheEntries(root)
	if total <= limit {
		return
	}
	slices.SortFunc(entries, func(a, b cacheEntryFile) int {
		return cmp.Or(a.modified.Compare(b.modified), cmp.Compare(a.path, b.path))
	})
	for _, entry := range entries {
		if total <= limit {
			return
		}
		if err := os.Remove(entry.path); err == nil || os.IsNotExist(err) {
			total -= entry.size
		}
	}
}

// bytecodeCacheEntries lists every build's entries in root, passing over links and files this cache did not write.
func bytecodeCacheEntries(root string) ([]cacheEntryFile, int64) {
	var out []cacheEntryFile
	var total int64
	builds, _ := os.ReadDir(root)
	for _, build := range builds {
		if !build.IsDir() || !cacheBuildDir.MatchString(build.Name()) {
			continue
		}
		dir := filepath.Join(root, build.Name())
		files, _ := os.ReadDir(dir)
		for _, file := range files {
			if !cacheEntryName.MatchString(file.Name()) {
				continue
			}
			info, err := file.Info()
			if err != nil || !info.Mode().IsRegular() || !privdir.Owned(info) {
				continue
			}
			out = append(out, cacheEntryFile{path: filepath.Join(dir, file.Name()), size: info.Size(), modified: info.ModTime()})
			total += info.Size()
		}
	}
	return out, total
}
