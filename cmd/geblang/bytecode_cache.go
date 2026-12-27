package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"sync"
	"time"

	"geblang/internal/privdir"
)

const cacheKeySize = 32

var cacheKeys sync.Map

func diskCacheRootPath() string {
	return filepath.Join(privdir.UserRootPath(), "bytecode")
}

// diskCacheRoot is the per-user bytecode cache, or "" when no directory private to this user exists.
func diskCacheRoot() string {
	root := privdir.UserRoot()
	if root == "" {
		return ""
	}
	return privdir.Ensure(filepath.Join(root, "bytecode"))
}

// canonicalSourcePath keys disk entries on the real file, so a relative or symlinked path cannot alias another project's entry.
func canonicalSourcePath(path string) string {
	if bundleCacheRoot != "" {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

func cacheKey(root string) []byte {
	if key, ok := cacheKeys.Load(root); ok {
		return key.([]byte)
	}
	path := filepath.Join(root, "key")
	key := readCacheKey(path)
	if key == nil {
		key = createCacheKey(path)
	}
	if key != nil {
		cacheKeys.Store(root, key)
	}
	return key
}

func readCacheKey(path string) []byte {
	info, err := os.Lstat(path)
	if err != nil || !privdir.PrivateFile(info) || info.Size() != cacheKeySize {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) != cacheKeySize {
		return nil
	}
	return data
}

func createCacheKey(path string) []byte {
	fresh := make([]byte, cacheKeySize)
	if _, err := rand.Read(fresh); err != nil {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "key-*")
	if err != nil {
		return nil
	}
	_, writeErr := tmp.Write(fresh)
	closeErr := tmp.Close()
	if writeErr == nil && closeErr == nil {
		// Link, unlike rename, keeps a key a concurrent first run already published.
		_ = os.Link(tmp.Name(), path)
	}
	_ = os.Remove(tmp.Name())
	return readCacheKey(path)
}

func cacheTrailerSize() int {
	if bundleCacheRoot != "" {
		return 0
	}
	return sha256.Size
}

func cacheMAC(key []byte, canonical string, chunk []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(canonical))
	mac.Write([]byte{0})
	mac.Write(chunk)
	return mac.Sum(nil)
}

// readCacheEntry returns an entry's chunk bytes; a disk entry must carry this user's MAC for the canonical source path.
func readCacheEntry(path, canonical string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	if bundleCacheRoot != "" {
		return data, true
	}
	key := cacheKey(bytecodeCacheRoot())
	if key == nil || len(data) < sha256.Size {
		return nil, false
	}
	body, tag := data[:len(data)-sha256.Size], data[len(data)-sha256.Size:]
	if !hmac.Equal(tag, cacheMAC(key, canonical, body)) {
		return nil, false
	}
	return body, true
}

func writeCacheEntry(path, canonical string, chunk []byte) {
	data := chunk
	if bundleCacheRoot == "" {
		key := cacheKey(bytecodeCacheRoot())
		if key == nil {
			return
		}
		data = append(append([]byte(nil), chunk...), cacheMAC(key, canonical, chunk)...)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "entry-*")
	if err != nil {
		return
	}
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil || os.Rename(tmp.Name(), path) != nil {
		_ = os.Remove(tmp.Name())
		return
	}
	if bundleCacheRoot == "" {
		limitBytecodeCache(bytecodeCacheRoot(), int64(len(data)), bytecodeCacheLimit(), time.Now())
	}
}
