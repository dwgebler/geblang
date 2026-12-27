package bundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"geblang/internal/modules"
)

const Magic = "GEBX"
const TrailerSize = 12 // 8-byte uint64 zip size + 4-byte magic

// ModuleRecord describes one source file in the bundle.
type ModuleRecord struct {
	Canonical  string `json:"canonical"`
	SourcePath string `json:"sourcePath"` // path within the zip archive
	SourceHash string `json:"sourceHash"` // hex-encoded SHA-256 of source bytes
	IsStdlib   bool   `json:"isStdlib"`
}

// Manifest is stored as BUNDLE.json inside the zip.
type Manifest struct {
	Version    string `json:"version"`
	Entry      string `json:"entry"`
	Name       string `json:"name,omitempty"`
	AppVersion string `json:"appVersion,omitempty"`
	// EntryMainArgs: entry main takes args, so the launcher calls main(sys.args()).
	EntryMainArgs bool `json:"entryMainArgs,omitempty"`
	// Serve: the binary serves the entry's exported handle, as `geblang serve` does.
	Serve        bool           `json:"serve,omitempty"`
	ServeDocRoot bool           `json:"serveDocRoot,omitempty"`
	Modules      []ModuleRecord `json:"modules"`
	Resources    []string       `json:"resources,omitempty"`
	Permissions  *Permissions   `json:"permissions,omitempty"`
	Restrict     *Restrict      `json:"restrict,omitempty"`
	// Limits are the launch limits baked into a built binary, by name.
	Limits map[string]string `json:"limits,omitempty"`
	// Packages are the dependency packages (not the app itself) whose modules are bundled.
	Packages []PackageVersion `json:"packages,omitempty"`
	// Extensions is the app manifest's extensions section, the only one ext.load reads in the binary.
	Extensions json.RawMessage `json:"extensions,omitempty"`
}

type PackageVersion struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// Capabilities baked into a built binary so it runs without launch flags; nil = default-deny.
type Permissions struct {
	FFI            []string `json:"ffi,omitempty"`
	Onnx           bool     `json:"onnx,omitempty"`
	ProcessControl bool     `json:"processControl,omitempty"`
	Browser        bool     `json:"browser,omitempty"`
}

// Restrict is the restricted-mode policy baked into a built binary; nil = off.
type Restrict struct {
	Preset string   `json:"preset"`
	Grants []string `json:"grants,omitempty"`
}

// Bundle holds the decoded bundle data and its raw zip bytes.
type Bundle struct {
	Manifest Manifest
	data     []byte // raw zip bytes
}

// Hash returns the hex-encoded SHA-256 of the bundle's zip data.
func (b *Bundle) Hash() string {
	h := sha256.Sum256(b.data)
	return hex.EncodeToString(h[:])
}

// OpenFromExecutable inspects the current executable for an appended bundle.
// Returns nil, nil if no bundle trailer is present.
func OpenFromExecutable() (*Bundle, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	f, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	fileSize := fi.Size()
	if fileSize < int64(TrailerSize) {
		return nil, nil
	}

	trailer := make([]byte, TrailerSize)
	if _, err := f.ReadAt(trailer, fileSize-int64(TrailerSize)); err != nil {
		return nil, err
	}
	if string(trailer[8:12]) != Magic {
		return nil, nil
	}

	zipSize := int64(binary.LittleEndian.Uint64(trailer[:8]))
	if zipSize <= 0 || zipSize > fileSize-int64(TrailerSize) {
		return nil, fmt.Errorf("bundle: invalid zip size %d in trailer", zipSize)
	}

	zipStart := fileSize - int64(TrailerSize) - zipSize
	data := make([]byte, zipSize)
	if _, err := f.ReadAt(data, zipStart); err != nil {
		return nil, fmt.Errorf("bundle: read zip data: %w", err)
	}

	b, err := parseZip(data)
	if err != nil {
		return nil, fmt.Errorf("bundle: parse zip: %w", err)
	}
	return b, nil
}

func parseZip(data []byte) (*Bundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}

	var manifest Manifest
	for _, f := range zr.File {
		if f.Name != "BUNDLE.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return nil, fmt.Errorf("bundle: parse BUNDLE.json: %w", err)
		}
		break
	}
	if manifest.Entry == "" {
		return nil, fmt.Errorf("bundle: BUNDLE.json missing or has no entry")
	}

	return &Bundle{Manifest: manifest, data: data}, nil
}

// Write serialises files into a zip archive and appends the 12-byte trailer to w.
// files maps zip-internal path -> file bytes; a path ending in / is a folder.
func Write(w io.Writer, manifest Manifest, files map[string][]byte) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// Write BUNDLE.json first
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	f, err := zw.Create("BUNDLE.json")
	if err != nil {
		return err
	}
	if _, err := f.Write(manifestBytes); err != nil {
		return err
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := f.Write(files[name]); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}

	zipData := buf.Bytes()
	if _, err := w.Write(zipData); err != nil {
		return err
	}

	// Write trailer: uint64 LE zip size + magic
	trailer := make([]byte, TrailerSize)
	binary.LittleEndian.PutUint64(trailer[:8], uint64(len(zipData)))
	copy(trailer[8:], Magic)
	_, err = w.Write(trailer)
	return err
}

// ExtractTo atomically extracts the bundle into dir (temp dir + rename, so an interrupt leaves no partial dir to be reused) and pre-populates the bytecode cache via cachePathFor (nil skips seeding); skips if dir exists.
func (b *Bundle) ExtractTo(dir string, cachePathFor func(sourcePath string, source []byte) string) error {
	if cachePathFor == nil {
		return b.ExtractToSeeding(dir, nil)
	}
	return b.ExtractToSeeding(dir, func(_, sourcePath string, source, bytecode []byte, entry bool) {
		if entry {
			return
		}
		cachePath := cachePathFor(sourcePath, source)
		_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
		_ = os.WriteFile(cachePath, bytecode, 0o644)
	})
}

