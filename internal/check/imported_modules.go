package check

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
	"geblang/internal/token"
)

// ImportedModules reports errors in the project modules checked files import, transitively, and import cycles.
type ImportedModules struct {
	options  func(file string) Options
	checked  map[string]string
	programs map[string]*ast.Program
	edges    map[string][]importEdge
	walked   map[string]bool
	// dependency marks modules of other packages, whose parse errors alone are reported.
	dependency map[string]bool
	// inherited holds the resolver of an imported module: its own folder, then its first importer's paths, as the runtimes load it.
	inherited map[string]*modules.Resolver
	diags     []Diagnostic
}

type importEdge struct {
	canonical string
	target    string
	line      int
	column    int
}

// NewImportedModules starts a walk; options builds the check options for a file.
func NewImportedModules(options func(file string) Options) *ImportedModules {
	return &ImportedModules{options: options, checked: map[string]string{}, programs: map[string]*ast.Program{}, edges: map[string][]importEdge{}, walked: map[string]bool{}, dependency: map[string]bool{}, inherited: map[string]*modules.Resolver{}}
}

// AddChecked records a file the caller checked directly; program is nil when it failed to parse.
func (w *ImportedModules) AddChecked(file string, program *ast.Program) {
	key := absPath(file)
	w.checked[key] = file
	if program != nil {
		w.programs[key] = program
	}
}

// Diagnostics walks the imports of every checked file and returns the imported modules' errors and cycles.
func (w *ImportedModules) Diagnostics() []Diagnostic {
	roots := make([]string, 0, len(w.checked))
	for key := range w.checked {
		roots = append(roots, key)
	}
	sort.Strings(roots)
	for _, key := range roots {
		w.walk(key)
	}
	for _, key := range roots {
		file := w.checked[key]
		w.diags = append(w.diags, ModuleClashes(file, w.programs[key], w.options(file), false)...)
	}
	w.reportCycles(roots)
	return w.diags
}

func (w *ImportedModules) walk(key string) {
	if w.walked[key] {
		return
	}
	w.walked[key] = true
	program := w.programs[key]
	if program == nil {
		return
	}
	file := w.displayPath(key)
	opts := w.optionsFor(key, file)
	if opts.Resolver == nil {
		return
	}
	if w.dependency[key] {
		for _, path := range append(topLevelImportPaths(program), nestedImportPaths(program)...) {
			w.visitDependency(strings.Join(path, "."), opts)
		}
		return
	}
	for _, stmt := range program.Statements {
		path, tok := importPath(stmt)
		if len(path) == 0 {
			continue
		}
		canonical := strings.Join(path, ".")
		target, ok := projectModule(file, canonical, opts)
		if !ok {
			w.visitDependency(canonical, opts)
			continue
		}
		w.edges[key] = append(w.edges[key], importEdge{canonical: canonical, target: target, line: tok.Line, column: tok.Column})
		w.inherit(target, opts)
		w.visit(target)
	}
	w.diags = append(w.diags, MissingLazyImports(file, program, opts)...)
	// Nested imports load lazily, so they are checked but never close an import cycle.
	for _, path := range nestedImportPaths(program) {
		if target, ok := projectModule(file, strings.Join(path, "."), opts); ok {
			w.inherit(target, opts)
			w.visit(target)
		} else {
			w.visitDependency(strings.Join(path, "."), opts)
		}
	}
}

