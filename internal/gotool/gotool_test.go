package gotool

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const wanted = "go1.27.4"

// TestMain lets a copy of the test binary named go stand in for a Go command, answering from the VERSION file of its folder.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if name == "go" && len(os.Args) > 1 && os.Args[1] == "env" {
		self, _ := os.Executable()
		root := filepath.Dir(filepath.Dir(self))
		release, err := os.ReadFile(filepath.Join(root, "VERSION"))
		if err != nil {
			os.Exit(1)
		}
		fmt.Printf("%s\n%s\n", release, root)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func goFiles(t *testing.T, release string) map[string][]byte {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{
		"go/VERSION":                           []byte(release),
		"go/src/runtime/runtime.go":            []byte("package runtime"),
		"go/bin/" + filepath.Base(command("")): binary,
	}
}

func fakeGo(t *testing.T, parent, release string) string {
	t.Helper()
	for name, data := range goFiles(t, release) {
		target := filepath.Join(parent, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(parent, "go")
}

// emptyComputer hides every Go installation of the computer running the test, except those in fixed system folders.
func emptyComputer(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"PATH", "GOPATH", "GOMODCACHE", "ProgramFiles", "ProgramW6432", EnvPath} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func tarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zipped := gzip.NewWriter(&out)
	writer := tar.NewWriter(zipped)
	for name, data := range files {
		if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(writer.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func zipFile(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := zip.NewWriter(&out)
	for name, data := range files {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		entry, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// downloadSite serves archive as the release's file, listed with the checksum of listed.
func downloadSite(t *testing.T, filename string, archive, listed []byte) Installer {
	t.Helper()
	sum := sha256.Sum256(listed)
	list := []map[string]any{{"version": wanted, "files": []releaseFile{
		{Filename: "other", OS: "plan9", Arch: "mips", SHA256: "00", Size: 1, Kind: "archive"},
		{Filename: filename, OS: runtime.GOOS, Arch: runtime.GOARCH, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(listed)), Kind: "archive"},
	}}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/"+filename {
			_, _ = w.Write(archive)
			return
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	t.Cleanup(server.Close)
	return Installer{URL: server.URL + "/", Dir: filepath.Join(t.TempDir(), "go"), Client: server.Client()}
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("left behind: %v", entries)
	}
}

func TestInstall_OfficialArchive_IsFoundAfterwards(t *testing.T) {
	for _, format := range []string{".tar.gz", ".zip"} {
		t.Run(format, func(t *testing.T) {
			emptyComputer(t)
			pack := map[string]func(*testing.T, map[string][]byte) []byte{".tar.gz": tarGz, ".zip": zipFile}[format]
			archive := pack(t, goFiles(t, wanted))
			site := downloadSite(t, wanted+format, archive, archive)
			var done, total int64
			site.Progress = func(d, all int64) { done, total = d, all }

			root, err := site.Install(context.Background(), wanted)
			found, _ := Find(wanted, site.Dir)

			if err != nil || root != filepath.Join(site.Dir, wanted) {
				t.Fatalf("installed in %q: %v", root, err)
			}
			if found == nil || found.Path != command(root) || found.Version != wanted {
				t.Fatalf("found %+v", found)
			}
			if done != int64(len(archive)) || total != done {
				t.Fatalf("progress ended at %d of %d", done, total)
			}
			if entries, _ := os.ReadDir(site.Dir); len(entries) != 1 {
				t.Fatalf("temporary files left: %v", entries)
			}
		})
	}
}

func TestInstall_BrokenEarlierInstall_IsReplaced(t *testing.T) {
	emptyComputer(t)
	archive := tarGz(t, goFiles(t, wanted))
	site := downloadSite(t, wanted+".tar.gz", archive, archive)
	if err := os.MkdirAll(filepath.Join(site.Dir, wanted, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := site.Install(context.Background(), wanted)

	if found, _ := Find(wanted, site.Dir); err != nil || found == nil {
		t.Fatalf("found %v: %v", found, err)
	}
}

func TestInstall_RejectedDownload_InstallsNothing(t *testing.T) {
	good := tarGz(t, goFiles(t, wanted))
	outside := goFiles(t, wanted)
	outside["../escaped"] = []byte("x")
	cases := map[string]struct {
		archive, listed []byte
		want            string
	}{
		"changed content":    {append([]byte{0}, good[1:]...), good, "does not match its published checksum"},
		"cut short":          {good[:len(good)/2], good, "does not match its published checksum"},
		"longer than listed": {append(good[:len(good):len(good)], 1), good, "does not match its published checksum"},
		"path outside":       {tarGz(t, outside), nil, `unexpected entry "../escaped"`},
		"older than named":   {tarGz(t, goFiles(t, "go1.20")), nil, "is too old"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if c.listed == nil {
				c.listed = c.archive
			}
			site := downloadSite(t, wanted+".tar.gz", c.archive, c.listed)

			_, err := site.Install(context.Background(), wanted)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
			assertEmptyDir(t, site.Dir)
		})
	}
}

func TestInstall_Interrupted_InstallsNothing(t *testing.T) {
	archive := tarGz(t, goFiles(t, wanted))
	site := downloadSite(t, wanted+".tar.gz", archive, archive)
	ctx, cancel := context.WithCancel(context.Background())
	site.Progress = func(int64, int64) { cancel() }

	_, err := site.Install(ctx, wanted)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the interruption", err)
	}
	assertEmptyDir(t, site.Dir)
}

func TestInstall_ReleaseWithoutDownload_SaysSo(t *testing.T) {
	site := downloadSite(t, "file.tar.gz", nil, nil)

	_, err := site.Install(context.Background(), "go1.99")

	if !errors.Is(err, ErrNoRelease) {
		t.Fatalf("got %v", err)
	}
}

func TestFind_OldGoOnPath_UsesANewerOneGoDownloaded(t *testing.T) {
	home := emptyComputer(t)
	old := fakeGo(t, t.TempDir(), "go1.22.2")
	t.Setenv("PATH", filepath.Join(old, "bin"))
	cache := filepath.Join(home, "go", "pkg", "mod", "golang.org")
	platform := "." + runtime.GOOS + "-" + runtime.GOARCH
	for _, release := range []string{"go1.26.12", "go1.27.10", "go1.27.4"} {
		unpacked := fakeGo(t, t.TempDir(), release)
		if err := os.MkdirAll(cache, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(filepath.Join(cache, "toolchain@v0.0.1-"+release+platform), os.DirFS(unpacked)); err != nil {
			t.Fatal(err)
		}
	}

	found, rejected := Find(wanted, "")

	if found == nil || found.Version != "go1.27.10" {
		t.Fatalf("found %+v, want the newest", found)
	}
	if len(rejected) == 0 || rejected[0].Version != "go1.22.2" || rejected[0].Problem != "is too old" {
		t.Fatalf("rejected %+v", rejected)
	}
}

func TestFind_ChosenGo_IsTheOnlyOneConsidered(t *testing.T) {
	cases := map[string]struct{ release, problem string }{
		"suitable": {"go1.28", ""},
		"old":      {"go1.21", "is too old"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			emptyComputer(t)
			t.Setenv("PATH", filepath.Join(fakeGo(t, t.TempDir(), wanted), "bin"))
			chosen := command(fakeGo(t, t.TempDir(), c.release))
			t.Setenv(EnvPath, chosen)

			found, rejected := Find(wanted, "")

			if c.problem == "" {
				if found == nil || found.Path != chosen {
					t.Fatalf("found %+v", found)
				}
				return
			}
			if found != nil || len(rejected) != 1 || rejected[0].Problem != c.problem {
				t.Fatalf("found %+v, rejected %+v", found, rejected)
			}
		})
	}
}

func TestFind_GoWithoutItsSource_IsRejected(t *testing.T) {
	emptyComputer(t)
	root := fakeGo(t, t.TempDir(), wanted)
	if err := os.RemoveAll(filepath.Join(root, "src")); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvPath, command(root))

	found, rejected := Find(wanted, "")

	if found != nil || len(rejected) != 1 || rejected[0].Problem != "has no standard library source" {
		t.Fatalf("found %+v, rejected %+v", found, rejected)
	}
}
