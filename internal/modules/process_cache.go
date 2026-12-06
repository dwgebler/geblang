package modules

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var processCacheEnabled atomic.Bool

// EnableProcessCache memoises stdlib paths, manifests and resolutions for one-shot CLI runs; editors leave it off to see new files.
func EnableProcessCache() { processCacheEnabled.Store(true) }

type cachedManifest struct {
	modTime  time.Time
	size     int64
	manifest *Manifest
}

var processCache struct {
	mu          sync.Mutex
	stdlibPaths map[string][]string
	manifestAt  map[string]string
	manifests   map[string]cachedManifest
	resolved    map[string]string
	hashes      map[string][32]byte
	sources     map[string]resolvedSource
}

func init() {
	processCache.stdlibPaths = map[string][]string{}
	processCache.manifestAt = map[string]string{}
	processCache.manifests = map[string]cachedManifest{}
	processCache.resolved = map[string]string{}
	processCache.hashes = map[string][32]byte{}
	processCache.sources = map[string]resolvedSource{}
}

func cachedDefaultStdlibPaths(compute func() []string) []string {
	key := os.Getenv("GEBLANG_STDLIB")
	if dir := bundledStdlib.Load(); dir != nil {
		key += "\x00bundle\x00" + *dir
	}
	processCache.mu.Lock()
	paths, ok := processCache.stdlibPaths[key]
	processCache.mu.Unlock()
	if !ok {
		paths = compute()
		processCache.mu.Lock()
		processCache.stdlibPaths[key] = paths
		processCache.mu.Unlock()
	}
	return append([]string(nil), paths...)
}

// cachedManifestPath returns the manifest FindManifest found for start ("" for none).
func cachedManifestPath(start string) (string, bool) {
	processCache.mu.Lock()
	defer processCache.mu.Unlock()
	path, ok := processCache.manifestAt[start]
	return path, ok
}

func storeManifestPath(start, path string) {
	processCache.mu.Lock()
	processCache.manifestAt[start] = path
	processCache.mu.Unlock()
}

// cachedManifestFile returns the manifest parsed from path while the file is unchanged.
func cachedManifestFile(path string, info os.FileInfo) (*Manifest, bool) {
	processCache.mu.Lock()
	entry, ok := processCache.manifests[path]
	processCache.mu.Unlock()
	if !ok || !entry.modTime.Equal(info.ModTime()) || entry.size != info.Size() {
		return nil, false
	}
	return entry.manifest, true
}

func storeManifestFile(path string, info os.FileInfo, manifest *Manifest) {
	processCache.mu.Lock()
	processCache.manifests[path] = cachedManifest{modTime: info.ModTime(), size: info.Size(), manifest: manifest}
	processCache.mu.Unlock()
}

// fileHash memoises per path because one file is reached under several search paths.
func fileHash(path string) ([32]byte, error) {
	enabled := processCacheEnabled.Load()
	if enabled {
		processCache.mu.Lock()
		sum, ok := processCache.hashes[path]
		processCache.mu.Unlock()
		if ok {
			return sum, nil
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return [32]byte{}, err
	}
	sum := sha256.Sum256(data)
	if enabled {
		processCache.mu.Lock()
		processCache.hashes[path] = sum
		processCache.mu.Unlock()
	}
	return sum, nil
}

type resolvedSource struct {
	path string
	hash [32]byte
	ok   bool
}

// ResolvedSourceHash resolves canonical over paths and hashes the file, memoised for the process when the process cache is enabled.
func ResolvedSourceHash(paths []string, canonical string) (string, [32]byte, bool) {
	enabled := processCacheEnabled.Load()
	var key string
	if enabled {
		var b strings.Builder
		b.WriteString(canonical)
		seen := map[string]bool{}
		for _, p := range paths {
			p = filepath.Clean(p)
			if !seen[p] {
				seen[p] = true
				b.WriteString("\x00")
				b.WriteString(p)
			}
		}
		key = b.String()
		processCache.mu.Lock()
		hit, ok := processCache.sources[key]
		processCache.mu.Unlock()
		if ok {
			return hit.path, hit.hash, hit.ok
		}
	}
	var out resolvedSource
	if path, err := NewResolver(paths).Resolve(canonical); err == nil {
		if sum, err := fileHash(path); err == nil {
			out = resolvedSource{path: path, hash: sum, ok: true}
		}
	}
	if enabled {
		processCache.mu.Lock()
		processCache.sources[key] = out
		processCache.mu.Unlock()
	}
	return out.path, out.hash, out.ok
}

func (r *Resolver) resolutionKey(canonical string) string {
	var b strings.Builder
	b.WriteString(canonical)
	for _, p := range r.ModulePaths {
		b.WriteString("\x00m")
		b.WriteString(p)
	}
	for _, p := range r.StdlibPaths {
		b.WriteString("\x00s")
		b.WriteString(p)
	}
	if r.DisableStdlib {
		b.WriteString("\x00nostdlib")
	}
	b.WriteString("\x00e")
	b.WriteString(os.Getenv("GEBLANG_PATH"))
	return b.String()
}

// cachedResolution returns an earlier resolution of key whose file still exists.
func cachedResolution(key string) (string, bool) {
	processCache.mu.Lock()
	path, ok := processCache.resolved[key]
	processCache.mu.Unlock()
	if !ok {
		return "", false
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return "", false
	}
	return path, true
}

func storeResolution(key, path string) {
	processCache.mu.Lock()
	processCache.resolved[key] = path
	processCache.mu.Unlock()
}

func absOrClean(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}
