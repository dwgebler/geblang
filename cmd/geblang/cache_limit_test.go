package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var cacheEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// cacheFile writes size bytes at name in root, last changed age hours after cacheEpoch.
func cacheFile(t *testing.T, root, name string, size, age int) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	at := cacheEpoch.Add(time.Duration(age) * time.Hour)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
	return path
}

func cacheEntry(n int) string { return fmt.Sprintf("%064x.gbc", n) }

func remaining(paths ...string) string {
	var out strings.Builder
	for i, path := range paths {
		if _, err := os.Lstat(path); err == nil {
			fmt.Fprint(&out, i)
		}
	}
	return out.String()
}

func TestTrimBytecodeCache_RemovesTheOldestEntriesOfEveryBuildFirst(t *testing.T) {
	for _, tc := range []struct {
		limit int64
		want  string
	}{{400, "0123"}, {399, "023"}, {250, "03"}, {100, "3"}} {
		root := t.TempDir()
		paths := []string{
			cacheFile(t, root, "1.54.0-aa/"+cacheEntry(1), 100, 3),
			cacheFile(t, root, "1.54.0-aa/"+cacheEntry(2), 100, 1),
			cacheFile(t, root, "1.55.0-bb/"+cacheEntry(3), 100, 2),
			cacheFile(t, root, "1.55.0-bb/"+cacheEntry(4), 100, 4),
		}

		trimBytecodeCache(root, tc.limit)

		if got := remaining(paths...); got != tc.want {
			t.Errorf("limit %d keeps %s, want %s", tc.limit, got, tc.want)
		}
	}
}

func TestTrimBytecodeCache_TouchesOnlyItsOwnEntries(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := cacheFile(t, outside, cacheEntry(1), 100, 0)
	kept := []string{
		target,
		cacheFile(t, root, "key", 32, 0),
		cacheFile(t, root, cacheEntry(2), 100, 0),
		cacheFile(t, root, "notes/"+cacheEntry(3), 100, 0),
		cacheFile(t, root, "1.55.0-aa/readme.txt", 100, 0),
		cacheFile(t, root, "1.55.0-aa/mine.gbc", 100, 0),
		cacheFile(t, root, "1.55.0-aa/deeper/"+cacheEntry(4), 100, 0),
		filepath.Join(root, "1.55.0-aa", cacheEntry(5)),
		filepath.Join(root, "1.55.0-link"),
	}
	if err := os.Symlink(target, kept[7]); err != nil {
		t.Skip("symbolic links are not available:", err)
	}
	if err := os.Symlink(outside, kept[8]); err != nil {
		t.Fatal(err)
	}
	own := cacheFile(t, root, "1.55.0-aa/"+cacheEntry(6), 100, 1)

	trimBytecodeCache(root, 1)

	if got := remaining(append(kept, own)...); got != "012345678" {
		t.Fatalf("kept %s, want 012345678", got)
	}
}

func TestLimitBytecodeCache_MeasuresOnlyWhenDue(t *testing.T) {
	const limit = 800
	now := cacheEpoch.Add(100 * time.Hour)
	for _, tc := range []struct {
		name string
		// checked is hours since the last measurement; negative means never.
		checked float64
		wrote   int64
		limit   int64
		trims   bool
	}{
		{"never measured", -1, 1, limit, true},
		{"measured just now", 0.5, 1, limit, false},
		{"measured over an hour ago", 1.5, 1, limit, true},
		{"measured in the future", -50, 1, limit, true},
		{"much written since", 0.5, limit / 8, limit, true},
		{"limit off", 1.5, limit, 0, false},
	} {
		root := t.TempDir()
		old := cacheFile(t, root, "1.55.0-aa/"+cacheEntry(1), 500, 1)
		recent := cacheFile(t, root, "1.55.0-aa/"+cacheEntry(2), 500, 2)
		marker := filepath.Join(root, cacheCheckMarker)
		if tc.checked != -1 {
			cacheFile(t, root, cacheCheckMarker, 0, 0)
			at := now.Add(-time.Duration(tc.checked * float64(time.Hour)))
			if err := os.Chtimes(marker, at, at); err != nil {
				t.Fatal(err)
			}
		}
		cacheBytesWritten.Store(0)

		limitBytecodeCache(root, tc.wrote, tc.limit, now)

		want := "01"
		if tc.trims {
			want = "1"
			if info, err := os.Stat(marker); err != nil || !info.ModTime().Equal(now) {
				t.Errorf("%s: the measurement was not recorded: %v", tc.name, err)
			}
		}
		if got := remaining(old, recent); got != want {
			t.Errorf("%s: kept %s, want %s", tc.name, got, want)
		}
	}
	cacheBytesWritten.Store(0)
}

