package check

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"geblang/internal/ast"
	"geblang/internal/desugar"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

// ModuleCache memoises parsed module sources so successive
// cross-module checks don't re-parse the same file on every keystroke.
// Entries are invalidated by mtime; the cache is safe for concurrent
// reads via the embedded sync.Mutex.
type ModuleCache struct {
	mu       sync.Mutex
	entries  map[string]moduleCacheEntry
	analyses map[analysisKey]memoAnalysis
	parsed   map[string]parsedModule
}

// parsedModule is an import-checked parse waiting for the loader, which compiles it instead of parsing again.
type parsedModule struct {
	source  []byte
	program *ast.Program
}

func (c *ModuleCache) offerParsed(path string, source []byte, program *ast.Program) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.parsed == nil {
		c.parsed = map[string]parsedModule{}
	}
	c.parsed[absPath(path)] = parsedModule{source: source, program: program}
}

// TakeParsed hands over the import check's parse of path once, and only while source is what it parsed.
func (c *ModuleCache) TakeParsed(path string, source []byte) (*ast.Program, bool) {
	if c == nil {
		return nil, false
	}
	key := absPath(path)
	c.mu.Lock()
	defer c.mu.Unlock()
	held, ok := c.parsed[key]
	if !ok {
		return nil, false
	}
	delete(c.parsed, key)
	if !bytes.Equal(held.source, source) {
		return nil, false
	}
	return held.program, true
}

// Release drops every held parse; a later check re-parses what it needs.
func (c *ModuleCache) Release() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]moduleCacheEntry{}
	c.parsed = nil
}

// Held reports how many parses the cache keeps.
func (c *ModuleCache) Held() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries) + len(c.parsed)
}

type moduleCacheEntry struct {
	mtime       time.Time
	program     *ast.Program
	exports     map[string]struct{}
	parseErrors []string
	hash        [32]byte
	imports     []modules.Import
}

// NewModuleCache returns an empty cache ready to use.
func NewModuleCache() *ModuleCache {
	return &ModuleCache{entries: map[string]moduleCacheEntry{}}
}

// importsOf memoises modules.ImportsOf on a cache entry, which dependency walks revisit once per importing module.
func (c *ModuleCache) importsOf(path string, entry moduleCacheEntry) []modules.Import {
	if entry.imports != nil {
		return entry.imports
	}
	imports := modules.ImportsOf(entry.program)
	if imports == nil {
		imports = []modules.Import{}
	}
	c.mu.Lock()
	if current, ok := c.entries[path]; ok && current.program == entry.program {
		current.imports = imports
		c.entries[path] = current
	}
	c.mu.Unlock()
	return imports
}

// errModuleParse marks a module whose partial parse must not feed analysis, so its parse errors are reported without knock-on errors.
var errModuleParse = errors.New("module does not parse")

func (c *ModuleCache) load(path string) (*ast.Program, map[string]struct{}, error) {
	entry, err := c.entry(path)
	if err != nil {
		return nil, nil, err
	}
	if len(entry.parseErrors) > 0 {
		return nil, nil, errModuleParse
	}
	return entry.program, entry.exports, nil
}