// visitDependency reports the parse errors of a package-dependency module and of the modules it imports, which the runtimes reject before running.
func (w *ImportedModules) visitDependency(canonical string, opts Options) {
	key, ok := sourceModule(canonical, opts)
	if !ok || w.walked[key] {
		return
	}
	if _, direct := w.checked[key]; direct {
		return
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	entry, err := cache.entry(key)
	if err != nil {
		return
	}
	w.dependency[key] = true
	w.inherit(key, opts)
	if len(entry.parseErrors) > 0 {
		w.walked[key] = true
		w.diags = append(w.diags, ParseDiagnostics(w.displayPath(key), entry.parseErrors)...)
		return
	}
	w.programs[key] = entry.program
	w.walk(key)
}

func topLevelImportPaths(program *ast.Program) [][]string {
	var paths [][]string
	for _, stmt := range program.Statements {
		if path, _ := importPath(stmt); len(path) > 0 {
			paths = append(paths, path)
		}
	}
	return paths
}

func (w *ImportedModules) visit(target string) {
	if _, direct := w.checked[target]; !direct && !w.walked[target] {
		w.checkImported(target)
	}
	w.walk(target)
}

func nestedImportPaths(program *ast.Program) [][]string {
	var paths [][]string
	(&astVisitor{block: func(block *ast.BlockStatement) {
		for _, stmt := range block.Statements {
			if path, _ := importPath(stmt); len(path) > 0 {
				paths = append(paths, path)
			}
		}
	}}).program(program)
	return paths
}

func (w *ImportedModules) checkImported(key string) {
	file := w.displayPath(key)
	source, err := os.ReadFile(file)
	if err != nil {
		w.walked[key] = true
		w.diags = append(w.diags, Diagnostic{File: file, Severity: SeverityError, Rule: "read", Message: err.Error()})
		return
	}
	opts := w.optionsFor(key, file)
	opts.Lint, opts.RunErrors = false, opts.Lint || opts.RunErrors
	program, diags := Source(file, string(source), opts)
	for _, d := range diags {
		if d.Severity == SeverityError {
			w.diags = append(w.diags, d)
		}
	}
	if program != nil {
		w.programs[key] = program
	}
}

func (w *ImportedModules) inherit(target string, importer Options) {
	if _, direct := w.checked[target]; direct || importer.Resolver == nil {
		return
	}
	if _, ok := w.inherited[target]; !ok {
		w.inherited[target] = importer.Resolver.Nested(target)
	}
}

func (w *ImportedModules) optionsFor(key, file string) Options {
	opts := w.options(file)
	if resolver, ok := w.inherited[key]; ok && opts.Resolver != nil {
		opts.Resolver = resolver
	}
	return opts
}

func (w *ImportedModules) displayPath(key string) string {
	if file, ok := w.checked[key]; ok {
		return file
	}
	if wd, err := os.Getwd(); err == nil {
		if rel, err := filepath.Rel(wd, key); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return key
}

// reportCycles flags each import that closes a cycle once, at the closing import statement.
func (w *ImportedModules) reportCycles(roots []string) {
	const (
		unvisited = iota
		active
		done
	)
	state := map[string]int{}
	var stack []string
	var names []string
	var visit func(key string)
	visit = func(key string) {
		state[key] = active
		stack = append(stack, key)
		for _, edge := range w.edges[key] {
			switch state[edge.target] {
			case active:
				start := 0
				for i, k := range stack {
					if k == edge.target {
						start = i
					}
				}
				chain := append(append([]string(nil), names[start:]...), edge.canonical)
				w.diags = append(w.diags, Diagnostic{
					File: w.displayPath(key), Line: edge.line, Column: edge.column,
					Severity: SeverityError, Rule: "import",
					Message: fmt.Sprintf("circular import detected for %s (%s)", edge.canonical, strings.Join(chain, " -> ")),
				})
			case unvisited:
				names = append(names, edge.canonical)
				visit(edge.target)
				names = names[:len(names)-1]
			}
		}
		stack = stack[:len(stack)-1]
		state[key] = done
	}
	for _, root := range roots {
		if state[root] == unvisited {
			names = append(names[:0], w.moduleName(root))
			visit(root)
		}
	}
}

func (w *ImportedModules) moduleName(key string) string {
	if program := w.programs[key]; program != nil {
		if name := DeclaredModuleName(program); name != "" {
			return name
		}
	}
	return strings.TrimSuffix(filepath.Base(key), ".gb")
}

func importPath(stmt ast.Statement) ([]string, token.Token) {
	switch s := stmt.(type) {
	case *ast.ImportStatement:
		return s.Path, s.Token
	case *ast.FromImportStatement:
		return s.Path, s.Token
	}
	return nil, token.Token{}
}

// projectModule resolves canonical to a source module of the importer's own project.
func projectModule(importer, canonical string, opts Options) (string, bool) {
	if IsNativeImport(canonical) {
		return "", false
	}
	if _, native := opts.NativeSymbols[canonical]; native {
		return "", false
	}
	resolution, err := opts.Resolver.Explain(canonical)
	if err != nil || resolution.Path == "" {
		return "", false
	}
	if fileUnderStdlib(resolution.Path, opts.Resolver) {
		return "", false
	}
	for _, candidate := range resolution.Candidates {
		if !candidate.Exists {
			continue
		}
		if candidate.Origin == "stdlib" {
			return "", false
		}
		if strings.HasPrefix(candidate.Origin, "package ") && !ownManifest(importer, candidate.Manifest, opts.Resolver) {
			return "", false
		}
		break
	}
	return absPath(resolution.Path), true
}

// sourceModule resolves canonical to a source module outside the standard library.
func sourceModule(canonical string, opts Options) (string, bool) {
	if IsNativeImport(canonical) {
		return "", false
	}
	if _, native := opts.NativeSymbols[canonical]; native {
		return "", false
	}
	resolution, err := opts.Resolver.Explain(canonical)
	if err != nil || resolution.Path == "" || fileUnderStdlib(resolution.Path, opts.Resolver) {
		return "", false
	}
	for _, candidate := range resolution.Candidates {
		if candidate.Exists {
			if candidate.Origin == "stdlib" {
				return "", false
			}
			break
		}
	}
	return absPath(resolution.Path), true
}

func ownManifest(importer, manifest string, resolver *modules.Resolver) bool {
	own, err := resolver.FindManifest(filepath.Dir(importer))
	if err != nil || own == nil {
		return false
	}
	return SameFilePath(own.Path, manifest)
}

func absPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}
