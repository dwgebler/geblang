package check

import (
	"os"
	"path/filepath"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/embedfold"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

// ImportErrors returns the parse and analysis errors of the source modules program imports at top level, transitively; compiled reports a module whose current source already compiled, which is skipped with its imports.
func ImportErrors(program *ast.Program, opts Options, compiled func(path string) bool) []Diagnostic {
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
			if compiled != nil && compiled(file) {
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
			nested := modules.NewResolver(append([]string{filepath.Dir(file)}, resolver.ModulePaths...))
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
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil
	}
	var errs []Diagnostic
	if _, foldDiags := embedfold.Fold(program, file, embedfold.Validate); len(foldDiags) > 0 {
		for _, fd := range foldDiags {
			errs = append(errs, Diagnostic{File: display, Line: fd.Line, Column: fd.Column, Severity: SeverityError, Rule: "embed", Message: fd.Message})
		}
	}
	opts.Resolver = resolver
	opts.CrossModule = true
	opts.Lint = false
	for _, d := range CrossModuleAnalysis(display, program, opts) {
		if d.Severity == SeverityError {
			errs = append(errs, d)
		}
	}
	return suppressEmbedFoldCascade(errs)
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
