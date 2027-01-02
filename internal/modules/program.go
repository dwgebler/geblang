package modules

import (
	"errors"
	"fmt"
	"sync"
)

// Program holds the modules one program has imported, so that a name never stands for two files.
type Program struct {
	entry Importer
	// names answers which module names are built in; made when first needed.
	names *Resolver

	mu        sync.RWMutex
	files     map[string]chosenFile
	importers map[string]Importer
	checked   map[importEdge]struct{}
	// bundled holds the loaded modules whose file is the stdlib's own.
	bundled map[string]bool
}

type chosenFile struct {
	path string
	by   string
}

type importEdge struct{ importer, module string }

// ClashError reports one module name that resolved to two files.
type ClashError struct {
	Module        string
	first, second chosenFile
}

func (e *ClashError) Error() string {
	paths := [2]string{absOrClean(e.first.path), absOrClean(e.second.path)}
	width := max(len(paths[0]), len(paths[1]))
	return fmt.Sprintf("module %q resolves to two different files:\n  %-*s   (imported by %s)\n  %-*s   (imported by %s)\nrename one of them, or import the app's module by its full package name",
		e.Module, width, paths[0], e.first.by, width, paths[1], e.second.by)
}

// NewProgram starts a program whose entry file is entry.
func NewProgram(entry Importer) *Program {
	return &Program{entry: entry, files: map[string]chosenFile{}, importers: map[string]Importer{}, checked: map[importEdge]struct{}{}, bundled: map[string]bool{}}
}

// Entry returns the program's entry file.
func (p *Program) Entry() Importer { return p.entry }

// NameEntry sets how errors name the entry file; call it before the program runs.
func (p *Program) NameEntry(name string) { p.entry.Name = name }

// Importer returns the module named module as an importer, or the entry file when no such module was imported.
func (p *Program) Importer(module string) Importer {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.importer(module)
}

func (p *Program) importer(module string) Importer {
	if found, ok := p.importers[module]; ok {
		return found
	}
	return p.entry
}

// Resolve finds the file that from's import of canonical loads.
func (p *Program) Resolve(from Importer, canonical string) (string, error) {
	path, err := from.Resolver().Resolve(canonical)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return path, p.choose(from, canonical, path)
}

func (p *Program) choose(from Importer, canonical, path string) error {
	if p.names == nil {
		p.names = p.entry.Resolver()
	}
	if confinedToBundle() || p.names.IsReservedModuleName(canonical) {
		return nil
	}
	chosen, ok := p.files[canonical]
	if !ok {
		p.files[canonical] = chosenFile{path: path, by: from.Name}
		return nil
	}
	if !samePath(chosen.path, path) {
		return &ClashError{Module: canonical, first: chosen, second: chosenFile{path: path, by: from.Name}}
	}
	return nil
}

// Loading records the module that from imported as canonical from file, before its own imports run.
func (p *Program) Loading(from Importer, canonical, file string) Importer {
	module := from.Imported(canonical, file)
	p.mu.Lock()
	p.importers[canonical] = module
	if p.names == nil {
		p.names = p.entry.Resolver()
	}
	p.bundled[canonical] = p.names.underStdlib(file)
	p.mu.Unlock()
	return module
}

// Bundled reports whether the loaded module of that name is the stdlib's own source, not a file of the program's.
func (p *Program) Bundled(module string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.bundled[module] && p.entry.Name != module
}

// Check reports a clash when module's import of canonical, already loaded by name, resolves to another file.
func (p *Program) Check(module, canonical string) error {
	edge := importEdge{importer: module, module: canonical}
	p.mu.RLock()
	_, done := p.checked[edge]
	from := p.importer(module)
	p.mu.RUnlock()
	if done {
		return nil
	}
	if _, err := p.Resolve(from, canonical); err != nil {
		var clash *ClashError
		if errors.As(err, &clash) {
			return err
		}
	}
	p.mu.Lock()
	p.checked[edge] = struct{}{}
	p.mu.Unlock()
	return nil
}

// Step is one import met while walking a program.
type Step struct {
	Import
	From     Importer
	FromFile string
	// Lazy marks an import that is reached only once a body runs.
	Lazy bool
	// File is the file the import loads and Loaded the same file as an importer, unless Err is set.
	File   string
	Loaded Importer
	Err    error
}

// Walk visits every import a program reaches in load order: top-level imports depth first, then those inside bodies.
func (p *Program) Walk(file string, imports func(file string) ([]Import, error), visit func(Step) (bool, error)) error {
	type nested struct {
		from Importer
		file string
		imp  Import
	}
	var later []nested
	lazy := false
	walked := map[string]bool{}
	var walk func(from Importer, file string) error
	follow := func(from Importer, file string, imp Import) error {
		step := Step{Import: imp, From: from, FromFile: file, Lazy: lazy}
		path, err := p.Resolve(from, imp.Module)
		step.File, step.Err = path, err
		if err == nil {
			step.Loaded = from.Imported(imp.Module, path)
		}
		descend, err := visit(step)
		if err != nil || !descend || step.Err != nil {
			return err
		}
		return walk(step.Loaded, path)
	}
	walk = func(from Importer, file string) error {
		key := absOrClean(file)
		if walked[key] {
			return nil
		}
		walked[key] = true
		found, err := imports(file)
		if err != nil {
			return err
		}
		for _, imp := range found {
			if imp.Nested {
				later = append(later, nested{from: from, file: file, imp: imp})
			} else if err := follow(from, file, imp); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(p.entry, file); err != nil {
		return err
	}
	lazy = true
	for len(later) > 0 {
		next := later[0]
		later = later[1:]
		if err := follow(next.from, next.file, next.imp); err != nil {
			return err
		}
	}
	return nil
}
