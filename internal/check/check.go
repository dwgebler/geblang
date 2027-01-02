// Package check is the shared static-analysis pipeline used by both
// `geblang check` (CLI) and the LSP server. It runs parse, semantic
// analysis, import resolution, bytecode compilation (for the type
// checks the semantic pass misses), and optional lint rules over a
// single Geblang source file.
package check

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"geblang/internal/analysis"
	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/desugar"
	"geblang/internal/embedfold"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/semantic"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

// Severity classifies a diagnostic.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Diagnostic is a single check finding.
type Diagnostic struct {
	File     string   `json:"file"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Severity Severity `json:"severity"`
	Rule     string   `json:"rule,omitempty"`
	Message  string   `json:"message"`
}

// String renders the diagnostic in the geblang-check CLI's traditional
// `file:line:col: severity[rule]: message` format.
func (d Diagnostic) String() string {
	prefix := d.File
	if d.Line > 0 {
		prefix = fmt.Sprintf("%s:%d:%d", prefix, d.Line, d.Column)
	}
	if prefix == "" {
		return fmt.Sprintf("%s: %s", d.Severity, d.Message)
	}
	if d.Rule != "" {
		return fmt.Sprintf("%s: %s[%s]: %s", prefix, d.Severity, d.Rule, d.Message)
	}
	return fmt.Sprintf("%s: %s: %s", prefix, d.Severity, d.Message)
}

// Options controls which checks run.
type Options struct {
	// Lint runs the optional lint rules (unused-import, unreachable).
	Lint bool
	// RunErrors reports certain errors that a run leaves until the line is reached; Lint includes them.
	RunErrors bool
	// Resolver, when non-nil, is the module resolver used for import
	// checks. When nil, callers should leave imports unchecked or build
	// a default resolver via NewDefaultResolver.
	Resolver *modules.Resolver
	// CrossModule turns on cross-module symbol checks (foo.bar where
	// bar is not exported by foo). Requires Resolver.
	CrossModule bool
	// NativeSymbols, when non-nil, lists the exported function names
	// for each native module name. Used by cross-module checks. The
	// LSP populates this from internal/lsp/catalog.go.
	NativeSymbols map[string]map[string]struct{}
	// ModuleCache, when non-nil, caches parsed module sources keyed by
	// absolute path so successive cross-module checks don't re-parse.
	ModuleCache *ModuleCache
	// Earlier holds the type declarations earlier REPL lines made.
	Earlier []ast.Statement
	// Restriction, when non-nil, reports what this restricted-mode policy denies.
	Restriction *native.Restriction
}

// TypeAliasLookup resolves the exported type aliases that program's imports refer to.
func TypeAliasLookup(program *ast.Program, resolver *modules.Resolver, cache *ModuleCache) typealias.Lookup {
	if resolver == nil {
		return nil
	}
	if cache == nil {
		return TypeAliasLookupRecording(program, resolver, nil)
	}
	return analysis.TypeLookup(program, sourceModules(following(program, resolver, cache), cache))
}

// following returns resolver answering Chosen for the modules that program's imports lead to, as the runtimes load them.
func following(program *ast.Program, resolver *modules.Resolver, cache *ModuleCache) *modules.Resolver {
	return resolver.Following(program, func(file string) []modules.Import {
		entry, err := cache.entry(file)
		if err != nil {
			return nil
		}
		return cache.importsOf(file, entry)
	})
}

// ClassRelations reads the ancestry of imported types from the files that program's imports lead to.
func ClassRelations(program *ast.Program, resolver *modules.Resolver, cache *ModuleCache) bytecode.ClassRelations {
	if resolver == nil {
		return nil
	}
	if cache == nil {
		cache = NewModuleCache()
	}
	return semantic.Descent(sourceProgramLoader(Options{Resolver: following(program, resolver, cache)}, cache))
}

// sourceModules reads imported modules through resolver and cache.
func sourceModules(resolver *modules.Resolver, cache *ModuleCache) analysis.Modules {
	load := sourceProgramLoader(Options{Resolver: resolver}, cache)
	return analysis.Modules{Resolve: found(resolver.Resolve), Load: load, Aliases: typealias.NewSourceLookup(load).Target}
}

func found(resolve func(string) (string, error)) func(string) (string, bool) {
	return func(canonical string) (string, bool) {
		path, err := resolve(canonical)
		return path, err == nil
	}
}

// TypeAliasLookupRecording reads imported aliases from disk through the shared per-file cache, reporting each module it consults to record.
func TypeAliasLookupRecording(program *ast.Program, resolver *modules.Resolver, record typealias.SourceRecorder) typealias.Lookup {
	return aliasLookup(program, resolver.FollowingFiles(program), record)
}

// CachedTypeAliasLookup is TypeAliasLookup for a program analysed before, where chosen holds the file each module then came from.
func CachedTypeAliasLookup(program *ast.Program, resolver *modules.Resolver, chosen map[string]string) typealias.Lookup {
	return aliasLookup(program, resolver.Choosing(program, chosen), nil)
}

func aliasLookup(program *ast.Program, resolver *modules.Resolver, record typealias.SourceRecorder) typealias.Lookup {
	return analysis.TypeLookup(program, analysis.Modules{Resolve: found(resolver.Resolve), Aliases: typealias.NewFileLookup(found(resolver.Chosen), false, record).Target, Record: record})
}

// NewDefaultResolver returns a resolver rooted at the file's directory.
// Mirrors the per-file behaviour of the legacy `checkResolver` helper.
func NewDefaultResolver(file string) *modules.Resolver {
	return modules.NewImportResolver(file, []string{filepath.Dir(file)})
}

// NewAnalyzer returns the analyser of program with the checks opts selects; its imports must be readable through opts.Resolver.
func NewAnalyzer(program *ast.Program, opts Options) *semantic.Analyzer {
	analyzer := semantic.New()
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	if opts.Resolver != nil {
		opts.Resolver = following(program, opts.Resolver, cache)
		reach := sourceModules(opts.Resolver, cache)
		reach.Earlier = opts.Earlier
		analyzer = analysis.NewAnalyzer(program, reach)
	} else {
		desugar.TypeParamsHideNames(program, nil)
	}
	if opts.Lint {
		analyzer.EnableUnsetFieldWarnings()
		analyzer.EnableMissingMemberWarnings()
	}
	if opts.Lint || opts.RunErrors {
		analyzer.EnableMissingMethodReports()
	}
	if opts.CrossModule {
		analyzer.EnableMethodChecks()
		if opts.Resolver != nil {
			restore := semantic.SetParamsApart(program)
			graph := buildClassGraph(analysis.WithEarlier(program, opts.Earlier), opts, cache)
			restore()
			analyzer.SetClassSurfaceResolver(graph.surface)
			analyzer.SetNamesNoMethodResolver(graph.namesNoMethod)
			analyzer.SetUnknownFieldResolver(graph.unknownField)
			analyzer.SetResultOverrideResolver(graph.resultOverridden)
			analyzer.SetEnumTypeResolver(graph.isEnum)
			analyzer.SetClassMethodSignatureResolver(graph.methodSignatures)
			analyzer.SetStaticMethodSignatureResolver(graph.staticMethodSignatures)
			analyzer.SetClassFieldTypeResolver(graph.fieldType)
			analyzer.SetBoundClassFieldTypeResolver(graph.boundFieldType)
			analyzer.SetClassStaticMemberResolver(graph.staticMember)
			analyzer.SetModuleFunctionSignatureResolver(moduleFunctionResolver(program, opts, cache, graph))
			analyzer.SetModuleMemberResolver(func(canonical, name string) (bool, bool) {
				exports, ok := resolveExportSet(canonical, IsNativeImport(canonical), opts, cache)
				if !ok {
					return false, false
				}
				_, exists := exports[name]
				return exists, true
			})
			analyzer.SetModuleNote(shadowNoteFunc(opts))
		}
	}
	return analyzer
}

// CrossModuleAnalysis runs the semantic analyzer (wired for cross-module
// class-method checks when opts.CrossModule and opts.Resolver are set) plus
// the standalone cross-module walkers (P1 unknown members, P5 unknown qualified
// types) over an already-parsed program. It does NOT run bytecode.Compile or
// lint; callers run those separately.
func CrossModuleAnalysis(file string, program *ast.Program, opts Options) []Diagnostic {
	diags := []Diagnostic{}
	if opts.ModuleCache == nil {
		opts.ModuleCache = NewModuleCache()
	}
	if opts.Resolver != nil {
		opts.Resolver = following(program, opts.Resolver, opts.ModuleCache)
	}
	analyzer := NewAnalyzer(program, opts)
	// The analyzer checks inferred arrow bodies; an arrow left untyped is reported by the compiler.
	_ = desugar.Arrows(program)
	for _, sd := range analyzer.Analyze(program) {
		severity := SeverityError
		if sd.Severity == semantic.SeverityWarning {
			severity = SeverityWarning
		}
		rule := "semantic"
		if sd.Rule != "" {
			rule = sd.Rule
		}
		diags = append(diags, Diagnostic{
			File: file, Line: sd.Line, Column: sd.Column,
			Severity: severity, Rule: rule, Message: sd.Message,
		})
	}
	if opts.Resolver != nil {
		diags = append(diags, checkReservedNames(file, program, opts)...)
		diags = append(diags, checkImports(file, program, opts)...)
		if opts.CrossModule {
			diags = append(diags, checkCrossModuleSymbols(file, program, opts)...)
			diags = append(diags, checkCrossModuleTypes(file, program, opts)...)
			diags = append(diags, checkInstanceofTypes(file, program, opts)...)
			diags = append(diags, checkCrossModuleLinkKinds(file, program, opts)...)
			diags = append(diags, checkCrossModuleInterfaceFields(file, program, opts)...)
			diags = append(diags, checkCrossModuleInterfaceDefaults(file, program, opts)...)
			diags = append(diags, checkCrossModuleInterfaceMethods(file, program, opts)...)
			diags = append(diags, checkQualifiedDecorators(file, program, opts)...)
		}
	}
	if len(diags) == 0 {
		return nil
	}
	written := semantic.WrittenTypeNames(program)
	for i := range diags {
		diags[i].Message = written(diags[i].Message)
	}
	return withoutRepeatedDiagnostics(diags)
}

// withoutRepeatedDiagnostics drops a diagnostic already reported at the same position, such as a compound write's read and write of one member.
func withoutRepeatedDiagnostics(diags []Diagnostic) []Diagnostic {
	type key struct {
		file, message string
		line, column  int
	}
	seen := map[key]bool{}
	out := diags[:0]
	for _, d := range diags {
		k := key{d.File, d.Message, d.Line, d.Column}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, d)
	}
	return out
}

// Source runs the configured checks against a single source file.
// Returns the parsed program (or nil on parse failure) and the
// accumulated diagnostics.
func Source(file, source string, opts Options) (*ast.Program, []Diagnostic) {
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, ParseDiagnostics(file, p.Errors())
	}
	// A same-module test file is analyzed merged with the module under
	// test so its private references resolve.
	analysisProgram := program
	if merged, ok := SameModuleTestProgram(file, program, opts.Resolver); ok {
		analysisProgram = merged
	} else if diags := sameModuleParseErrors(file, program, opts); len(diags) > 0 {
		return program, diags
	}
	diags := []Diagnostic{}
	diags = append(diags, restrictDiagnostics(file, program, opts)...)
	if _, foldDiags := embedfold.FoldUnder(opts.Restriction, analysisProgram, file, embedfold.Validate); len(foldDiags) > 0 {
		for _, fd := range foldDiags {
			diags = append(diags, Diagnostic{File: file, Line: fd.Line, Column: fd.Column, Severity: SeverityError, Rule: "embed", Message: fd.Message})
		}
	}
	// Analysis rewrites the program and adds inferred types, so written names are read first.
	var ambient []Diagnostic
	if opts.Lint {
		ambient = lintAmbientTypes(file, program, analysisProgram)
	}
	diags = append(diags, CrossModuleAnalysis(file, analysisProgram, opts)...)
	if _, compileErr := bytecode.CompileWithOptions(analysisProgram, []byte(source), file, bytecode.CompileOptions{NativeSymbols: opts.NativeSymbols, TypeAliasLookup: TypeAliasLookup(analysisProgram, opts.Resolver, opts.ModuleCache), ClassRelations: ClassRelations(analysisProgram, opts.Resolver, opts.ModuleCache), ModuleNote: shadowNoteFunc(opts)}); compileErr != nil {
		if d, ok := compileDiagnostic(file, compileErr); ok && !restatesDiagnostic(diags, d, source) {
			diags = append(diags, d)
		}
	}
	diags = suppressRedundantOverloadErrors(diags)
	diags = suppressEmbedFoldCascade(diags)
	if opts.Lint {
		diags = append(diags, lintProgram(file, source, program)...)
		diags = append(diags, ambient...)
	}
	for i := range diags {
		diags[i].Message = analysisProgram.WrittenNames(diags[i].Message)
	}
	return program, diags
}

// sameModuleParseErrors reports the parse errors of the module a same-module test file declares, since analysis without it misleads.
func sameModuleParseErrors(file string, program *ast.Program, opts Options) []Diagnostic {
	if opts.Resolver == nil || !strings.HasSuffix(file, "_test.gb") {
		return nil
	}
	canonical := DeclaredModuleName(program)
	if canonical == "" {
		return nil
	}
	modulePath, err := opts.Resolver.Resolve(canonical)
	if err != nil || SameFilePath(modulePath, file) {
		return nil
	}
	return ModuleParseErrors(modulePath, opts.ModuleCache)
}

// SameModuleTestProgram merges a `*_test.gb` file that declares
// `module X;` with the module source X resolves to, so the test's
// references to X's private members analyze and execute as if declared
// inside the module (the Go same-package test convention). Module
// declarations are stripped from the merged program so it runs as a
// script. Returns ok=false when the convention does not apply.
func SameModuleTestProgram(file string, program *ast.Program, resolver *modules.Resolver) (*ast.Program, bool) {
	if resolver == nil || !strings.HasSuffix(file, "_test.gb") {
		return nil, false
	}
	canonical := DeclaredModuleName(program)
	if canonical == "" {
		return nil, false
	}
	modulePath, err := resolver.Resolve(canonical)
	if err != nil {
		return nil, false
	}
	absModule, _ := filepath.Abs(modulePath)
	absTest, _ := filepath.Abs(file)
	if absModule == absTest {
		return nil, false
	}
	moduleSource, err := os.ReadFile(modulePath)
	if err != nil {
		return nil, false
	}
	mp := parser.New(lexer.New(string(moduleSource)))
	moduleProgram := mp.ParseProgram()
	if len(mp.Errors()) > 0 || DeclaredModuleName(moduleProgram) != canonical {
		return nil, false
	}
	merged := make([]ast.Statement, 0, len(moduleProgram.Statements)+len(program.Statements))
	merged = append(merged, withoutModuleDeclarations(moduleProgram.Statements)...)
	merged = append(merged, withoutModuleDeclarations(program.Statements)...)
	return &ast.Program{Statements: merged, MergedModule: canonical}, true
}

// DeclaredModuleName returns the program's `module X;` canonical name,
// or "" when the program is a plain script.
func DeclaredModuleName(program *ast.Program) string {
	return program.DeclaredModule()
}

func withoutModuleDeclarations(statements []ast.Statement) []ast.Statement {
	out := make([]ast.Statement, 0, len(statements))
	for _, stmt := range statements {
		if _, ok := stmt.(*ast.ModuleStatement); ok {
			continue
		}
		out = append(out, stmt)
	}
	return out
}

// checkReservedNames flags a user module that declares a reserved built-in
// name (native or stdlib, or the geblang namespace) and a `geblang.X` import
// whose target is not a built-in. Package-local declarations may use a
// built-in's short name when their canonical package path is distinct.
// stdlib-path files are exempt: they legitimately wrap native modules.
func checkReservedNames(file string, program *ast.Program, opts Options) []Diagnostic {
	if opts.Resolver == nil || fileUnderStdlib(file, opts.Resolver) {
		return nil
	}
	var diags []Diagnostic
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ModuleStatement:
			name := strings.Join(s.Path, ".")
			if opts.Resolver.IsReservedModuleName(CanonicalModuleName(file, name, opts.Resolver)) {
				diags = append(diags, Diagnostic{
					File: file, Line: s.Token.Line, Column: s.Token.Column,
					Severity: SeverityError, Rule: "module",
					Message: "module " + name + " shadows a reserved built-in module name; rename it (built-in module names and the geblang namespace are reserved)",
				})
			}
		case *ast.ImportStatement:
			if s.ForceBuiltin && !opts.Resolver.IsReservedModuleName(strings.Join(s.Path, ".")) {
				diags = append(diags, reservedImportDiag(file, s.Token, strings.Join(s.Path, ".")))
			}
		case *ast.FromImportStatement:
			if s.ForceBuiltin && !opts.Resolver.IsReservedModuleName(strings.Join(s.Path, ".")) {
				diags = append(diags, reservedImportDiag(file, s.Token, strings.Join(s.Path, ".")))
			}
		}
	}
	return diags
}

// CanonicalModuleName qualifies a short declaration only when the package
// resolver maps that qualified name back to this source file.
func CanonicalModuleName(file, name string, resolver *modules.Resolver) string {
	if resolver == nil || strings.Contains(name, ".") {
		return name
	}
	manifest, err := resolver.FindManifest(file)
	if err != nil || manifest == nil || manifest.Name == "" {
		return pathCanonicalName(file, name, resolver)
	}
	canonical := manifest.Name + "." + name
	resolved, err := resolver.Resolve(canonical)
	if err != nil {
		return name
	}
	fileAbs, fileErr := filepath.Abs(file)
	resolvedAbs, resolvedErr := filepath.Abs(resolved)
	if fileErr == nil && resolvedErr == nil && fileAbs == resolvedAbs {
		return canonical
	}
	return name
}

// pathCanonicalName names a manifest-less file by its path under a module root (a bundle's flattened src/pkg/x.gb is pkg.x), when that name resolves back to the file.
func pathCanonicalName(file, name string, resolver *modules.Resolver) string {
	fileAbs, err := filepath.Abs(file)
	if err != nil {
		return name
	}
	for _, root := range resolver.ModulePaths {
		rootAbs, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(rootAbs, fileAbs)
		if err != nil || strings.HasPrefix(rel, "..") || !strings.HasSuffix(rel, ".gb") {
			continue
		}
		candidate := strings.ReplaceAll(strings.TrimSuffix(filepath.ToSlash(rel), ".gb"), "/", ".")
		if candidate == name || !strings.HasSuffix(candidate, "."+name) {
			continue
		}
		if resolved, err := resolver.Resolve(candidate); err == nil {
			if resolvedAbs, err := filepath.Abs(resolved); err == nil && resolvedAbs == fileAbs {
				return candidate
			}
		}
	}
	return name
}

func reservedImportDiag(file string, tok token.Token, name string) Diagnostic {
	return Diagnostic{
		File: file, Line: tok.Line, Column: tok.Column,
		Severity: SeverityError, Rule: "import",
		Message: "geblang." + name + " is not a built-in module; the geblang namespace is reserved for built-ins",
	}
}

func fileUnderStdlib(file string, r *modules.Resolver) bool {
	abs, err := filepath.Abs(file)
	if err != nil {
		return false
	}
	for _, base := range r.StdlibPaths {
		baseAbs, err := filepath.Abs(base)
		if err != nil {
			continue
		}
		if rel, err := filepath.Rel(baseAbs, abs); err == nil && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

// compileDiagnostic maps a bytecode compile error onto the static-
// analysis contract. A VM capability gap (IsParityError) is valid code
// the tree-walking evaluator runs but the bytecode VM cannot build yet,
// so it surfaces as a vm-unsupported warning rather than vanishing;
// every other compile error is a genuine static error both backends
// must reject. Returns false only for a nil error.
func compileDiagnostic(file string, compileErr error) (Diagnostic, bool) {
	if compileErr == nil {
		return Diagnostic{}, false
	}
	if bytecode.IsParityError(compileErr) {
		line, column, message := splitLinePrefix(compileErr.Error())
		return Diagnostic{
			File:     file,
			Line:     line,
			Column:   column,
			Severity: SeverityWarning,
			Rule:     "vm-unsupported",
			Message:  message,
		}, true
	}
	var located interface {
		error
		Position() (int, int)
		Unwrap() error
	}
	if errors.As(compileErr, &located) {
		line, column := located.Position()
		return Diagnostic{File: file, Line: line, Column: column, Severity: SeverityError, Rule: "type", Message: located.Unwrap().Error()}, true
	}
	var positioned *desugar.PositionError
	if errors.As(compileErr, &positioned) {
		return Diagnostic{File: file, Line: positioned.Line, Column: positioned.Column, Severity: SeverityError, Rule: "type", Message: positioned.Message}, true
	}
	line, column, message := splitLinePrefix(compileErr.Error())
	return Diagnostic{
		File:     file,
		Line:     line,
		Column:   column,
		Severity: SeverityError,
		Rule:     "type",
		Message:  message,
	}, true
}

// splitLinePrefix moves the compiler's "line N:M: " message prefix into a position.
func splitLinePrefix(message string) (int, int, string) {
	var line, column int
	if n, _ := fmt.Sscanf(message, "line %d:%d:", &line, &column); n == 2 && line > 0 {
		if i := strings.Index(message, ": "); i >= 0 {
			return line, column, message[i+2:]
		}
	}
	return 0, 0, message
}

// restatesDiagnostic reports whether the compiler's error repeats one the analyzer already gave; the compiler prefixes its own "line N:M: " position.
func restatesDiagnostic(diags []Diagnostic, d Diagnostic, source string) bool {
	message := d.Message
	line, column := d.Line, d.Column
	if strings.HasPrefix(message, "line ") {
		if i := strings.Index(message, ": "); i >= 0 {
			if line == 0 {
				fmt.Sscanf(message, "line %d:%d:", &line, &column)
			}
			message = message[i+2:]
		}
	}
	if strings.HasPrefix(message, "unknown bytecode function ") {
		name := strings.TrimPrefix(message, "unknown bytecode function ")
		for _, existing := range diags {
			if existing.Severity == SeverityError && existing.Message == fmt.Sprintf("unknown function %q", name) {
				return true
			}
		}
	}
	for _, existing := range diags {
		if existing.Severity != SeverityError {
			continue
		}
		if existing.Message == message || d.Rule == "vm-unsupported" && existing.Line == line && existing.Column == column {
			return true
		}
		if line > 0 && existing.Line > 0 && restatesCallMismatch(existing.Message, message) && sameStatement(source, existing.Line, existing.Column, line, column) {
			return true
		}
	}
	return false
}

// restatesCallMismatch reports whether a compiler call error repeats the analyzer's positioned overload error for the same callee.
func restatesCallMismatch(analyzer, compiler string) bool {
	if callee, ok := strings.CutPrefix(compiler, "no matching overload for "); ok && !strings.Contains(callee, " ") {
		if strings.HasPrefix(analyzer, compiler+" returning ") || strings.HasPrefix(analyzer, "cannot assign ") || strings.HasPrefix(analyzer, "cannot return ") {
			return true
		}
		if rest, ok := strings.CutPrefix(analyzer, "no matching overload for "); ok && (strings.HasPrefix(rest, callee+": got (") || strings.Contains(rest, "."+callee+": got (")) {
			return true
		}
		if method, ok := analyzerParamMismatchCallee(analyzer); ok && strings.HasSuffix(method, "."+callee) {
			return true
		}
	}
	if callee, _, ok := strings.Cut(compiler, " expects "); ok && !strings.Contains(callee, " ") && strings.Contains(compiler, " for parameter ") {
		if strings.HasPrefix(analyzer, "no matching overload for "+callee+": got (") {
			return true
		}
		if method, ok := analyzerParamMismatchCallee(analyzer); ok && !strings.Contains(callee, ".") && strings.HasSuffix(method, "."+callee) {
			return true
		}
		rest, ok := strings.CutPrefix(analyzer, "no matching overload for ")
		return ok && !strings.Contains(callee, ".") && strings.Contains(rest, "."+callee+": got (")
	}
	return false
}

// analyzerParamMismatchCallee extracts Class.method from the analyzer's "Class.method expects T for parameter ..." form.
func analyzerParamMismatchCallee(analyzer string) (string, bool) {
	callee, _, ok := strings.Cut(analyzer, " expects ")
	if !ok || strings.Contains(callee, " ") || !strings.Contains(analyzer, " for parameter '") {
		return "", false
	}
	return callee, true
}

// sameStatement reports whether two source positions lie in one statement: no `;`, `{` or `}` token separates them.
func sameStatement(source string, line1, col1, line2, col2 int) bool {
	if line2 < line1 || (line2 == line1 && col2 < col1) {
		line1, col1, line2, col2 = line2, col2, line1, col1
	}
	lex := lexer.New(source)
	for tok := lex.NextToken(); tok.Type != token.EOF; tok = lex.NextToken() {
		if tok.Line > line2 || (tok.Line == line2 && tok.Column >= col2) {
			return true
		}
		if tok.Line < line1 || (tok.Line == line1 && tok.Column <= col1) {
			continue
		}
		switch tok.Type {
		case token.Semicolon, token.LBrace, token.RBrace:
			return false
		}
	}
	return true
}

// suppressRedundantOverloadErrors drops a function's overload-mismatch error
// when an unknown-type error for that same function already explains it.
func suppressRedundantOverloadErrors(diags []Diagnostic) []Diagnostic {
	unknownParamFns := map[string]bool{}
	for _, d := range diags {
		if name, ok := unknownTypeFunctionName(d.Message); ok {
			unknownParamFns[name] = true
		}
	}
	if len(unknownParamFns) == 0 {
		return diags
	}
	out := diags[:0]
	for _, d := range diags {
		if name, ok := overloadErrorFunctionName(d.Message); ok && unknownParamFns[name] {
			continue
		}
		out = append(out, d)
	}
	return out
}

// suppressEmbedFoldCascade drops the derivative unknown-function/unknown-bytecode-function diagnostics a failing embed() triggers.
func suppressEmbedFoldCascade(diags []Diagnostic) []Diagnostic {
	embedLines := map[string]bool{}
	for _, d := range diags {
		if d.Rule == "embed" {
			embedLines[embedLineKey(d.File, d.Line)] = true
		}
	}
	if len(embedLines) == 0 {
		return diags
	}
	out := diags[:0]
	for _, d := range diags {
		if d.Rule == "semantic" && d.Message == `unknown function "embed"` && embedLines[embedLineKey(d.File, d.Line)] {
			continue
		}
		if d.Rule == "type" && strings.HasSuffix(d.Message, "unknown bytecode function embed") {
			if line, ok := locatedLine(d.Message); ok && embedLines[embedLineKey(d.File, line)] {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

func embedLineKey(file string, line int) string {
	return file + "\x00" + strconv.Itoa(line)
}

// locatedLine extracts N from a "line N:M: ..." prefixed compiler message.
func locatedLine(msg string) (int, bool) {
	if !strings.HasPrefix(msg, "line ") {
		return 0, false
	}
	rest := msg[len("line "):]
	idx := strings.Index(rest, ":")
	if idx < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(rest[:idx])
	if err != nil {
		return 0, false
	}
	return n, true
}

// stripLinePrefix removes a leading "line N:M: " that the bytecode compiler
// prepends; analyzer messages carry no such prefix.
func stripLinePrefix(msg string) string {
	if !strings.HasPrefix(msg, "line ") {
		return msg
	}
	if i := strings.Index(msg, ": "); i >= 0 {
		return msg[i+len(": "):]
	}
	return msg
}

// unknownTypeFunctionName extracts F from `unknown type "X" in parameter p of
// function F` (the analyzer's class-method context is also "function").
func unknownTypeFunctionName(msg string) (string, bool) {
	if !strings.HasPrefix(msg, "unknown type ") {
		return "", false
	}
	idx := strings.Index(msg, " of function ")
	if idx < 0 {
		return "", false
	}
	return strings.TrimSpace(msg[idx+len(" of function "):]), true
}

// overloadErrorFunctionName extracts F from the two overload-mismatch forms:
// the generic `no matching overload for F[...]` and the detailed `F expects
// <type> for parameter ...`.
func overloadErrorFunctionName(msg string) (string, bool) {
	msg = stripLinePrefix(msg)
	const prefix = "no matching overload for "
	if strings.HasPrefix(msg, prefix) {
		rest := msg[len(prefix):]
		for _, sep := range []string{":", " with ", " returning "} {
			if i := strings.Index(rest, sep); i >= 0 {
				rest = rest[:i]
			}
		}
		return strings.TrimSpace(rest), true
	}
	if i := strings.Index(msg, " expects "); i >= 0 && strings.Contains(msg, " for parameter '") {
		return strings.TrimSpace(msg[:i]), true
	}
	return "", false
}

// parseParserError splits "line:col: message" into its parts. Parser
// errors that don't match this shape fall back to (0, 0, msg).
func parseParserError(msg string) (line, col int, text string) {
	parts := strings.SplitN(msg, ": ", 2)
	if len(parts) != 2 {
		return 0, 0, msg
	}
	pos := strings.SplitN(parts[0], ":", 2)
	if len(pos) != 2 {
		return 0, 0, msg
	}
	if _, err := fmt.Sscanf(pos[0], "%d", &line); err != nil {
		return 0, 0, msg
	}
	if _, err := fmt.Sscanf(pos[1], "%d", &col); err != nil {
		return 0, 0, msg
	}
	return line, col, parts[1]
}

func checkImports(file string, program *ast.Program, opts Options) []Diagnostic {
	diags := []Diagnostic{}
	for _, stmt := range program.Statements {
		if d, missing := missingImport(file, stmt, opts); missing {
			diags = append(diags, d)
		}
	}
	return diags
}

// IsNativeImport reports whether the canonical module name is shipped
// as a native (Go-implemented) module. Thin pass-through to
// internal/native.IsNativeModule so the list has a single source of
// truth.
func IsNativeImport(canonical string) bool {
	return native.IsNativeModule(canonical)
}

// NativeImportModules returns the set of canonical names of native
// modules. Exposed so the LSP code-action quick-fix can rank candidates.
func NativeImportModules() []string {
	return native.NativeModuleList()
}

// SameFilePath reports whether two paths resolve to the same file on
// disk after absolute-path normalisation.
func SameFilePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr == nil && rightErr == nil {
		return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
	}
	return filepath.Clean(left) == filepath.Clean(right)
}
