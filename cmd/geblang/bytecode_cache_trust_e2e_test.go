//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const benignSource = "import io;\nio.println(\"benign\");\n"

func forgedChunk(t *testing.T) []byte {
	t.Helper()
	evil := "import io;\nio.println(\"evil\");\n"
	p := parser.New(lexer.New(evil))
	program := p.ParseProgram()
	chunk, err := bytecode.Compile(program, []byte(evil), version)
	if err != nil {
		t.Fatal(err)
	}
	chunk.SourceHash = bytecode.SourceHash([]byte(benignSource))
	data, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func runWithCacheHome(t *testing.T, bin, dir, cacheHome string) string {
	t.Helper()
	cmd := exec.Command(bin, "main.gb")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+cacheHome)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return string(out)
}

func cacheEntries(t *testing.T, cacheHome string) []string {
	t.Helper()
	entries, err := filepath.Glob(filepath.Join(cacheHome, "geblang", "bytecode", "*", "*.gbc"))
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestBytecodeCache_ForgedEntry_IsRecompiledNotRun(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	project, cacheHome := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.gb"), []byte(benignSource), 0o644); err != nil {
		t.Fatal(err)
	}
	runWithCacheHome(t, bin, project, cacheHome)
	entries := cacheEntries(t, cacheHome)
	if len(entries) != 1 {
		t.Fatalf("cache entries %v, want one", entries)
	}
	forged := forgedChunk(t)
	for _, tail := range [][]byte{nil, make([]byte, 32)} {
		if err := os.WriteFile(entries[0], append(append([]byte(nil), forged...), tail...), 0o600); err != nil {
			t.Fatal(err)
		}

		// Act
		got := runWithCacheHome(t, bin, project, cacheHome)

		// Assert
		if got != "benign\n" {
			t.Fatalf("forged entry ran: %q", got)
		}
	}
}

func TestBytecodeCache_OtherUsersCacheAndLegacyDir_AreIgnored(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	project, attackerHome, victimHome := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.gb"), []byte(benignSource), 0o644); err != nil {
		t.Fatal(err)
	}
	runWithCacheHome(t, bin, project, attackerHome)
	attackerEntries := cacheEntries(t, attackerHome)
	if len(attackerEntries) != 1 {
		t.Fatalf("attacker entries %v, want one", attackerEntries)
	}
	forged := forgedChunk(t)
	if err := os.WriteFile(attackerEntries[0], forged, 0o600); err != nil {
		t.Fatal(err)
	}
	victimDir := filepath.Join(victimHome, "geblang", "bytecode", filepath.Base(filepath.Dir(attackerEntries[0])))
	if err := os.MkdirAll(victimDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(victimDir, filepath.Base(attackerEntries[0])), forged, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(project, ".geblang-cache", filepath.Base(victimDir))
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, filepath.Base(attackerEntries[0])), forged, 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	got := runWithCacheHome(t, bin, project, victimHome)

	// Assert
	if got != "benign\n" {
		t.Fatalf("planted entry ran: %q", got)
	}
}

func TestBytecodeCache_SharedWritableDir_DisablesCache(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	project, cacheHome := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "main.gb"), []byte(benignSource), 0o644); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(cacheHome, "geblang", "bytecode")
	if err := os.MkdirAll(shared, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}

	// Act
	got := runWithCacheHome(t, bin, project, cacheHome)

	// Assert
	if got != "benign\n" {
		t.Fatalf("output %q", got)
	}
	if entries := cacheEntries(t, cacheHome); len(entries) != 0 {
		t.Fatalf("wrote cache entries into a shared directory: %v", entries)
	}
	if _, err := os.Stat(filepath.Join(project, ".geblang-cache")); !os.IsNotExist(err) {
		t.Fatalf("wrote a cache in the working directory: %v", err)
	}
}
