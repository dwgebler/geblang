package modules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	rootembed "geblang"
	"geblang/internal/ast"
	"geblang/internal/ffi"
	"geblang/internal/limits"
	"geblang/internal/native"
	"geblang/internal/privdir"
	"geblang/internal/version"

	yamllib "gopkg.in/yaml.v3"
)

// ReservedNamespace is the top-level namespace reserved for built-in modules
// (`geblang`). Defined canonically in the ast package.
const ReservedNamespace = ast.ReservedModuleNamespace

type Resolver struct {
	// Importer is the file whose imports are resolved, or its folder; its package's own modules come first. "" applies no such rule.
	Importer      string
	ModulePaths   []string
	StdlibPaths   []string
	DisableStdlib bool
	Manifests     map[string]*Manifest

	stdlibNamesCache map[string]bool
	// snapshot reads the file system through the process memo, for freshness checks that already treat it as fixed per run.
	snapshot bool
	// own memoises the importing file's package.
	own   *importingPackage
	reach *importReach
}

type Manifest struct {
	Path         string
	Root         string
	Name         string
	Version      string
	Source       string
	Paths        []string
	Resources    []string
	Dependencies map[string]Dependency
	Permissions  ManifestPermissions
	// Restrict is the policy the restrict block asks for, or nil.
	Restrict *native.Restriction
	// Limits are the restrict block's limits.
	Limits    limits.Set
	Workspace Workspace
}

// ManifestPermissions is the geblang.yaml permissions block.
type ManifestPermissions struct {
	FFI            *ffi.PolicyConfig
	Onnx           bool
	ProcessControl bool
	Browser        bool
}

type Dependency struct {
	Path      string `yaml:"path"`
	Git       string `yaml:"git"`
	Version   string `yaml:"version"`
	Workspace bool   `yaml:"workspace,omitempty"`
}

func (d *Dependency) UnmarshalYAML(value *yamllib.Node) error {
	switch value.Kind {
	case yamllib.ScalarNode:
		d.Path = value.Value
		return nil
	case yamllib.MappingNode:
		type dependency Dependency
		var parsed dependency
		if err := value.Decode(&parsed); err != nil {
			return err
		}
		*d = Dependency(parsed)
		return nil
	default:
		return fmt.Errorf("dependency must be a path string or mapping")
	}
}