// EntryChunkSuffix names the entry module's chunk compiled as the program being run, beside its chunk compiled as an imported module.
const EntryChunkSuffix = ".entry.gbc"

// ExtractToSeeding extracts like ExtractTo and hands seed each module's final source path, source and precompiled bytecode, plus the staging dir that becomes dir; entry marks an EntryChunkSuffix chunk. It is not called when dir already exists.
func (b *Bundle) ExtractToSeeding(dir string, seed func(stageDir, sourcePath string, source, bytecode []byte, entry bool)) error {
	if _, err := os.Stat(dir); err == nil {
		return nil // already extracted
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("bundle extract: create parent: %w", err)
	}
	tmpDir, err := os.MkdirTemp(parent, ".geblang-extract-*")
	if err != nil {
		return fmt.Errorf("bundle extract: temp dir: %w", err)
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(tmpDir)
		}
	}()

	zr, err := zip.NewReader(bytes.NewReader(b.data), int64(len(b.data)))
	if err != nil {
		return fmt.Errorf("bundle extract: open zip: %w", err)
	}

	// Collect source + bytecode bytes so we can compute the exact bytecode cache key.
	sourceBytesMap := map[string][]byte{}   // zip path -> source bytes
	bytecodeBytesMap := map[string][]byte{} // zip path -> bytecode bytes

	for _, f := range zr.File {
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) {
			return fmt.Errorf("bundle extract: entry %q leaves the bundle", f.Name)
		}
		destPath := filepath.Join(tmpDir, filepath.FromSlash(f.Name))
		if strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(destPath, 0o755); err != nil {
				return fmt.Errorf("bundle extract: mkdir %s: %w", destPath, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			return fmt.Errorf("bundle extract: mkdir %s: %w", destPath, err)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("bundle extract: open %s: %w", f.Name, err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return fmt.Errorf("bundle extract: read %s: %w", f.Name, err)
		}
		if err := os.WriteFile(destPath, data, 0o644); err != nil {
			return fmt.Errorf("bundle extract: write %s: %w", destPath, err)
		}

		if strings.HasSuffix(f.Name, ".gb") {
			sourceBytesMap[f.Name] = data
		} else if strings.HasSuffix(f.Name, ".gbc") && seed != nil {
			bytecodeBytesMap[f.Name] = data
		}
	}

	// Cache keys use the final dir path (where the source resolves at runtime), not the temp dir.
	for gbcZipPath, bytecodeData := range bytecodeBytesMap {
		entry := strings.HasSuffix(gbcZipPath, EntryChunkSuffix)
		gbZipPath := strings.TrimSuffix(gbcZipPath, ".gbc") + ".gb"
		if entry {
			gbZipPath = strings.TrimSuffix(gbcZipPath, EntryChunkSuffix) + ".gb"
		}
		srcBytes, ok := sourceBytesMap[gbZipPath]
		if !ok {
			continue
		}
		seed(tmpDir, filepath.Join(dir, filepath.FromSlash(gbZipPath)), srcBytes, bytecodeData, entry)
	}

	if err := os.Rename(tmpDir, dir); err != nil {
		if _, statErr := os.Stat(dir); statErr == nil {
			return nil // another process published it first
		}
		return fmt.Errorf("bundle extract: publish: %w", err)
	}
	published = true
	return nil
}

// Module is one source module a program imports.
type Module struct {
	Path string
	// Importer resolves the module's own imports.
	Importer modules.Importer
}

// WalkProgram returns every source module reachable from the entry at entryPath, which resolver found, by canonical name.
func WalkProgram(entryCanonical, entryPath string, resolver *modules.Resolver, isNative func(string) bool) (map[string]Module, error) {
	absEntry := absolutePath(entryPath)
	entry := modules.Importer{Name: entryCanonical, Paths: modules.NestedPaths(absEntry, resolver.ModulePaths)}
	found := map[string]Module{entryCanonical: {Path: absEntry, Importer: entry}}
	imports := func(file string) ([]modules.Import, error) {
		imports, err := modules.FileImports(file)
		if err != nil {
			return nil, fmt.Errorf("bundle: read %s: %w", file, err)
		}
		return imports, nil
	}
	err := modules.NewProgram(entry).Walk(absEntry, imports, func(step modules.Step) (bool, error) {
		var clash *modules.ClashError
		if errors.As(step.Err, &clash) {
			return false, step.Err
		}
		if step.Err != nil {
			// Only a module with no source is purely native; a source module of the same name is bundled.
			if isNative(step.Module) {
				return false, nil
			}
			return false, fmt.Errorf("bundle: resolve import %q: %w", step.Module, step.Err)
		}
		if _, seen := found[step.Module]; !seen {
			found[step.Module] = Module{Path: absolutePath(step.File), Importer: step.Loaded}
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

func absolutePath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return filepath.Clean(path)
}

// WalkImports is WalkProgram keeping only each module's absolute path.
func WalkImports(entryCanonical, entryPath string, resolver *modules.Resolver, isNative func(string) bool) (map[string]string, error) {
	found, err := WalkProgram(entryCanonical, entryPath, resolver, isNative)
	if err != nil {
		return nil, err
	}
	paths := make(map[string]string, len(found))
	for canonical, module := range found {
		paths[canonical] = module.Path
	}
	return paths, nil
}

// SourceHash returns the hex-encoded SHA-256 of src.
func SourceHash(src []byte) string {
	h := sha256.Sum256(src)
	return hex.EncodeToString(h[:])
}