func TestLimitBytecodeCache_LeavesALinkInTheMarkersPlace(t *testing.T) {
	root := t.TempDir()
	target := cacheFile(t, t.TempDir(), "other", 1, 0)
	entry := cacheFile(t, root, "1.55.0-aa/"+cacheEntry(1), 500, 1)
	if err := os.Symlink(target, filepath.Join(root, cacheCheckMarker)); err != nil {
		t.Skip("symbolic links are not available:", err)
	}

	limitBytecodeCache(root, 500, 100, cacheEpoch.Add(time.Hour))

	if info, err := os.Stat(target); err != nil || !info.ModTime().Equal(cacheEpoch) || remaining(entry) != "0" {
		t.Fatalf("the linked file changed: %v %v", info, err)
	}
}

func TestBytecodeCacheLimit_ReadsTheSetting(t *testing.T) {
	for value, want := range map[string]int64{"": 512 << 20, "64": 64 << 20, "0": 0, "off": 0, "OFF": 0, "false": 0, "lots": 512 << 20, "-1": 512 << 20} {
		t.Setenv("GEBLANG_CACHE_LIMIT_MB", value)

		got := bytecodeCacheLimit()

		if got != want {
			t.Errorf("%q: got %d, want %d", value, got, want)
		}
	}
}

func TestCacheLimit_RunsTrimOldBuildsAndKeepWorking(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := isolatedBytecodeCache(t)
	t.Setenv("GEBLANG_CACHE_LIMIT_MB", "1")
	for _, dir := range []string{filepath.Dir(root), root} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	old := cacheFile(t, root, "1.0.0-aa/"+cacheEntry(1), 1<<20, 0)
	foreign := cacheFile(t, root, "1.0.0-aa/notes.txt", 1<<20, 0)
	work := writeProject(t, map[string]string{
		"helper.gb": "module helper;\nexport func hi(): string { return \"hi\"; }\n",
		"main.gb":   "import helper;\nimport io;\nio.println(helper.hi());\n",
	})

	first := outputIn(work, os.Environ(), bin, "main.gb")
	second := outputIn(work, os.Environ(), bin, "main.gb")
	stats := outputIn(work, os.Environ(), bin, "cache", "stats")

	if first != "hi\n" || second != "hi\n" || remaining(old, foreign) != "1" {
		t.Fatalf("first %q, second %q, left %s of the old entry and the foreign file", first, second, remaining(old, foreign))
	}
	if !strings.Contains(stats, "files: 2\n") || !strings.HasSuffix(stats, "limit: 1048576\n") {
		t.Fatalf("stats:\n%s", stats)
	}
}

func TestCacheLimit_ProgramsStartedTogetherAllRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := isolatedBytecodeCache(t)
	t.Setenv("GEBLANG_CACHE_LIMIT_MB", "1")
	files := map[string]string{}
	const programs = 6
	for i := range programs {
		files[fmt.Sprintf("m%d.gb", i)] = fmt.Sprintf("module m%d;\nexport func n(): int { return %d; }\n", i, i)
		files[fmt.Sprintf("main%d.gb", i)] = fmt.Sprintf("import m%d;\nimport io;\nio.println(m%d.n());\n", i, i)
	}
	work := writeProject(t, files)
	if out := outputIn(work, os.Environ(), bin, "main0.gb"); out != "0\n" {
		t.Fatal(out)
	}
	for i := range 200 {
		cacheFile(t, root, "1.0.0-aa/"+cacheEntry(i), 64<<10, i)
	}
	if err := os.Remove(filepath.Join(root, cacheCheckMarker)); err != nil {
		t.Fatal(err)
	}
	outputs := make([]string, programs)
	var wg sync.WaitGroup
	for i := range programs {
		wg.Go(func() {
			cmd := exec.Command(bin, fmt.Sprintf("main%d.gb", i))
			cmd.Dir = work
			out, _ := cmd.CombinedOutput()
			outputs[i] = string(out)
		})
	}
	wg.Wait()

	_, total := bytecodeCacheEntries(root)
	for i, out := range outputs {
		if out != fmt.Sprintf("%d\n", i) {
			t.Errorf("program %d printed %q", i, out)
		}
	}
	if total > 2<<20 {
		t.Errorf("%d bytes left in the cache, limit 1 MB", total)
	}
}

func TestTrimBytecodeCache_ConcurrentWritersAndTrimmersLeaveACacheWithinTheLimit(t *testing.T) {
	root := t.TempDir()
	for i := range 100 {
		cacheFile(t, root, "1.55.0-aa/"+cacheEntry(i), 100, i)
	}
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 50 {
				// Writers replace entries the trimmers are removing.
				path := filepath.Join(root, "1.55.0-aa", cacheEntry(i))
				tmp := fmt.Sprintf("%s.%d", path, w)
				if os.WriteFile(tmp, make([]byte, 100), 0o600) != nil || os.Rename(tmp, path) != nil {
					t.Error("a writer failed")
				}
				trimBytecodeCache(root, 1000)
			}
		})
	}
	wg.Wait()

	trimBytecodeCache(root, 1000)

	if entries, total := bytecodeCacheEntries(root); total > 1000 || len(entries) == 0 {
		t.Fatalf("%d entries, %d bytes, want at most 1000 bytes", len(entries), total)
	}
}