func (c *ModuleCache) entry(path string) (moduleCacheEntry, error) {
	info, err := os.Stat(path)
	if err != nil {
		return moduleCacheEntry{}, err
	}
	c.mu.Lock()
	if entry, ok := c.entries[path]; ok && entry.mtime.Equal(info.ModTime()) {
		c.mu.Unlock()
		return entry, nil
	}
	c.mu.Unlock()
	source, err := os.ReadFile(path)
	if err != nil {
		return moduleCacheEntry{}, err
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	// A type another file reads from this module must not name a built-in module through this file's import alias.
	desugar.ModuleTypeNames(program, nil)
	desugar.TypeParamsHideNames(program, nil)
	entry := moduleCacheEntry{mtime: info.ModTime(), program: program, exports: semantic.ModuleExports(program), parseErrors: p.Errors(), hash: sha256.Sum256(source)}
	c.mu.Lock()
	c.entries[path] = entry
	c.mu.Unlock()
	return entry, nil
}

// checkCrossModuleSymbols flags `foo.bar()` where `foo` is a resolved
// import but `bar` is not exported by `foo`'s module. Native modules
// look up their export set in opts.NativeSymbols; source modules load
// their AST via opts.Resolver and ModuleCache.
func checkCrossModuleSymbols(file string, program *ast.Program, opts Options) []Diagnostic {
	aliases := withAmbientNamespaces(collectImportAliases(program))
	// A local binding whose name matches an imported module shadows it
	// (lexical scope wins), so `name.member` resolves to the local, not
	// the module. Drop shadowed aliases to avoid false positives.
	for name := range collectDeclaredNames(program) {
		delete(aliases, name)
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	diags := checkFromImportSymbols(program, opts, cache)
	if len(aliases) == 0 {
		return diagsWithFile(diags, file)
	}
	collector := &crossModuleCollector{aliases: aliases, opts: opts, cache: cache}
	(&astVisitor{expr: collector.visit}).program(program)
	return diagsWithFile(append(diags, collector.diags...), file)
}

// checkFromImportSymbols flags each `from M import N` whose N is not
// exported by M. Uses opts.NativeSymbols for native modules and the
// module cache for project modules.
func checkFromImportSymbols(program *ast.Program, opts Options, cache *ModuleCache) []Diagnostic {
	diags := []Diagnostic{}
	for _, stmt := range program.Statements {
		from, ok := stmt.(*ast.FromImportStatement)
		if !ok {
			continue
		}
		canonical := joinPath(from.Path)
		if canonical == "" {
			continue
		}
		native := IsNativeImport(canonical)
		exports, lookup := resolveExportSet(canonical, native, opts, cache)
		if !lookup {
			continue
		}
		var typeAliases map[string]string
		if !native {
			typeAliases = (&crossTypeCollector{opts: opts, cache: cache}).typeAliasNames(importAlias{canonical: canonical})
		}
		for _, item := range from.Names {
			if item.Name == nil {
				continue
			}
			if _, exists := exports[item.Name.Value]; exists {
				continue
			}
			if _, isAlias := typeAliases[item.Name.Value]; isAlias {
				continue
			}
			diags = append(diags, Diagnostic{
				Line:     item.Name.Token.Line,
				Column:   item.Name.Token.Column,
				Severity: SeverityError,
				Rule:     "import",
				Message:  fmt.Sprintf("%s has no exported member %s", canonical, item.Name.Value) + shadowNote(canonical, opts),
			})
		}
	}
	return diags
}

func resolveExportSet(canonical string, native bool, opts Options, cache *ModuleCache) (map[string]struct{}, bool) {
	var nativeExports map[string]struct{}
	if native && opts.NativeSymbols != nil {
		if symbols, ok := opts.NativeSymbols[canonical]; ok && len(symbols) > 0 {
			nativeExports = symbols
		}
	}
	if opts.Resolver != nil {
		if path, err := opts.Resolver.Chosen(canonical); err == nil {
			if _, exports, err := cache.load(path); err == nil {
				// Dual-name module: stdlib wraps a native of the same name.
				// Surface both sets so callers can reach either.
				if nativeExports != nil {
					merged := make(map[string]struct{}, len(exports)+len(nativeExports))
					for k := range nativeExports {
						merged[k] = struct{}{}
					}
					for k := range exports {
						merged[k] = struct{}{}
					}
					return merged, true
				}
				return exports, true
			}
		}
	}
	if nativeExports != nil {
		return nativeExports, true
	}
	return nil, false
}

func shadowNote(canonical string, opts Options) string {
	if opts.Resolver == nil {
		return ""
	}
	return opts.Resolver.ShadowNote(canonical)
}

func shadowNoteFunc(opts Options) func(string) string {
	return func(canonical string) string { return shadowNote(canonical, opts) }
}

func diagsWithFile(diags []Diagnostic, file string) []Diagnostic {
	for i := range diags {
		if diags[i].File == "" {
			diags[i].File = file
		}
	}
	return diags
}

type importAlias struct {
	canonical string
	// types is the prefix this import's types carry.
	types   string
	native  bool
	ambient bool
}

func collectImportAliases(program *ast.Program) map[string]importAlias {
	out := map[string]importAlias{}
	for _, stmt := range program.Statements {
		if imp, ok := stmt.(*ast.ImportStatement); ok {
			canonical := joinPath(imp.Path)
			out[imp.ModuleName()] = importAlias{canonical: canonical, native: IsNativeImport(canonical), types: imp.TypeQualifier()}
		}
	}
	return out
}

// withAmbientNamespaces adds string and bytes, whose statics resolve without an import.
func withAmbientNamespaces(aliases map[string]importAlias) map[string]importAlias {
	for _, ambient := range []string{"string", "bytes"} {
		if _, imported := aliases[ambient]; !imported {
			aliases[ambient] = importAlias{canonical: ambient, native: true, ambient: true}
		}
	}
	return aliases
}

// collectDeclaredNames gathers every name a binding construct introduces anywhere in the program.
func collectDeclaredNames(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	(&astVisitor{binding: func(name string) { names[name] = true }}).program(program)
	return names
}

func joinPath(path []string) string {
	if len(path) == 0 {
		return ""
	}
	out := path[0]
	for _, p := range path[1:] {
		out += "." + p
	}
	return out
}

type crossModuleCollector struct {
	aliases map[string]importAlias
	opts    Options
	cache   *ModuleCache
	diags   []Diagnostic
	typeOf  map[*ast.SelectorExpression]bool
}

func (c *crossModuleCollector) visit(expr ast.Expression) {
	sel, ok := expr.(*ast.SelectorExpression)
	if !ok {
		return
	}
	if inner, isSelector := sel.Object.(*ast.SelectorExpression); isSelector && sel.Name != nil && sel.Name.Value == "type" && !sel.Optional {
		if c.typeOf == nil {
			c.typeOf = map[*ast.SelectorExpression]bool{}
		}
		c.typeOf[inner] = true
	}
	ident, ok := sel.Object.(*ast.Identifier)
	if !ok {
		return
	}
	alias, ok := c.aliases[ident.Value]
	if !ok {
		return
	}
	if sel.Name == nil {
		return
	}
	name := sel.Name.Value
	if name == "" || alias.ambient && name == "type" {
		return
	}
	if c.symbolExists(alias, name) {
		return
	}
	if c.typeOf[sel] && !alias.native {
		if _, isAlias := (&crossTypeCollector{opts: c.opts, cache: c.cache}).typeAliasNames(alias)[name]; isAlias {
			return
		}
	}
	c.diags = append(c.diags, Diagnostic{
		Line:     sel.Name.Token.Line,
		Column:   sel.Name.Token.Column,
		Severity: SeverityError,
		Rule:     "import",
		Message:  fmt.Sprintf("%s has no exported member %s", alias.canonical, name) + shadowNote(alias.canonical, c.opts),
	})
}

func (c *crossModuleCollector) symbolExists(alias importAlias, name string) bool {
	exports, ok := resolveExportSet(alias.canonical, alias.native, c.opts, c.cache)
	if !ok {
		return true
	}
	_, exists := exports[name]
	return exists
}
