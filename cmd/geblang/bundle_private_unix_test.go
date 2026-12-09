//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"geblang/internal/tmpenv"
)

const helloApp = "module main;\nimport io;\nexport func main(): int { io.println(\"hi\"); return 0; }\n"

// plantedSource is what another user would put in a predictable extraction dir.
const plantedSource = "module main;\nimport io;\nexport func main(): int { io.println(\"planted\"); return 0; }\n"

func runBundledApp(t *testing.T, app, tmp string) {
	t.Helper()
	cmd := exec.Command(app)
	cmd.Dir = t.TempDir()
	cmd.Env = tmpenv.With(os.Environ(), tmp)
	if got, err := cmd.CombinedOutput(); err != nil || string(got) != "hi\n" {
		t.Fatalf("run: %v %q", err, got)
	}
}

func writePlantedBundle(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.gb"), []byte(plantedSource), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuiltBinaryReusesItsPrivateExtraction(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := buildBundledApp(t, bin, "hello", helloApp)
	tmp := t.TempDir()
	runBundledApp(t, app, tmp)
	dirs := bundleDirsIn(t, tmp)
	if len(dirs) != 1 || len(dirs[0]) != len(bundleDirPrefix)+64 {
		t.Fatalf("want one shared extraction, got %v", dirs)
	}
	shared := filepath.Join(tmp, dirs[0])
	info, err := os.Lstat(shared)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("extraction dir mode: %v %v", info, err)
	}
	marker := filepath.Join(shared, "reuse-marker")
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runBundledApp(t, app, tmp)
	if !exists(marker) {
		t.Fatal("a private extraction was not reused")
	}
	if got := bundleDirsIn(t, tmp); len(got) != 1 {
		t.Fatalf("reuse created another extraction: %v", got)
	}
}

func TestBuiltBinaryDoesNotTrustAPlantedExtractionPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := buildBundledApp(t, bin, "hello", helloApp)
	probe := t.TempDir()
	runBundledApp(t, app, probe)
	name := bundleDirsIn(t, probe)[0]

	plants := map[string]func(t *testing.T, path string){
		"other-writable dir": func(t *testing.T, path string) {
			writePlantedBundle(t, path)
			if err := os.Chmod(path, 0o777); err != nil {
				t.Fatal(err)
			}
		},
		"group-writable dir": func(t *testing.T, path string) {
			writePlantedBundle(t, path)
			if err := os.Chmod(path, 0o770); err != nil {
				t.Fatal(err)
			}
		},
		"symlink to a dir": func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "planted")
			writePlantedBundle(t, target)
			if err := os.Chmod(target, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		},
		"dangling symlink": func(t *testing.T, path string) {
			if err := os.Symlink(filepath.Join(t.TempDir(), "missing"), path); err != nil {
				t.Fatal(err)
			}
		},
		"regular file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("planted"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for label, plant := range plants {
		t.Run(label, func(t *testing.T) {
			tmp := t.TempDir()
			shared := filepath.Join(tmp, name)
			plant(t, shared)
			before, err := os.Lstat(shared)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				runBundledApp(t, app, tmp)
			}
			after, err := os.Lstat(shared)
			if err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
				t.Fatalf("planted path was replaced or changed: %v", err)
			}
			entries, err := os.ReadDir(tmp)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if entry.Name() != name && strings.HasPrefix(entry.Name(), bundleDirPrefix) {
					t.Fatalf("fresh extraction %s was left behind", entry.Name())
				}
			}
		})
	}
}

func TestPrivateFallbackExtractionNamesAreEvictable(t *testing.T) {
	root := t.TempDir()
	old := 40 * 24 * time.Hour
	fallback := makeBundleDir(t, root, bundleName("a1")+"-0123456789abcdef", old)
	badSuffix := makeBundleDir(t, root, bundleName("b2")+"-0123", old)
	if got := evictStaleBundleDirs(root, "", "", time.Now()); got != 1 || exists(fallback) {
		t.Fatalf("stale fallback extraction not evicted (%d)", got)
	}
	if !exists(badSuffix) {
		t.Fatal("a dir with a foreign suffix was evicted")
	}
}
