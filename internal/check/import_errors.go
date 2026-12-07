package check

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/embedfold"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
	"geblang/internal/token"
)

// ImportErrors returns the parse and analysis errors of the source modules program imports at top level, transitively; compiled reports a module whose current source already compiled, which is skipped with its imports.
func ImportErrors(program *ast.Program, opts Options, compiled func(path string, modulePaths []string) bool) []Diagnostic {
	if opts.Resolver == nil {
		return nil
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	seen := map[string]bool{}
	var diags []Diagnostic
	var walk func(program *ast.Program, resolver *modules.Resolver)
	walk = func(program *ast.Program, resolver *modules.Resolver) {
		for _, stmt := range program.Statements {
			path, _ := importPath(stmt)
			if len(path) == 0 {
				continue
			}
			file, err := resolver.Resolve(strings.Join(path, "."))
			if err != nil || fileUnderStdlib(file, resolver) {
				continue
			}
			key := absPath(file)
			if seen[key] {
				continue
			}
			seen[key] = true
			nested := modules.NewResolver(append([]string{filepath.Dir(file)}, resolver.ModulePaths...))
			if compiled != nil && compiled(file, nested.ModulePaths) {
				continue
			}
			entry, err := cache.entry(file)
			if err != nil {
				continue
			}
			if len(entry.parseErrors) > 0 {
				diags = append(diags, ParseDiagnostics(displayPath(key), entry.parseErrors)...)
				continue
			}
			diags = append(diags, importedModuleErrors(file, displayPath(key), nested, opts)...)
			walk(entry.program, nested)
		}
	}
	walk(program, opts.Resolver)
	return diags
}

// importedModuleErrors analyzes a fresh parse, since analysis annotates the AST that the shared module cache hands to other walks.
func importedModuleErrors(file, display string, resolver *modules.Resolver, opts Options) []Diagnostic {
	source, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	opts.Resolver = resolver
	opts.CrossModule = true
	opts.Lint = false
	key := newAnalysisKey(file, source, opts)
	key.importCheck = true
	if diags, ok := opts.ModuleCache.lookupAnalysis(key, display); ok {
		return diags
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil
	}
	var errs []Diagnostic
	records, foldDiags := embedfold.Fold(program, file, embedfold.Validate)
	if len(foldDiags) > 0 {
		for _, fd := range foldDiags {
			errs = append(errs, Diagnostic{File: display, Line: fd.Line, Column: fd.Column, Severity: SeverityError, Rule: "embed", Message: fd.Message})
		}
	}
	for _, d := range ModuleAnalysis(display, source, program, opts) {
		if d.Severity == SeverityError {
			errs = append(errs, d)
		}
	}
	errs = suppressEmbedFoldCascade(errs)
	opts.ModuleCache.storeAnalysis(key, display, errs)
	// Validate leaves placeholders where the loader inlines content, so only an embed-free tree is reusable.
	if len(records) == 0 && len(foldDiags) == 0 && len(errs) == 0 {
		opts.ModuleCache.offerParsed(file, source, program)
	}
	return errs
}

// ImportParseErrors reports, at each import in file, a source module reached through it that does not parse, as the runtimes report it.
func ImportParseErrors(file string, program *ast.Program, opts Options) []Diagnostic {
	if opts.Resolver == nil || program == nil {
		return nil
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	var diags []Diagnostic
	for _, imp := range importStatements(program) {
		seen := map[string]bool{absPath(file): true}
		if message, broken := brokenImport(strings.Join(imp.path, "."), opts.Resolver, cache, seen); broken {
			diags = append(diags, Diagnostic{File: file, Line: imp.tok.Line, Column: imp.tok.Column, Severity: SeverityError, Rule: "parse", Message: message})
		}
	}
	return diags
}

// brokenImport finds the first module in canonical's import closure that fails to parse, worded as a lazy import's RuntimeError.
func brokenImport(canonical string, resolver *modules.Resolver, cache *ModuleCache, seen map[string]bool) (string, bool) {
	key, ok := sourceModule(canonical, Options{Resolver: resolver})
	if !ok || seen[key] {
		return "", false
	}
	seen[key] = true
	entry, err := cache.entry(key)
	if err != nil {
		return "", false
	}
	if len(entry.parseErrors) > 0 {
		lines := make([]string, 0, len(entry.parseErrors))
		for _, d := range ParseDiagnostics(displayPath(key), entry.parseErrors) {
			lines = append(lines, fmt.Sprintf("%s:%d:%d: %s", d.File, d.Line, d.Column, d.Message))
		}
		return "parse module " + canonical + ": " + strings.Join(lines, "\n"), true
	}
	nested := modules.NewResolver(append([]string{filepath.Dir(key)}, resolver.ModulePaths...))
	for _, imp := range cache.importsOf(key, entry) {
		if message, broken := brokenImport(strings.Join(imp.path, "."), nested, cache, seen); broken {
			return message, true
		}
	}
	return "", false
}

type importStatement struct {
	path []string
	tok  token.Token
}

func importStatements(program *ast.Program) []importStatement {
	var out []importStatement
	add := func(stmts []ast.Statement) {
		for _, stmt := range stmts {
			if path, tok := importPath(stmt); len(path) > 0 {
				out = append(out, importStatement{path: path, tok: tok})
			}
		}
	}
	add(program.Statements)
	(&astVisitor{block: func(block *ast.BlockStatement) { add(block.Statements) }}).program(program)
	return out
}

// ParseDiagnostics converts parser messages for file into parse-rule error diagnostics.
func ParseDiagnostics(file string, messages []string) []Diagnostic {
	diags := make([]Diagnostic, 0, len(messages))
	for _, msg := range messages {
		line, col, text := parseParserError(msg)
		diags = append(diags, Diagnostic{File: file, Line: line, Column: col, Severity: SeverityError, Rule: "parse", Message: text})
	}
	return diags
}

// ModuleParseErrors parses the module at path and returns its parse errors.
func ModuleParseErrors(path string, cache *ModuleCache) []Diagnostic {
	if cache == nil {
		cache = NewModuleCache()
	}
	entry, err := cache.entry(path)
	if err != nil {
		return nil
	}
	return ParseDiagnostics(displayPath(absPath(path)), entry.parseErrors)
}

func displayPath(abs string) string {
	if wd, err := filepath.Abs("."); err == nil {
		if rel, err := filepath.Rel(wd, abs); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return abs
}
