// Package enginesrc carries Geblang's own Go source, attached to the end of the geblang executable, for native builds.
package enginesrc

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"geblang/internal/privdir"
)

const (
	magic       = "GEBS"
	trailerSize = 8 + len(magic)
	workPrefix  = ".unpacking-"
	idleLimit   = 30 * 24 * time.Hour
)

// Targets are the platforms the source covers.
var Targets = []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64", "windows/arm64"}

// ErrNotAttached means the executable carries no source.
var ErrNotAttached = errors.New("no source is attached")

func attachedSize(r io.ReaderAt, size int64) (int64, error) {
	if size < int64(trailerSize) {
		return 0, ErrNotAttached
	}
	trailer := make([]byte, trailerSize)
	if _, err := r.ReadAt(trailer, size-int64(trailerSize)); err != nil {
		return 0, err
	}
	if string(trailer[8:]) != magic {
		return 0, ErrNotAttached
	}
	length := binary.LittleEndian.Uint64(trailer)
	if length == 0 || length > uint64(size-int64(trailerSize)) {
		return 0, fmt.Errorf("the attached source has an invalid size of %d bytes", length)
	}
	return int64(length), nil
}

// Detach returns the executable without any attached source.
func Detach(executable []byte) []byte {
	length, err := attachedSize(bytes.NewReader(executable), int64(len(executable)))
	if err != nil {
		return executable
	}
	return executable[:int64(len(executable))-int64(trailerSize)-length]
}

// Attach puts archive at the end of the executable at path, replacing any source already there. It swaps in a new file, so the executable may be running.
func Attach(path string, archive []byte) error {
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	wanted := slices.Concat(Detach(current), archive, binary.LittleEndian.AppendUint64(nil, uint64(len(archive))), []byte(magic))
	if bytes.Equal(wanted, current) {
		return nil
	}
	next, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	_, err = next.Write(wanted)
	if err := errors.Join(err, next.Close(), os.Chmod(next.Name(), info.Mode().Perm())); err != nil {
		return err
	}
	return os.Rename(next.Name(), path)
}

// Read returns the archive attached to the executable at path, or ErrNotAttached.
func Read(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	length, err := attachedSize(file, info.Size())
	if err != nil {
		return nil, err
	}
	archive := make([]byte, length)
	_, err = file.ReadAt(archive, info.Size()-int64(trailerSize)-length)
	return archive, err
}

// Unpack writes the archive to a folder of its own under root, once per archive, and returns that folder.
func Unpack(ctx context.Context, root string, archive []byte) (string, error) {
	sum := sha256.Sum256(archive)
	dir := filepath.Join(root, hex.EncodeToString(sum[:8]))
	now := time.Now()
	// The folder's time records its last use.
	if os.Chtimes(dir, now, now) == nil {
		return dir, nil
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	removeStale(root, now)
	work, err := os.MkdirTemp(root, workPrefix)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	if err := unzip(ctx, archive, work); err != nil {
		return "", fmt.Errorf("unpack the Geblang source: %w", err)
	}
	if err := privdir.MoveDir(ctx, work, dir); err != nil {
		if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
			return "", err
		}
	}
	return dir, nil
}

var unpackedName = regexp.MustCompile(`^(?:[0-9a-f]{16}|\.unpacking-[0-9]+)$`)

func removeStale(root string, now time.Time) {
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && info.IsDir() && unpackedName.MatchString(entry.Name()) && now.Sub(info.ModTime()) > idleLimit {
			_ = os.RemoveAll(filepath.Join(root, entry.Name()))
		}
	}
}

func unzip(ctx context.Context, archive []byte, dir string) error {
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return err
	}
	for _, entry := range reader.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.FromSlash(entry.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("unexpected path %q", entry.Name)
		}
		if err := writeFile(filepath.Join(dir, name), entry); err != nil {
			return err
		}
	}
	return nil
}

func writeFile(path string, entry *zip.File) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	body, err := entry.Open()
	if err != nil {
		return err
	}
	defer body.Close()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, body)
	return errors.Join(err, file.Close())
}
