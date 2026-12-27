package check

import (
	"path/filepath"
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
)

// Dependency pins one module resolution cross-module analysis can read: Module resolved to Path with Dirs searched ahead of the root paths.
type Dependency struct {
	Module string
	Dirs   []string
	Path   string
	Hash   [32]byte
}

// AnalysisDependencies lists the source modules the cross-module analysis of program can read, transitively, with the hash of the content analysed.
func AnalysisDependencies(program *ast.Program, resolver *modules.Resolver, cache *ModuleCache) []Dependency {
	if resolver == nil || program == nil {
		return nil
	}
	if cache == nil {
		cache = NewModuleCache()
	}
	root := resolver.ModulePaths
	type file struct {
		imports []modules.Import
		dirs    []string
	}
	var deps []Dependency
	seenDep := map[string]bool{}
	seenFile := map[string]bool{}
	// Nearest first, as Resolver.Chosen looks modules up.
	for pending := []file{{imports: modules.ImportsOf(program)}}; len(pending) > 0; pending = pending[1:] {
		from := pending[0]
		for _, imp := range from.imports {
			key := imp.Module + "\x00" + strings.Join(from.dirs, "\x00")
			if seenDep[key] {
				continue
			}
			seenDep[key] = true
			nested := resolver
			if len(from.dirs) > 0 {
				nested = modules.Importer{Paths: append(slices.Clone(from.dirs), root...)}.Resolver()
			}
			path, err := nested.Resolve(imp.Module)
			if err != nil {
				continue
			}
			entry, err := cache.entry(path)
			if err != nil {
				continue
			}
			deps = append(deps, Dependency{Module: imp.Module, Dirs: from.dirs, Path: path, Hash: entry.hash})
			if seenFile[path] || len(entry.parseErrors) > 0 {
				continue
			}
			seenFile[path] = true
			pending = append(pending, file{imports: cache.importsOf(path, entry), dirs: nestedDirs(filepath.Dir(path), from.dirs, root)})
		}
	}
	return deps
}

// nestedDirs are the folders an imported file in dir searches ahead of root; nil when it searches exactly as the root file does.
func nestedDirs(dir string, prefix, root []string) []string {
	out := append([]string{filepath.Clean(dir)}, prefix...)
	if slices.Equal(distinctPaths(append(slices.Clone(out), root...)), distinctPaths(root)) {
		return nil
	}
	return out
}

// distinctPaths drops repeated search paths, which cannot change a first-match search.
func distinctPaths(paths []string) []string {
	var out []string
	for _, p := range paths {
		p = filepath.Clean(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}
