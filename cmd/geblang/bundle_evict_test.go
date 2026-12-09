package main

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"geblang/internal/filelock"
	"geblang/internal/tmpenv"
)

func bundleName(seed string) string {
	return bundleDirPrefix + strings.Repeat(seed, 64/len(seed))
}

// makeBundleDir creates an extraction dir whose lock file was last used age ago.
func makeBundleDir(t *testing.T, root, name string, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(dir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "src", "main.gb"), []byte("module main;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(dir, bundleLockName)
	if err := os.WriteFile(lock, []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(lock, when, when); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestIsBundleDirName(t *testing.T) {
	cases := map[string]bool{
		bundleName("a1"): true,
		bundleName("0f"): true,
		bundleName("A1"): false,
		bundleName("g1"): false,
		bundleDirPrefix + strings.Repeat("a", 63): false,
		bundleDirPrefix + strings.Repeat("a", 65): false,
		"geblang-test-run-123":                    false,
		"xgeblang-" + strings.Repeat("a", 64):     false,
		bundleName("a1") + "-0123456789abcdef":    true,
		bundleName("a1") + "-0123456789ABCDEF":    false,
		bundleName("a1") + "-0123456789abcde":     false,
		bundleName("a1") + "_0123456789abcdef":    false,
	}
	for name, want := range cases {
		if got := isBundleDirName(name); got != want {
			t.Errorf("isBundleDirName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestEvictStaleBundleDirs(t *testing.T) {
	root := t.TempDir()
	old := 40 * 24 * time.Hour
	stale := makeBundleDir(t, root, bundleName("a1"), old)
	recent := makeBundleDir(t, root, bundleName("b2"), 24*time.Hour)
	own := makeBundleDir(t, root, bundleName("c3"), old)
	locked := makeBundleDir(t, root, bundleName("d4"), old)
	upper := makeBundleDir(t, root, bundleName("E5"), old)
	short := makeBundleDir(t, root, bundleDirPrefix+strings.Repeat("a", 63), old)
	other := makeBundleDir(t, root, "geblang-cache-dir", old)
	legacy := filepath.Join(root, bundleName("f6"))
	if err := os.Mkdir(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	ancient := time.Now().Add(-old)
	if err := os.Chtimes(legacy, ancient, ancient); err != nil {
		t.Fatal(err)
	}
	plainFile := filepath.Join(root, bundleName("07"))
	if err := os.WriteFile(plainFile, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	holder, err := os.Open(filepath.Join(locked, bundleLockName))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if ok, err := filelock.Lock(holder, false, true); !ok || err != nil {
		t.Fatalf("shared lock: %v %v", ok, err)
	}

	if got := evictStaleBundleDirs(root, filepath.Base(own), "", time.Now()); got != 1 {
		t.Fatalf("evicted %d dirs, want 1", got)
	}
	if exists(stale) {
		t.Fatal("stale unlocked dir survived")
	}
	for _, kept := range []string{recent, own, locked, upper, short, other, legacy, plainFile} {
		if !exists(kept) {
			t.Fatalf("%s was removed", filepath.Base(kept))
		}
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".geblang-evict-") {
			t.Fatalf("eviction left %s behind", entry.Name())
		}
	}

	holder.Close()
	if got := evictStaleBundleDirs(root, filepath.Base(own), "", time.Now()); got != 1 || exists(locked) {
		t.Fatalf("released dir not evicted: %d", got)
	}
}

func TestHeldBundleDirIsNeverEvicted(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, bundleName("a1"))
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
	info, err := os.Stat(filepath.Join(dir, bundleLockName))
	if err != nil || time.Since(info.ModTime()) > time.Minute {
		t.Fatalf("lock file not marked used: %v %v", info, err)
	}
	if got := evictStaleBundleDirs(root, "", "", time.Now().Add(60*24*time.Hour)); got != 0 || !exists(dir) {
		t.Fatalf("a held dir was evicted (%d)", got)
	}
}

func buildBundledApp(t *testing.T, bin, name, source string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.gb"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, name)
	if built, err := exec.Command(bin, "build", "--entry", "main", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	return out
}

func bundleDirsIn(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if isBundleDirName(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	return names
}

func TestBuiltBinaryEvictsStaleExtractions(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	app := buildBundledApp(t, bin, "hello", "module main;\nimport io;\nexport func main(): int { io.println(\"hi\"); return 0; }\n")
	tmp := t.TempDir()
	stale := makeBundleDir(t, tmp, bundleName("a1"), 40*24*time.Hour)
	for i := 0; i < 2; i++ {
		cmd := exec.Command(app)
		cmd.Dir = t.TempDir()
		cmd.Env = tmpenv.With(os.Environ(), tmp)
		if got, err := cmd.CombinedOutput(); err != nil || string(got) != "hi\n" {
			t.Fatalf("run %d: %v %q", i, err, got)
		}
	}
	if exists(stale) {
		t.Fatal("stale extraction survived a run")
	}
	dirs := bundleDirsIn(t, tmp)
	if len(dirs) != 1 {
		t.Fatalf("want exactly one extraction dir, got %v", dirs)
	}
	if !exists(filepath.Join(tmp, dirs[0], bundleLockName)) {
		t.Fatal("extraction dir has no lock file")
	}
}

// A long-running instance keeps its extraction even once its last-use mark is older than the idle limit.
func TestBuiltBinaryKeepsRunningInstanceExtraction(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	server := buildBundledApp(t, bin, "server", "module main;\nimport io;\nexport func main(): int {\n    io.println(\"ready\");\n    let line = io.readLine(io.stdin());\n    io.println(\"got ${line}\");\n    return 0;\n}\n")
	other := buildBundledApp(t, bin, "other", "module main;\nimport io;\nexport func main(): int { io.println(\"other\"); return 0; }\n")
	tmp := t.TempDir()
	env := tmpenv.With(os.Environ(), tmp)

	cmd := exec.Command(server)
	cmd.Dir = t.TempDir()
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	reader := bufio.NewReader(stdout)
	if line, err := reader.ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatalf("server start: %q %v", line, err)
	}
	dirs := bundleDirsIn(t, tmp)
	if len(dirs) != 1 {
		t.Fatalf("server extraction: %v", dirs)
	}
	serverDir := filepath.Join(tmp, dirs[0])
	ancient := time.Now().Add(-90 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(serverDir, bundleLockName), ancient, ancient); err != nil {
		t.Fatal(err)
	}

	run := exec.Command(other)
	run.Dir = t.TempDir()
	run.Env = env
	if got, err := run.CombinedOutput(); err != nil || string(got) != "other\n" {
		t.Fatalf("other run: %v %q", err, got)
	}
	if !exists(filepath.Join(serverDir, "src")) {
		t.Fatal("running instance's extraction was evicted")
	}

	if _, err := io.WriteString(stdin, "ping\n"); err != nil {
		t.Fatal(err)
	}
	stdin.Close()
	rest, _ := io.ReadAll(reader)
	if err := cmd.Wait(); err != nil || string(rest) != "got ping\n" {
		t.Fatalf("server finish: %v %q", err, rest)
	}

	run = exec.Command(other)
	run.Dir = t.TempDir()
	run.Env = env
	if got, err := run.CombinedOutput(); err != nil || string(got) != "other\n" {
		t.Fatalf("other rerun: %v %q", err, got)
	}
	if exists(serverDir) {
		t.Fatal("idle extraction survived once its instance exited")
	}
}
