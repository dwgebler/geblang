package bytecode

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func headerTestChunk(t *testing.T) Chunk {
	t.Helper()
	source := "let x = 1;"
	chunk, err := Compile(parser.New(lexer.New(source)).ParseProgram(), []byte(source), "test-compiler")
	if err != nil {
		t.Fatal(err)
	}
	return chunk
}

func TestReadHeaderMatchesDecode(t *testing.T) {
	chunk := headerTestChunk(t)
	for _, deps := range [][]AnalysisDep{nil, {{Module: "a", Dirs: []string{"/x"}, Path: "/x/a.gb", Hash: [32]byte{7}}}, manyDeps(200)} {
		chunk.AnalysisDeps = deps
		data, err := Encode(chunk)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "c.gbc")
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		header, err := ReadHeader(path)
		if err != nil {
			t.Fatalf("%d deps: %v", len(deps), err)
		}
		decoded, err := Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		if header.Compiler != "test-compiler" || header.Compiler != decoded.Compiler || header.SourceHash != decoded.SourceHash || !reflect.DeepEqual(header.AnalysisDeps, decoded.AnalysisDeps) || !reflect.DeepEqual(header.AnalysisDeps, deps) {
			t.Fatalf("%d deps: header %+v disagrees with decode", len(deps), header)
		}
	}
}

func TestReadHeaderRejectsDamagedChunks(t *testing.T) {
	chunk := headerTestChunk(t)
	chunk.AnalysisDeps = manyDeps(200)
	data, err := Encode(chunk)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"empty":            nil,
		"magic only":       data[:len(Magic)],
		"truncated header": data[:40],
		"truncated deps":   data[:5000],
		"truncated body":   data[:len(data)-1],
		"trailing bytes":   append(append([]byte(nil), data...), 0),
		"older version":    withVersion(data, Version-1),
		"bad magic":        append([]byte("XEBBC"), data[len(Magic):]...),
	}
	for label, damaged := range cases {
		path := filepath.Join(t.TempDir(), "c.gbc")
		if err := os.WriteFile(path, damaged, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadHeader(path); err == nil {
			t.Errorf("%s: ReadHeader accepted a damaged chunk", label)
		}
		if _, err := Decode(damaged); err == nil {
			t.Errorf("%s: Decode accepted a damaged chunk", label)
		}
	}
}

func manyDeps(n int) []AnalysisDep {
	deps := make([]AnalysisDep, n)
	for i := range deps {
		deps[i] = AnalysisDep{Module: strings.Repeat("m", i%30+1), Dirs: []string{"/src", "/lib"}, Path: "/src/mod.gb", Hash: [32]byte{byte(i)}}
	}
	return deps
}

func withVersion(data []byte, version uint16) []byte {
	out := append([]byte(nil), data...)
	out[len(Magic)] = byte(version >> 8)
	out[len(Magic)+1] = byte(version)
	return out
}
