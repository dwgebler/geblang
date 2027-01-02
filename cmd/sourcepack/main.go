// Command sourcepack attaches Geblang's Go source, with that of every package it uses, to a geblang executable so that the executable can make native builds.
package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/mod/modfile"

	"geblang/internal/enginesrc"
)

const mainPackage = "./cmd/geblang"

func main() {
	archivePath := flag.String("archive", "", "attach this archive instead of collecting the source")
	writePath := flag.String("o", "", "write the archive to this file")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: sourcepack [-archive file] [-o file] [geblang-executable...]\nRun it in the Geblang source folder.")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *writePath == "" && flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*archivePath, *writePath, flag.Args()); err != nil {
		fmt.Fprintf(os.Stderr, "sourcepack: %v\n", err)
		os.Exit(1)
	}
}

func run(archivePath, writePath string, executables []string) error {
	archive, err := loadArchive(archivePath)
	if err != nil {
		return err
	}
	if writePath != "" {
		if err := os.WriteFile(writePath, archive, 0o644); err != nil {
			return err
		}
	}
	for _, executable := range executables {
		if err := enginesrc.Attach(executable, archive); err != nil {
			return fmt.Errorf("%s: %w", executable, err)
		}
	}
	return nil
}

func loadArchive(path string) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}
	return pack()
}

type goModule struct {
	Path      string
	Version   string
	Dir       string
	GoVersion string
	Main      bool
	Replace   *goModule
}

type goPackage struct {
	ImportPath string
	Dir        string
	Standard   bool
	Module     *goModule

	GoFiles, SFiles, HFiles, SysoFiles, EmbedFiles []string
}

func pack() ([]byte, error) {
	packages, err := listPackages()
	if err != nil {
		return nil, err
	}
	goMod, err := os.ReadFile("go.mod")
	if err != nil {
		return nil, err
	}
	files := map[string]string{}
	modules := map[string]*goModule{}
	imports := map[string][]string{}
	for _, pkg := range packages {
		if pkg.Module.Replace != nil {
			return nil, fmt.Errorf("%s is replaced in go.mod, which native builds do not support", pkg.Module.Path)
		}
		base := path.Join("vendor", pkg.ImportPath)
		if pkg.Module.Main {
			base = strings.TrimPrefix(strings.TrimPrefix(pkg.ImportPath, pkg.Module.Path), "/")
		} else {
			modules[pkg.Module.Path] = pkg.Module
			if !slices.Contains(imports[pkg.Module.Path], pkg.ImportPath) {
				imports[pkg.Module.Path] = append(imports[pkg.Module.Path], pkg.ImportPath)
			}
		}
		for _, name := range slices.Concat(pkg.GoFiles, pkg.SFiles, pkg.HFiles, pkg.SysoFiles, pkg.EmbedFiles) {
			files[path.Join(base, filepath.ToSlash(name))] = filepath.Join(pkg.Dir, name)
		}
	}
	for _, module := range modules {
		if err := addLicences(files, module); err != nil {
			return nil, err
		}
	}
	list, err := vendorList(goMod, modules, imports)
	if err != nil {
		return nil, err
	}
	return writeArchive(files, map[string][]byte{"go.mod": goMod, "vendor/modules.txt": list})
}

// listPackages returns every package outside the standard library that geblang uses on any target.
func listPackages() ([]goPackage, error) {
	var group sync.WaitGroup
	lists := make([][]goPackage, len(enginesrc.Targets))
	errs := make([]error, len(enginesrc.Targets))
	for i, target := range enginesrc.Targets {
		group.Go(func() { lists[i], errs[i] = listFor(target) })
	}
	group.Wait()
	return slices.Concat(lists...), errors.Join(errs...)
}

func listFor(target string) ([]goPackage, error) {
	list := exec.Command("go", "list", "-deps", "-json=ImportPath,Dir,Standard,Module,GoFiles,SFiles,HFiles,SysoFiles,EmbedFiles", mainPackage)
	goos, arch, _ := strings.Cut(target, "/")
	list.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+arch, "CGO_ENABLED=0")
	list.Stderr = os.Stderr
	output, err := list.Output()
	if err != nil {
		return nil, fmt.Errorf("go list for %s: %w", target, err)
	}
	var packages []goPackage
	for decoder := json.NewDecoder(bytes.NewReader(output)); ; {
		var pkg goPackage
		if err := decoder.Decode(&pkg); err == io.EOF {
			return packages, nil
		} else if err != nil {
			return nil, err
		}
		if !pkg.Standard {
			packages = append(packages, pkg)
		}
	}
}

var licenceName = regexp.MustCompile(`(?i)^(?:licen[cs]e|copying|copyright|notice|patents|authors|contributors)`)

func addLicences(files map[string]string, module *goModule) error {
	entries, err := os.ReadDir(module.Dir)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range entries {
		if entry.Type().IsRegular() && licenceName.MatchString(entry.Name()) && path.Ext(entry.Name()) != ".go" {
			files[path.Join("vendor", module.Path, entry.Name())] = filepath.Join(module.Dir, entry.Name())
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%s has no licence file, so its source cannot be included", module.Path)
	}
	return nil
}

// vendorList writes vendor/modules.txt, which the go command checks against go.mod.
func vendorList(goMod []byte, modules map[string]*goModule, imports map[string][]string) ([]byte, error) {
	parsed, err := modfile.Parse("go.mod", goMod, nil)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	required := map[string]bool{}
	slices.SortFunc(parsed.Require, func(a, b *modfile.Require) int { return cmp.Compare(a.Mod.Path, b.Mod.Path) })
	for _, requirement := range parsed.Require {
		name := requirement.Mod.Path
		required[name] = true
		fmt.Fprintf(&out, "# %s %s\n## explicit", name, requirement.Mod.Version)
		if module := modules[name]; module != nil && module.GoVersion != "" {
			fmt.Fprintf(&out, "; go %s", module.GoVersion)
		}
		out.WriteString("\n")
		slices.Sort(imports[name])
		for _, pkg := range imports[name] {
			out.WriteString(pkg + "\n")
		}
	}
	for name := range modules {
		if !required[name] {
			return nil, fmt.Errorf("%s is not listed in go.mod; run go mod tidy", name)
		}
	}
	return out.Bytes(), nil
}

// writeArchive compresses files in parallel, and in name order so that the same source gives the same archive.
func writeArchive(files map[string]string, contents map[string][]byte) ([]byte, error) {
	var names []string
	for name := range files {
		names = append(names, name)
	}
	for name := range contents {
		names = append(names, name)
	}
	slices.Sort(names)
	compressed := make([][]byte, len(names))
	errs := make([]error, len(names))
	var group sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, name := range names {
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			data, ok := contents[name]
			if !ok {
				data, errs[i] = os.ReadFile(files[name])
			}
			if errs[i] == nil {
				compressed[i], errs[i] = zipOne(name, data)
			}
		})
	}
	group.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, one := range compressed {
		reader, err := zip.NewReader(bytes.NewReader(one), int64(len(one)))
		if err != nil {
			return nil, err
		}
		if err := archive.Copy(reader.File[0]); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func zipOne(name string, data []byte) ([]byte, error) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	entry, err := archive.Create(name)
	if err != nil {
		return nil, err
	}
	if _, err := entry.Write(data); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
