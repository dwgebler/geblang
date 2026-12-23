package modules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"geblang/internal/native"
)

type Candidate struct {
	Path     string
	Origin   string
	Manifest string
	Exists   bool
}

type Resolution struct {
	Module      string
	Path        string
	Native      bool
	Candidates  []Candidate
	Diagnostics []string
}

func (r Resolution) Ambiguous() bool {
	matches := 0
	for _, candidate := range r.Candidates {
		if candidate.Exists {
			matches++
		}
	}
	return matches > 1
}

func (r *Resolver) Explain(canonical string) (Resolution, error) {
	result := Resolution{Module: canonical}
	err := r.walkCandidates(canonical, func(candidate Candidate) bool {
		result.Candidates = append(result.Candidates, candidate)
		if result.Path == "" && candidate.Exists {
			result.Path = candidate.Path
		}
		return false
	})
	if err != nil {
		if result.Path == "" {
			return result, err
		}
		result.Diagnostics = append(result.Diagnostics, err.Error())
	}
	if result.Path != "" {
		return result, nil
	}
	result.Native = native.IsNativeModule(strings.TrimPrefix(canonical, ReservedNamespace+"."))
	if result.Native {
		return result, nil
	}
	return result, fmt.Errorf("cannot resolve module %q", canonical)
}

// walkCandidates preserves lazy first-match resolution for normal execution.
func (r *Resolver) walkCandidates(canonical string, visit func(Candidate) bool) error {
	seen := map[string]bool{}
	try := func(base, relative, origin, manifest string) bool {
		path := filepath.Clean(filepath.Join(base, relative))
		key := absKey(path)
		if seen[key] {
			return false
		}
		seen[key] = true
		return visit(Candidate{Path: path, Origin: origin, Manifest: manifest, Exists: r.isFile(path, key)})
	}
	base := filepath.Join(strings.Split(canonical, ".")...)
	if rest, qualified := strings.CutPrefix(canonical, ReservedNamespace+"."); qualified || r.IsReservedModuleName(canonical) {
		if qualified {
			base = filepath.Join(strings.Split(rest, ".")...)
		}
		if !r.DisableStdlib {
			stdlib := r.StdlibPaths
			if root := bundleRoot.Load(); root != nil {
				stdlib = withinBundle(append([]string(nil), stdlib...), *root)
			}
			for _, root := range stdlib {
				for _, relative := range []string{base + ".gb", filepath.Join(base, "init.gb")} {
					if try(root, relative, "stdlib", "") {
						return nil
					}
				}
			}
		}
		return nil
	}
	return r.walkProjectCandidates(canonical, base, r.searchPaths(), try)
}

func (r *Resolver) walkProjectCandidates(canonical, base string, searchPaths []string, try func(base, relative, origin, manifest string) bool) error {
	for _, root := range searchPaths {
		for _, relative := range []string{base + ".gb", filepath.Join(base, "init.gb")} {
			if try(root, relative, "search path", "") {
				return nil
			}
		}
	}
	// A bundle holds every module at its canonical path, so nothing beyond its search paths applies.
	if confinedToBundle() {
		return nil
	}
	roots, err := r.packageModuleRoots()
	if err != nil {
		return err
	}
	for _, root := range roots {
		for _, relativeBase := range relativeModuleBases(canonical, root.manifest.Name) {
			for _, relative := range []string{relativeBase + ".gb", filepath.Join(relativeBase, "init.gb")} {
				if root.confine != "" {
					if path := filepath.Join(root.path, relative); !existingPathWithin(path, root.confine) {
						return fmt.Errorf("vendored package %s: module %s is outside the package", manifestName(root.manifest), path)
					}
				}
				if try(root.path, relative, "package "+root.manifest.Name, root.manifest.Path) {
					return nil
				}
			}
		}
	}
	if done, err := r.walkTestRootCandidates(canonical, try); done || err != nil {
		return err
	}
	for _, relative := range []string{base + ".gb", filepath.Join(base, "init.gb")} {
		if try(".", relative, "working directory", "") {
			return nil
		}
	}
	return nil
}

// walkTestRootCandidates maps <package>.tests.<rest> to the package's tests/ directory, only when resolution starts inside it.
func (r *Resolver) walkTestRootCandidates(canonical string, try func(base, relative, origin, manifest string) bool) (bool, error) {
	seen := map[string]bool{}
	for _, start := range r.ModulePaths {
		manifest, err := r.FindManifest(start)
		if err != nil {
			return false, err
		}
		if manifest == nil || manifest.Name == "" || seen[manifest.Path] {
			continue
		}
		seen[manifest.Path] = true
		testsDir := filepath.Join(manifest.Root, "tests")
		if !pathWithin(absOrClean(start), absOrClean(testsDir)) {
			continue
		}
		rest, ok := strings.CutPrefix(canonical, manifest.Name+".tests.")
		if !ok {
			continue
		}
		base := filepath.Join(strings.Split(rest, ".")...)
		for _, relative := range []string{base + ".gb", filepath.Join(base, "init.gb")} {
			if try(testsDir, relative, "tests of package "+manifest.Name, manifest.Path) {
				return true, nil
			}
		}
	}
	return false, nil
}

func pathWithin(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// ShadowedSource returns the project source file that would provide canonical were its name not reserved for a built-in, or "".
func (r *Resolver) ShadowedSource(canonical string) string {
	if strings.HasPrefix(canonical, ReservedNamespace+".") || !r.IsReservedModuleName(canonical) {
		return ""
	}
	var found string
	try := func(base, relative, _, _ string) bool {
		path := filepath.Clean(filepath.Join(base, relative))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			found = path
			return true
		}
		return false
	}
	paths := append([]string(nil), r.ModulePaths...)
	if env := os.Getenv("GEBLANG_PATH"); env != "" && !confinedToBundle() {
		paths = append(paths, filepath.SplitList(env)...)
	}
	paths = cleanExistingSearchPaths(paths)
	if root := bundleRoot.Load(); root != nil {
		paths = withinBundle(paths, *root)
	}
	if err := r.walkProjectCandidates(canonical, filepath.Join(strings.Split(canonical, ".")...), paths, try); err != nil {
		return ""
	}
	if found == "" || r.underStdlib(found) {
		return ""
	}
	return found
}

// ShadowNote is the error suffix naming the file ShadowedSource finds; it probes the filesystem, so call it only on error paths.
func (r *Resolver) ShadowNote(canonical string) string {
	path := r.ShadowedSource(canonical)
	if path == "" {
		return ""
	}
	return fmt.Sprintf(" (%s is shadowed by the built-in %s module; rename it)", displayPath(path), topComponent(canonical))
}

func (r *Resolver) underStdlib(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for _, root := range r.StdlibPaths {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(rootAbs, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func displayPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	wd, err := os.Getwd()
	if err != nil {
		return abs
	}
	if rel, err := filepath.Rel(wd, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rel
	}
	return abs
}