type manifestFile struct {
	Name         string                `yaml:"name"`
	Version      string                `yaml:"version"`
	Source       string                `yaml:"source"`
	Paths        []string              `yaml:"paths"`
	ModulePaths  []string              `yaml:"modulePaths"`
	Resources    []string              `yaml:"resources"`
	Dependencies map[string]Dependency `yaml:"dependencies"`
	Workspace    Workspace             `yaml:"workspace"`
	Package      struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"package"`
	Permissions struct {
		FFI            *ffi.PolicyConfig `yaml:"ffi"`
		Onnx           bool              `yaml:"onnx"`
		ProcessControl bool              `yaml:"processControl"`
		Browser        bool              `yaml:"browser"`
	} `yaml:"permissions"`
	Restrict yamllib.Node `yaml:"restrict"`
}

type moduleRoot struct {
	path     string
	manifest *Manifest
	// confine is the fetched package root that every module file must really lie inside, or "".
	confine string
}

func NewResolver(modulePaths []string) *Resolver {
	return &Resolver{ModulePaths: append([]string(nil), modulePaths...), StdlibPaths: DefaultStdlibPaths(), Manifests: map[string]*Manifest{}}
}

// topComponent returns the first dotted component of a canonical module name.
func topComponent(canonical string) string {
	if i := strings.IndexByte(canonical, '.'); i >= 0 {
		return canonical[:i]
	}
	return canonical
}

// stdlibModuleNames is the set of top-level module names shipped on the stdlib
// path (cached). A top-level `.gb` file or directory there is a module name.
func (r *Resolver) stdlibModuleNames() map[string]bool {
	if r.stdlibNamesCache != nil {
		return r.stdlibNamesCache
	}
	if r.snapshot {
		r.stdlibNamesCache = snapshotStdlibNames(r.StdlibPaths, r.mergedStdlibNames)
		return r.stdlibNamesCache
	}
	r.stdlibNamesCache = r.mergedStdlibNames()
	return r.stdlibNamesCache
}

func (r *Resolver) mergedStdlibNames() map[string]bool {
	names := map[string]bool{}
	for _, base := range r.StdlibPaths {
		for name := range stdlibDirNames(base) {
			names[name] = true
		}
	}
	return names
}

type stdlibDirEntry struct {
	modTime time.Time
	names   map[string]bool
}

var (
	stdlibDirMu    sync.Mutex
	stdlibDirCache = map[string]stdlibDirEntry{}
)

// stdlibDirNames lists the module names in one stdlib directory, rescanning only when the directory changes.
func stdlibDirNames(base string) map[string]bool {
	info, err := os.Stat(base)
	if err != nil {
		return nil
	}
	stdlibDirMu.Lock()
	entry, ok := stdlibDirCache[base]
	stdlibDirMu.Unlock()
	if ok && entry.modTime.Equal(info.ModTime()) {
		return entry.names
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			names[name] = true
		} else if strings.HasSuffix(name, ".gb") {
			names[strings.TrimSuffix(name, ".gb")] = true
		}
	}
	stdlibDirMu.Lock()
	stdlibDirCache[base] = stdlibDirEntry{modTime: info.ModTime(), names: names}
	stdlibDirMu.Unlock()
	return names
}

// IsReservedModuleName reports whether the top-level component of canonical
// names a built-in module (native or stdlib) or the reserved geblang namespace.
// A user/program/package module may not use such a name.
func (r *Resolver) IsReservedModuleName(canonical string) bool {
	top := topComponent(canonical)
	if top == ReservedNamespace {
		return true
	}
	if _, ok := native.NativeModuleNames[top]; ok {
		return true
	}
	return r.stdlibModuleNames()[top]
}

func (r *Resolver) Resolve(canonical string) (string, error) {
	if r.snapshot {
		return snapshotResolution(r.resolutionKey(canonical), func() (string, error) { return r.resolveUncached(canonical) })
	}
	if !processCacheEnabled.Load() {
		return r.resolveUncached(canonical)
	}
	key := r.resolutionKey(canonical)
	if path, ok := cachedResolution(key); ok {
		return path, nil
	}
	path, err := r.resolveUncached(canonical)
	if err == nil {
		storeResolution(key, path)
	}
	return path, err
}

func (r *Resolver) resolveUncached(canonical string) (string, error) {
	var selected string
	err := r.walkCandidates(canonical, func(candidate Candidate) bool {
		if candidate.Exists {
			selected = candidate.Path
			return true
		}
		return false
	})
	if err != nil {
		return "", err
	}
	if selected == "" {
		return "", fmt.Errorf("cannot resolve module %q", canonical)
	}
	return selected, nil
}

func (r *Resolver) searchPaths() []string {
	paths := append([]string(nil), r.ModulePaths...)
	if !r.DisableStdlib {
		paths = append(paths, r.StdlibPaths...)
	}
	if root := bundleRoot.Load(); root != nil {
		return withinBundle(cleanExistingSearchPaths(paths), *root)
	}
	if env := environmentModulePath(); env != "" {
		paths = append(paths, filepath.SplitList(env)...)
	}
	if r.snapshot {
		return snapshotSearchPaths(paths)
	}
	return cleanExistingSearchPaths(paths)
}

// bundledStdlib, once set by a running bundle, is the only stdlib location; nothing on disk around the binary is consulted.
var bundledStdlib atomic.Pointer[string]

// UseBundledStdlib makes dir (the extracted bundle's stdlib) the sole stdlib root for this process.
func UseBundledStdlib(dir string) { bundledStdlib.Store(&dir) }

// bundleRoot, once set by a running bundle, is the only tree modules resolve from.
var bundleRoot atomic.Pointer[string]

// ConfineToBundle makes dir (the extracted bundle) the only place this process loads source modules from.
func ConfineToBundle(dir string) {
	abs := absOrClean(dir)
	bundleRoot.Store(&abs)
}

func confinedToBundle() bool { return bundleRoot.Load() != nil }

func withinBundle(paths []string, root string) []string {
	kept := paths[:0]
	for _, p := range paths {
		if pathWithin(absOrClean(p), root) {
			kept = append(kept, p)
		}
	}
	return kept
}

func DefaultStdlibPaths() []string {
	if processCacheEnabled.Load() {
		return cachedDefaultStdlibPaths(defaultStdlibPaths)
	}
	return defaultStdlibPaths()
}

func defaultStdlibPaths() []string {
	if dir := bundledStdlib.Load(); dir != nil {
		return cleanExistingSearchPaths([]string{*dir})
	}
	disk := cleanExistingSearchPaths(gatherStdlibDiskPaths())
	if len(disk) > 0 {
		return disk
	}
	// No stdlib on disk (e.g. a bare global install): fall back to the copy embedded in the binary.
	if dir := ensureEmbeddedStdlib(); dir != "" {
		return []string{dir}
	}
	return disk
}

func gatherStdlibDiskPaths() []string {
	paths := []string{}
	if env := os.Getenv("GEBLANG_STDLIB"); env != "" {
		paths = append(paths, filepath.SplitList(env)...)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		paths = append(paths,
			filepath.Join(exeDir, "stdlib"),
			filepath.Join(exeDir, "..", "share", "geblang", "stdlib"),
		)
	}
	return paths
}

// The embedded filesystem cannot change during a process.
var embeddedStdlibDigest = sync.OnceValues(func() (string, error) {
	return embeddedStdlibHash(rootembed.StdlibFS)
})

func ownStdlibName() (string, error) {
	hash, err := embeddedStdlibDigest()
	if err != nil {
		return "", err
	}
	return "stdlib-" + version.Geblang + "-" + hash[:16], nil
}

// ensureEmbeddedStdlib extracts the embedded stdlib to a private per-version dir once and returns its path (empty on failure).
func ensureEmbeddedStdlib() string {
	name, err := ownStdlibName()
	if err != nil {
		return ""
	}
	if root := privdir.UserRoot(); root != "" {
		if dir := extractStdlibInto(root, name); dir != "" {
			return dir
		}
	}
	if root := privateTempStdlibRoot(); root != "" {
		return extractStdlibInto(root, name)
	}
	return ""
}

func extractStdlibInto(root, name string) string {
	dir := filepath.Join(root, name)
	if privateStdlibDir(dir) {
		return dir
	}
	tmp, err := os.MkdirTemp(root, "stdlib-tmp-")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(tmp)
	if err := extractEmbeddedStdlib(tmp); err != nil {
		return ""
	}
	if err := os.Rename(tmp, dir); err != nil && !privateStdlibDir(dir) {
		return ""
	}
	return dir
}

func privateStdlibDir(dir string) bool {
	info, err := os.Lstat(dir)
	return err == nil && privdir.Private(info) && hasManifest(dir)
}

var privateTempStdlibRoot = sync.OnceValue(func() string {
	root, err := privdir.TempDir("geblang-stdlib-")
	if err != nil {
		return ""
	}
	return root
})

func embeddedStdlibHash(source fs.FS) (string, error) {
	digest := sha256.New()
	buf := make([]byte, 32*1024)
	err := fs.WalkDir(source, "stdlib", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := source.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		_, _ = io.WriteString(digest, p)
		_, _ = digest.Write([]byte{0})
		// Streamed so startup does not copy the whole embedded stdlib into memory.
		if _, err := io.CopyBuffer(digest, f, buf); err != nil {
			return err
		}
		_, _ = digest.Write([]byte{0})
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func extractEmbeddedStdlib(dst string) error {
	return fs.WalkDir(rootembed.StdlibFS, "stdlib", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, "stdlib"), "/")
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := rootembed.StdlibFS.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

func cleanExistingSearchPaths(paths []string) []string {
	cleaned := []string{}
	seen := map[string]bool{}
	for _, path := range paths {
		if path == "" {
			path = "."
		}
		path = filepath.Clean(path)
		if seen[path] {
			continue
		}
		if path != "." {
			if info, err := os.Stat(path); err != nil || !info.IsDir() {
				continue
			}
		}
		seen[path] = true
		cleaned = append(cleaned, path)
	}
	return cleaned
}

func hasManifest(dir string) bool {
	for _, name := range []string{"geblang.yaml", "geblang.yml", "geblang.json"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func (r *Resolver) packageModuleRoots() ([]moduleRoot, error) {
	if r.snapshot {
		return snapshotPackageRoots(r.searchPaths(), r.collectRoots)
	}
	return r.collectRoots(r.searchPaths())
}

func (r *Resolver) collectRoots(searchPaths []string) ([]moduleRoot, error) {
	roots := []moduleRoot{}
	seenRoots := map[string]bool{}
	seenManifests := map[string]bool{}
	for _, base := range searchPaths {
		if base == "" {
			base = "."
		}
		manifest, err := r.FindManifest(base)
		if err != nil {
			return nil, err
		}
		if manifest == nil {
			continue
		}
		if err := r.collectPackageModuleRoots(manifest, r.fetchedFolder(manifest.Root) != "", seenManifests, seenRoots, &roots); err != nil {
			return nil, err
		}
	}
	return roots, nil
}

func (r *Resolver) collectPackageModuleRoots(manifest *Manifest, vendored bool, seenManifests map[string]bool, seenRoots map[string]bool, roots *[]moduleRoot) error {
	if manifest == nil {
		return nil
	}
	if seenManifests[manifest.Path] {
		return nil
	}
	seenManifests[manifest.Path] = true
	confine := ""
	if vendored {
		confine = manifest.Root
	}
	for _, rootPath := range manifest.ModuleRoots() {
		if vendored && !existingPathWithin(rootPath, manifest.Root) {
			return fmt.Errorf("vendored package %s: module root %s is outside the package", manifestName(manifest), rootPath)
		}
		if seenRoots[rootPath] {
			continue
		}
		seenRoots[rootPath] = true
		*roots = append(*roots, moduleRoot{path: rootPath, manifest: manifest, confine: confine})
	}
	for _, name := range dependencyNames(manifest.Dependencies) {
		dependency := manifest.Dependencies[name]
		var dependencyRoot string
		dependencyVendored := vendored
		if dependency.Workspace {
			member, err := r.workspaceDependency(manifest, name, dependency)
			if err != nil {
				return err
			}
			if vendored {
				if err := r.checkVendoredMember(manifest, name, member); err != nil {
					return err
				}
			}
			if err := r.collectPackageModuleRoots(member, vendored, seenManifests, seenRoots, roots); err != nil {
				return err
			}
			continue
		} else if dependency.Git != "" && dependency.Path == "" {
			if err := validateGitDependency(name, dependency.Git); err != nil {
				return fmt.Errorf("package %s: %w", manifestName(manifest), err)
			}
			vendorPath := filepath.Join(manifest.Root, "vendor", name)
			if _, err := os.Stat(vendorPath); err != nil {
				// Not yet installed; skip (user must run geblang install).
				continue
			}
			if vendored && !realPathWithin(vendorPath, manifest.Root) {
				return fmt.Errorf("vendored package %s: git dependency %s (%s) is outside the package", manifestName(manifest), name, vendorPath)
			}
			dependencyRoot = vendorPath
			dependencyVendored = true
		} else if dependency.Path != "" {
			dependencyRoot = resolveDependencyPath(manifest.Root, dependency.Path)
			if vendored && !realPathWithin(dependencyRoot, manifest.Root) {
				return fmt.Errorf("vendored package %s: path dependency %s (%s) is outside the package", manifestName(manifest), name, dependency.Path)
			}
		} else {
			return fmt.Errorf("package %s dependency %s has no path or git URL", manifestName(manifest), name)
		}
		dependencyManifest, err := r.FindManifest(dependencyRoot)
		if err != nil {
			return err
		}
		if dependencyManifest == nil {
			dependencyManifest = &Manifest{
				Path:         filepath.Clean(filepath.Join(dependencyRoot, "geblang.yaml")),
				Root:         dependencyRoot,
				Name:         name,
				Dependencies: map[string]Dependency{},
			}
		}
		if err := r.collectPackageModuleRoots(dependencyManifest, dependencyVendored, seenManifests, seenRoots, roots); err != nil {
			return err
		}
	}
	return nil
}

func (r *Resolver) FindManifest(start string) (*Manifest, error) {
	current := absOrClean(start)
	if !processCacheEnabled.Load() {
		return r.findManifestFrom(current)
	}
	if path, ok := cachedManifestPath(current); ok {
		if path == "" {
			return nil, nil
		}
		return r.LoadManifest(path)
	}
	manifest, err := r.findManifestFrom(current)
	if err == nil {
		path := ""
		if manifest != nil {
			path = manifest.Path
		}
		storeManifestPath(current, path)
	}
	return manifest, err
}

func (r *Resolver) findManifestFrom(current string) (*Manifest, error) {
	path := nearestManifestPath(current)
	if path == "" {
		return nil, nil
	}
	return r.LoadManifest(path)
}

// nearestManifestPath is the first manifest file at or above current, or "".
func nearestManifestPath(current string) string {
	if info, err := os.Stat(current); err == nil && !info.IsDir() {
		current = filepath.Dir(current)
	}
	for {
		for _, name := range []string{"geblang.yaml", "geblang.yml", "geblang.json"} {
			path := filepath.Join(current, name)
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return path
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

func (r *Resolver) LoadManifest(path string) (*Manifest, error) {
	path = filepath.Clean(path)
	if r.Manifests == nil {
		r.Manifests = map[string]*Manifest{}
	}
	if manifest, ok := r.Manifests[path]; ok {
		return manifest, nil
	}
	var info os.FileInfo
	if processCacheEnabled.Load() {
		if info, _ = os.Stat(path); info != nil {
			if manifest, ok := cachedManifestFile(path, info); ok {
				r.Manifests[path] = manifest
				return manifest, nil
			}
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed manifestFile
	if err := yamllib.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("parse package manifest %s: %w", path, err)
	}
	restrict, restrictLimits, err := parseRestrict(parsed.Restrict)
	if err != nil {
		return nil, fmt.Errorf("package manifest %s: %w", path, err)
	}
	name := parsed.Name
	if name == "" {
		name = parsed.Package.Name
	}
	version := parsed.Version
	if version == "" {
		version = parsed.Package.Version
	}
	paths := append([]string(nil), parsed.Paths...)
	paths = append(paths, parsed.ModulePaths...)
	manifest := &Manifest{
		Path:         path,
		Root:         filepath.Dir(path),
		Name:         name,
		Version:      version,
		Source:       parsed.Source,
		Paths:        paths,
		Resources:    append([]string(nil), parsed.Resources...),
		Dependencies: parsed.Dependencies,
		Workspace:    parsed.Workspace,
		Permissions: ManifestPermissions{
			FFI:            parsed.Permissions.FFI,
			Onnx:           parsed.Permissions.Onnx,
			ProcessControl: parsed.Permissions.ProcessControl,
			Browser:        parsed.Permissions.Browser,
		},
		Restrict: restrict,
		Limits:   restrictLimits,
	}
	if manifest.Dependencies == nil {
		manifest.Dependencies = map[string]Dependency{}
	}
	for name, dep := range manifest.Dependencies {
		if dep.Git != "" {
			dep.Git = normalizeGitURL(dep.Git)
			manifest.Dependencies[name] = dep
		}
	}
	r.Manifests[path] = manifest
	if info != nil {
		storeManifestFile(path, info, manifest)
	}
	return manifest, nil
}

// resolveDependencyPath expands ~ and $VAR, then uses an absolute path as-is or joins it to root.
func resolveDependencyPath(root, p string) string {
	p = expandManifestPath(p)
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(root, p))
}

func expandManifestPath(p string) string {
	p = os.ExpandEnv(p)
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	} else if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

func (m *Manifest) ModuleRoots() []string {
	roots := []string{}
	if m.Source != "" {
		roots = append(roots, filepath.Clean(filepath.Join(m.Root, m.Source)))
	} else {
		roots = append(roots, m.Root)
	}
	for _, path := range m.Paths {
		if path == "" {
			continue
		}
		roots = append(roots, filepath.Clean(filepath.Join(m.Root, path)))
	}
	return roots
}

func manifestName(manifest *Manifest) string {
	if manifest.Name != "" {
		return manifest.Name
	}
	return manifest.Root
}

func relativeModuleBases(canonical, packageName string) []string {
	bases := []string{filepath.Join(strings.Split(canonical, ".")...)}
	if packageName == "" {
		return bases
	}
	if canonical == packageName {
		return append(bases, "init")
	}
	prefix := packageName + "."
	if strings.HasPrefix(canonical, prefix) {
		stripped := strings.TrimPrefix(canonical, prefix)
		bases = append(bases, filepath.Join(strings.Split(stripped, ".")...))
	}
	return bases
}

func dependencyNames(dependencies map[string]Dependency) []string {
	names := make([]string, 0, len(dependencies))
	for name := range dependencies {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
