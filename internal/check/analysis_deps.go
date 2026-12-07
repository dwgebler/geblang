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
	var deps []Dependency
	seenDep := map[string]bool{}
	seenFile := map[string]bool{}
	var walk func(imports []importStatement, dirs []string)
	walk = func(imports []importStatement, dirs []string) {
		for _, imp := range imports {
			canonical := strings.Join(imp.path, ".")
			// Class and export lookups resolve from the root; import-error checks use the importer's nested search path.
			for _, prefix := range [][]string{nil, dirs} {
				key := canonical + "\x00" + strings.Join(prefix, "\x00")
				if seenDep[key] {
					continue
				}
				seenDep[key] = true
				path, err := modules.NewResolver(append(slices.Clone(prefix), root...)).Resolve(canonical)
				if err != nil {
					continue
				}
				entry, err := cache.entry(path)
				if err != nil {
					continue
				}
				deps = append(deps, Dependency{Module: canonical, Dirs: prefix, Path: path, Hash: entry.hash})
				if seenFile[path] || len(entry.parseErrors) > 0 {
					continue
				}
				seenFile[path] = true
				walk(cache.importsOf(path, entry), nestedDirs(filepath.Dir(path), prefix, root))
			}
		}
	}
	walk(importStatements(program), nil)
	return deps
}

// nestedDirs mirrors ImportErrors' nested search path; nil when it searches exactly as the root does.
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
