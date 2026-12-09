package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"geblang/internal/filelock"
	"geblang/internal/tmpenv"
)

func writeLockOwner(t *testing.T, dir, content string) {
	t.Helper()
	lock := filepath.Join(dir, bundleLockName)
	if err := os.WriteFile(lock, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEvictStaleBundleDirs_SameOwnerIsEvictedRegardlessOfAge(t *testing.T) {
	root := t.TempDir()
	owner := "/opt/apps/geiger"
	own := makeBundleDir(t, root, bundleName("a1"), 0)
	sameOwner := makeBundleDir(t, root, bundleName("b2"), 0)
	writeLockOwner(t, sameOwner, owner+"\n")
	overwritten := makeBundleDir(t, root, bundleName("c3"), 0)
	writeLockOwner(t, overwritten, owner+"\nleftover-from-a-longer-path\n")
	otherOwner := makeBundleDir(t, root, bundleName("d4"), 0)
	writeLockOwner(t, otherOwner, "/opt/apps/other\n")
	prefixOwner := makeBundleDir(t, root, bundleName("e5"), 0)
	writeLockOwner(t, prefixOwner, owner+"-v2\n")
	unrecorded := makeBundleDir(t, root, bundleName("f6"), 0)
	running := makeBundleDir(t, root, bundleName("07"), 0)
	writeLockOwner(t, running, owner+"\n")
	holder, err := os.Open(filepath.Join(running, bundleLockName))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if ok, err := filelock.Lock(holder, false, true); !ok || err != nil {
		t.Fatalf("shared lock: %v %v", ok, err)
	}

	got := evictStaleBundleDirs(root, filepath.Base(own), owner, time.Now())

	if got != 2 || exists(sameOwner) || exists(overwritten) {
		t.Fatalf("evicted %d, want the two unlocked same-owner dirs", got)
	}
	for _, kept := range []string{own, otherOwner, prefixOwner, unrecorded, running} {
		if !exists(kept) {
			t.Fatalf("%s was removed", filepath.Base(kept))
		}
	}
}

func TestEvictStaleBundleDirs_EmptyOwnerMatchesNothing(t *testing.T) {
	root := t.TempDir()
	unrecorded := makeBundleDir(t, root, bundleName("a1"), 0)

	got := evictStaleBundleDirs(root, "", "", time.Now())

	if got != 0 || !exists(unrecorded) {
		t.Fatalf("an unrecorded recent dir was evicted (%d)", got)
	}
}

func TestHoldBundleDir_RecordsTheRunningBinary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), bundleName("a1"))
	extract := func() error { return os.MkdirAll(filepath.Join(dir, "src"), 0o755) }

	if err := holdBundleDir(dir, extract); err != nil {
		t.Fatal(err)
	}
	held := bundleDirLock
	bundleDirLock = nil
	if held == nil {
		t.Fatal("holdBundleDir took no lock")
	}
	defer held.Close()

	if got := lockOwner(held); got == "" || got != bundleOwner() {
		t.Fatalf("lock records %q, want %q", got, bundleOwner())
	}
}

func TestBuiltBinaryRebuiltInPlaceEvictsItsPreviousExtraction(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	appDir := t.TempDir()
	app := filepath.Join(appDir, "tool")
	elsewhere := buildBundledApp(t, bin, "elsewhere", "module main;\nimport io;\nexport func main(): int { io.println(\"elsewhere\"); return 0; }\n")
	tmp := t.TempDir()
	run := func(path, want string) {
		t.Helper()
		cmd := exec.Command(path)
		cmd.Dir = t.TempDir()
		cmd.Env = tmpenv.With(os.Environ(), tmp)
		if got, err := cmd.CombinedOutput(); err != nil || string(got) != want {
			t.Fatalf("run %s: %v %q", path, err, got)
		}
	}
	build := func(version string) {
		t.Helper()
		src := "module main;\nimport io;\nexport func main(): int { io.println(\"" + version + "\"); return 0; }\n"
		if err := os.WriteFile(filepath.Join(appDir, "main.gb"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(bin, "build", "--entry", "main", "--out", app, appDir).CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", version, err, out)
		}
	}
	build("v1")
	run(app, "v1\n")
	run(elsewhere, "elsewhere\n")
	if dirs := bundleDirsIn(t, tmp); len(dirs) != 2 {
		t.Fatalf("want the v1 and elsewhere extractions, got %v", dirs)
	}

	build("v2")
	run(app, "v2\n")

	if dirs := bundleDirsIn(t, tmp); len(dirs) != 2 {
		t.Fatalf("want the v2 and elsewhere extractions after the rebuild, got %v", dirs)
	}
	run(elsewhere, "elsewhere\n")
	if dirs := bundleDirsIn(t, tmp); len(dirs) != 2 {
		t.Fatalf("another binary's run removed an extraction it does not own: %v", dirs)
	}
}
