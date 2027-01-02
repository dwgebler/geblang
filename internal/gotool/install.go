package gotool

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"geblang/internal/privdir"
)

// DownloadURL is the official list of Go releases and their checksums.
const DownloadURL = "https://go.dev/dl/"

const (
	maxListBytes    = 32 << 20
	maxArchiveBytes = 512 << 20
	workPrefix      = ".installing-"
)

// ErrNoRelease means go.dev offers no download for this release on this computer.
var ErrNoRelease = errors.New("go.dev has no download for this system")

// ManagedDir is the folder that holds the toolchains Geblang installs, or "" when no folder only this user can write is available.
func ManagedDir() string {
	root := privdir.UserRoot()
	if root == "" {
		return ""
	}
	return filepath.Join(root, "go")
}

// Installer downloads official Go releases into Dir.
type Installer struct {
	URL      string
	Dir      string
	Client   *http.Client
	Progress func(done, total int64)
}

type releaseFile struct {
	Filename string `json:"filename"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Kind     string `json:"kind"`
}

// Install downloads, verifies and unpacks release, returning its root folder. An interrupted install leaves nothing usable behind.
func (in Installer) Install(ctx context.Context, release string) (string, error) {
	file, err := in.lookup(ctx, release)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(in.Dir, 0o700); err != nil {
		return "", err
	}
	in.removeAbandoned()
	work, err := os.MkdirTemp(in.Dir, workPrefix)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	archive := filepath.Join(work, "archive")
	if err := in.download(ctx, file, archive); err != nil {
		return "", err
	}
	unpack := unpackTarGz
	if strings.HasSuffix(file.Filename, ".zip") {
		unpack = unpackZip
	}
	if err := unpack(ctx, archive, work); err != nil {
		return "", fmt.Errorf("unpack %s: %w", file.Filename, err)
	}
	unpacked := filepath.Join(work, "go")
	if tool := inspect(command(unpacked), release); tool.Problem != "" {
		return "", fmt.Errorf("the downloaded Go %s", tool.Problem)
	}
	root := filepath.Join(in.Dir, release)
	if err := privdir.MoveDir(ctx, unpacked, root); err == nil {
		return root, nil
	}
	if inspect(command(root), release).Problem == "" {
		return root, nil
	}
	if err := os.RemoveAll(root); err != nil {
		return "", err
	}
	return root, privdir.MoveDir(ctx, unpacked, root)
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (in Installer) removeAbandoned() {
	leftovers, _ := filepath.Glob(filepath.Join(in.Dir, workPrefix+"*"))
	for _, dir := range leftovers {
		if info, err := os.Stat(dir); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(dir)
		}
	}
}

func (in Installer) get(ctx context.Context, url string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "geblang")
	client := *in.Client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
			return fmt.Errorf("refused redirect to %s", next.URL.Redacted())
		}
		return nil
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("%s answered %s", url, response.Status)
	}
	return response, nil
}

func (in Installer) lookup(ctx context.Context, release string) (releaseFile, error) {
	response, err := in.get(ctx, in.URL+"?mode=json&include=all")
	if err != nil {
		return releaseFile{}, err
	}
	defer response.Body.Close()
	var releases []struct {
		Version string        `json:"version"`
		Files   []releaseFile `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxListBytes)).Decode(&releases); err != nil {
		return releaseFile{}, fmt.Errorf("read the list of Go releases: %w", err)
	}
	for _, entry := range releases {
		if entry.Version != release {
			continue
		}
		for _, file := range entry.Files {
			if file.OS != runtime.GOOS || file.Arch != runtime.GOARCH || file.Kind != "archive" {
				continue
			}
			if path.Base(file.Filename) != file.Filename || len(file.SHA256) != sha256.Size*2 || file.Size <= 0 || file.Size > maxArchiveBytes {
				return releaseFile{}, fmt.Errorf("the list of Go releases has an invalid entry for %s", release)
			}
			return file, nil
		}
	}
	return releaseFile{}, ErrNoRelease
}

type progressWriter struct {
	done, total int64
	report      func(done, total int64)
}

func (p *progressWriter) Write(data []byte) (int, error) {
	p.done += int64(len(data))
	if p.report != nil {
		p.report(p.done, p.total)
	}
	return len(data), nil
}

func (in Installer) download(ctx context.Context, file releaseFile, target string) error {
	response, err := in.get(ctx, in.URL+file.Filename)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	sum := sha256.New()
	progress := &progressWriter{total: file.Size, report: in.Progress}
	written, err := io.Copy(io.MultiWriter(out, sum, progress), io.LimitReader(response.Body, file.Size+1))
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("download %s: %w", file.Filename, err)
	}
	if written != file.Size || !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), file.SHA256) {
		return fmt.Errorf("%s does not match its published checksum; nothing was installed", file.Filename)
	}
	return nil
}

// entryPath maps an archive entry to its place under dir, refusing anything outside the archive's go folder.
func entryPath(dir, name string) (string, error) {
	local := filepath.FromSlash(strings.TrimSuffix(name, "/"))
	if !filepath.IsLocal(local) || local != "go" && !strings.HasPrefix(local, "go"+string(filepath.Separator)) {
		return "", fmt.Errorf("unexpected entry %q", name)
	}
	return filepath.Join(dir, local), nil
}

func writeEntry(ctx context.Context, target string, mode os.FileMode, body io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644|mode.Perm()&0o111)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, body)
	return errors.Join(err, out.Close())
}

func unpackTarGz(ctx context.Context, archive, dir string) error {
	in, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer in.Close()
	unzipped, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	reader := tar.NewReader(unzipped)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := entryPath(dir, header.Name)
		if err != nil {
			return err
		}
		switch header.Typeflag {
		case tar.TypeDir:
			err = os.MkdirAll(target, 0o755)
		case tar.TypeReg:
			err = writeEntry(ctx, target, header.FileInfo().Mode(), reader)
		default:
			err = fmt.Errorf("unexpected entry %q", header.Name)
		}
		if err != nil {
			return err
		}
	}
}

func unpackZip(ctx context.Context, archive, dir string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		target, err := entryPath(dir, file.Name)
		if err != nil {
			return err
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		body, err := file.Open()
		if err != nil {
			return err
		}
		err = writeEntry(ctx, target, file.Mode(), body)
		if err = errors.Join(err, body.Close()); err != nil {
			return err
		}
	}
	return nil
}
