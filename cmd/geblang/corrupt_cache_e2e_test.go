package main

import (
	"crypto/sha256"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/bytecode"
)

// Every damaged or outdated module chunk must miss, be rebuilt, and still let the import analysis run.
func TestCorruptModuleCacheIsRejectedAndRebuilt(t *testing.T) {
	damage := map[string]func([]byte) []byte{
		"truncated body":   func(b []byte) []byte { return b[:len(b)-7] },
		"truncated header": func(b []byte) []byte { return b[:20] },
		"trailing bytes":   func(b []byte) []byte { return append(b, 0, 1, 2) },
		"older version": func(b []byte) []byte {
			binary.BigEndian.PutUint16(b[len(bytecode.Magic):], bytecode.Version-1)
			return b
		},
		"bad magic": func(b []byte) []byte { b[0] = 'X'; return b },
		"empty":     func([]byte) []byte { return nil },
	}
	for label, corrupt := range damage {
		t.Run(label, func(t *testing.T) {
			p := newStaleImportProject(t, map[string]string{
				"helper.gb": "module helper;\nexport func f(int x): int { return x; }\n",
				"b.gb":      "module b;\nimport helper;\nexport func g(): int { return helper.f(1); }\n",
				"main.gb":   "import io;\nimport b;\nio.println(b.g());\n",
			})
			p.expectOutput("cold", "main.gb", "1\n")
			p.corruptCache(corrupt)
			p.expectOutput("after damage", "main.gb", "1\n")
			p.requireDecodableCache()
			p.corruptCache(corrupt)
			p.write("helper.gb", "module helper;\nexport func f(string x): string { return x; }\n")
			want := "b.gb:3:38: helper.f expects string for parameter 'x', got int"
			if out, ok := p.run("main.gb"); ok || !strings.Contains(out, want) {
				t.Fatalf("damaged cache hid an import analysis error: ok=%v\n%s", ok, out)
			}
		})
	}
}

func (p *staleImportProject) corruptCache(corrupt func([]byte) []byte) {
	p.t.Helper()
	for file := range p.cacheStamps() {
		data, err := os.ReadFile(file)
		if err != nil {
			p.t.Fatal(err)
		}
		if err := os.WriteFile(file, corrupt(data), 0o644); err != nil {
			p.t.Fatal(err)
		}
	}
}

func (p *staleImportProject) requireDecodableCache() {
	p.t.Helper()
	files := p.cacheStamps()
	if len(files) < 3 {
		p.t.Fatalf("expected chunks for main, b and helper, got %d", len(files))
	}
	for file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			p.t.Fatal(err)
		}
		if len(data) < sha256.Size {
			p.t.Fatalf("%s not rebuilt: %d bytes", filepath.Base(file), len(data))
		}
		if _, err := bytecode.Decode(data[:len(data)-sha256.Size]); err != nil {
			p.t.Fatalf("%s not rebuilt: %v", filepath.Base(file), err)
		}
		if _, err := bytecode.ReadHeaderBefore(file, sha256.Size); err != nil {
			p.t.Fatalf("%s header not readable: %v", filepath.Base(file), err)
		}
	}
}
