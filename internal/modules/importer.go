package modules

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"geblang/internal/native"
)

// Importer is a file whose imports are being resolved.
type Importer struct {
	// Name is how an error names the file: its module name, or its file name for a program's entry.
	Name string
	// Paths are the folders its imports search, starting with its own.
	Paths []string
}

// EntryImporter is a program's entry file, searching paths; declared is the module the file declares, if any.
func EntryImporter(declared, file string, paths []string) Importer {
	switch {
	case declared != "":
	case file != "":
		declared = filepath.Base(file)
	default:
		declared = "the program"
	}
	return Importer{Name: declared, Paths: slices.Clone(paths)}
}

// Imported is the module that i imported as canonical from file.
func (i Importer) Imported(canonical, file string) Importer {
	return Importer{Name: canonical, Paths: NestedPaths(file, i.Paths)}
}

// Resolver resolves the imports written in i.
func (i Importer) Resolver() *Resolver {
	return NewImportResolver(importerFolder(i.Paths), i.Paths)
}

// SnapshotResolver is Resolver for freshness checks, as NewSnapshotResolver.
func (i Importer) SnapshotResolver() *Resolver {
	return NewSnapshotImportResolver(importerFolder(i.Paths), i.Paths)
}

func importerFolder(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// NestedPaths are the folders that file searches when a file searching paths imported it.
func NestedPaths(file string, paths []string) []string {
	folder := filepath.Dir(file)
	out := make([]string, 1, len(paths)+1)
	out[0] = folder
	for _, path := range paths {
		if path != folder {
			out = append(out, path)
		}
	}
	return out
}

// NewImportResolver resolves the imports written in importer, a file or the folder holding it.
func NewImportResolver(importer string, searchPaths []string) *Resolver {
	r := NewResolver(searchPaths)
	r.Importer = importer
	return r
}

// Nested resolves the imports written in file, which r's own importer imports.
func (r *Resolver) Nested(file string) *Resolver {
	return NewImportResolver(file, NestedPaths(file, r.ModulePaths))
}

// importingPackage is the package that a resolver's importing file belongs to.
type importingPackage struct {
	manifest *Manifest
	// confine is the package root when the package was fetched, as moduleRoot.confine.
	confine string
}

// ownPackage returns the package the importing file belongs to when canonical names one of its modules.
func (r *Resolver) ownPackage(canonical string) *importingPackage {
	if r.Importer == "" || confinedToBundle() {
		return nil
	}
	if r.own == nil {
		r.own = &importingPackage{}
		// An unreadable manifest names no package; the search below reports it when it matters.
		if manifest, err := r.FindManifest(r.Importer); err == nil && manifest != nil && manifest.Name != "" {
			r.own.manifest = manifest
			if r.fetchedFolder(manifest.Root) != "" {
				r.own.confine = manifest.Root
			}
		}
	}
	if r.own.manifest == nil || !inPackage(canonical, r.own.manifest.Name) {
		return nil
	}
	return r.own
}

func inPackage(canonical, name string) bool {
	rest, ok := strings.CutPrefix(canonical, name)
	return ok && name != "" && (rest == "" || rest[0] == '.')
}

// fetchedFolder returns the fetched package folder that dir lies in, the vendor folder of a package that depends on it by git, or "".
func (r *Resolver) fetchedFolder(dir string) string {
	if confinedToBundle() {
		return ""
	}
	for dir = absOrClean(dir); ; {
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		if filepath.Base(parent) == "vendor" {
			owner, err := r.manifestIn(filepath.Dir(parent))
			if err == nil && owner != nil && owner.Dependencies[filepath.Base(dir)].Git != "" {
				return dir
			}
		}
		dir = parent
	}
}

// stayInside refuses a module file that a link leads out of the fetched package holding it; confine is that package's folder, or "".
func stayInside(path, confine, name string) error {
	if confine == "" || existingPathWithin(path, confine) {
		return nil
	}
	return fmt.Errorf("vendored package %s: module %s is outside the package", name, path)
}

// ownRoot spells a package root as the search path naming the same folder does, so a file keeps one path.
func ownRoot(root string, searchPaths []string) string {
	for _, path := range searchPaths {
		if absOrClean(path) == root {
			return path
		}
	}
	return root
}

// samePath reports whether two paths name one file once symbolic links are followed.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	realA, errA := native.RealPath(absOrClean(a))
	realB, errB := native.RealPath(absOrClean(b))
	return errA == nil && errB == nil && realA == realB
}
