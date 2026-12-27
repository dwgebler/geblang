package evaluator

import (
	"errors"
	"fmt"
	"geblang/internal/analysis"
	"geblang/internal/ast"
	"geblang/internal/desugar"
	"geblang/internal/embedfold"
	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
	"os"
	"path/filepath"
	"strings"

	yamllib "gopkg.in/yaml.v3"
)

type packageManifest struct {
	Path       string
	Root       string
	Name       string
	Version    string
	Extensions map[string]*ExtensionConfig
}

type packageDependency struct {
	Path string `yaml:"path"`
}

func (d *packageDependency) UnmarshalYAML(value *yamllib.Node) error {
	switch value.Kind {
	case yamllib.ScalarNode:
		d.Path = value.Value
		return nil
	case yamllib.MappingNode:
		type dependency packageDependency
		var parsed dependency
		if err := value.Decode(&parsed); err != nil {
			return err
		}
		*d = packageDependency(parsed)
		return nil
	default:
		return fmt.Errorf("dependency must be a path string or mapping")
	}
}

type packageManifestFile struct {
	Name         string                       `yaml:"name"`
	Version      string                       `yaml:"version"`
	Source       string                       `yaml:"source"`
	Paths        []string                     `yaml:"paths"`
	ModulePaths  []string                     `yaml:"modulePaths"`
	Dependencies map[string]packageDependency `yaml:"dependencies"`
	Extensions   map[string]*ExtensionConfig  `yaml:"extensions"`
	Package      struct {
		Name    string `yaml:"name"`
		Version string `yaml:"version"`
	} `yaml:"package"`
}

func (e *Evaluator) evalImportStatement(stmt *ast.ImportStatement, env *runtime.Environment) (signal, error) {
	alias := stmt.ModuleName()
	if alias == "" {
		return signal{}, fmt.Errorf("empty import path")
	}
	canonical := strings.Join(stmt.Path, ".")
	if imported, ok := e.importNames[alias]; ok && imported == canonical {
		// A visible same-named function or class must not satisfy the import.
		if existing, exists := env.Get(alias); exists {
			if bound, isModule := existing.(*runtime.Module); isModule && (bound.Canonical == canonical || bound.Canonical == "") {
				return signal{}, nil
			}
		}
	}
	module, err := e.resolveImportedModule(canonical, alias)
	if err != nil {
		return moduleImportFailure(err)
	}
	module = module.BoundAs(alias)
	if err := env.Define(alias, module, true); err != nil {
		if err := env.Assign(alias, module); err != nil {
			return signal{}, err
		}
	}
	e.imports[alias] = true
	e.importNames[alias] = canonical
	return signal{}, nil
}

// Stdlib wins externally; self-import falls through to native.
func (e *Evaluator) resolveImportedModule(canonical, alias string) (*runtime.Module, error) {
	e.ensureBuiltinFunctions()
	_, nativeExists := e.builtins[canonical]
	if path, perr := e.resolveModulePath(canonical); perr == nil && !e.loading[path] {
		return e.loadUserModule(canonical, alias)
	}
	if nativeExists {
		if err := native.RestrictedImport(canonical); err != nil {
			return nil, err
		}
		return e.builtinModuleValue(canonical, alias), nil
	}
	return e.loadUserModule(canonical, alias)
}

func (e *Evaluator) evalFromImportStatement(stmt *ast.FromImportStatement, env *runtime.Environment) (signal, error) {
	e.ensureBuiltinFunctions()
	canonical := strings.Join(stmt.Path, ".")
	if canonical == "" {
		return signal{}, fmt.Errorf("empty import path")
	}
	preferUser := false
	if path, perr := e.resolveModulePath(canonical); perr == nil && !e.loading[path] {
		preferUser = true
	}
	if !preferUser {
		if _, ok := e.builtins[canonical]; ok {
			if err := native.RestrictedImport(canonical); err != nil {
				return signal{}, err
			}
			moduleClasses := e.builtinModuleValue(canonical, "").Exports
			functions := e.builtins[canonical]
			for _, item := range stmt.Names {
				if item.Name == nil {
					continue
				}
				name := item.Name.Value
				local := item.Local()
				value, ok := e.resolveBuiltinExport(moduleClasses, functions, canonical, name)
				if defineNativeTypeAlias(item, canonical, env) && !ok {
					continue
				}
				if !ok {
					return signal{}, fmt.Errorf("from %s import %s: %s is not exported%s", canonical, name, name, e.shadowNote(canonical))
				}
				if err := env.DefineImported(local, value, canonical+"."+name); err != nil {
					return signal{}, err
				}
			}
			e.imports[canonical] = true
			return signal{}, nil
		}
	}
	module, err := e.loadUserModule(canonical, "")
	if err != nil {
		return moduleImportFailure(err)
	}
	for _, item := range stmt.Names {
		if item.Name == nil {
			continue
		}
		name := item.Name.Value
		local := item.Local()
		value, ok := module.ExportedValue(name)
		if !ok {
			if _, isAlias := module.TypeAliases[name]; isAlias {
				env.DefineTypeAlias(local, e.resolveTypeRef(&ast.TypeRef{Token: item.Name.Token, Name: canonical + "." + name}, env))
				continue
			}
			if _, hasNative := e.builtins[canonical]; hasNative {
				isType := defineNativeTypeAlias(item, canonical, env)
				if v, found := e.resolveBuiltinExport(e.builtinModuleValue(canonical, "").Exports, e.builtins[canonical], canonical, name); found {
					if err := env.DefineImported(local, v, canonical+"."+name); err != nil {
						return signal{}, err
					}
					continue
				}
				if isType {
					continue
				}
			}
			return signal{}, fmt.Errorf("from %s import %s: %s is not exported%s", canonical, name, name, e.shadowNote(canonical))
		}
		if _, isVar := module.Vars[name]; isVar && module.Env != nil {
			value = &runtime.ImportedVar{Module: canonical, Name: name, Slot: -1, Env: module.Env, Initial: value}
		}
		if err := env.DefineImported(local, value, canonical+"."+name); err != nil {
			return signal{}, err
		}
		// An alias exported as its class, interface or enum is still an alias in type positions.
		if _, isAlias := module.TypeAliases[name]; isAlias {
			env.DefineTypeAlias(local, e.resolveTypeRef(&ast.TypeRef{Token: item.Name.Token, Name: canonical + "." + name}, env))
		}
	}
	return signal{}, nil
}

// defineNativeTypeAlias binds a from-imported native type in type positions.
func defineNativeTypeAlias(item ast.FromImportName, canonical string, env *runtime.Environment) bool {
	if !native.IsNativeType(canonical, item.Name.Value) {
		return false
	}
	env.DefineTypeAlias(item.Local(), &ast.TypeRef{Token: item.Name.Token, Name: canonical + "." + item.Name.Value, CanonicalName: canonical + "." + item.Name.Value, ResolvedModule: canonical})
	return true
}

// resolveBuiltinExport finds a named symbol on a native module: a
// class registered in builtinModuleValue's Exports, or a registry
// function wrapped as a callable runtime.Function value.
func (e *Evaluator) resolveBuiltinExport(classes map[string]runtime.Value, functions map[string]builtinFunc, canonical, name string) (runtime.Value, bool) {
	if value, ok := classes[name]; ok {
		return value, true
	}
	if fn, ok := functions[name]; ok {
		value := e.wrapBuiltinAsFunction(canonical, name, fn)
		value.NativeKey = canonical + "." + name
		return value, true
	}
	return nil, false
}

// NativeMemberValue resolves canonical.name on a native module as a value, for the VM's OpNativeValue.
func (e *Evaluator) NativeMemberValue(canonical, name string) (runtime.Value, bool) {
	e.ensureBuiltinFunctions()
	functions, ok := e.builtins[canonical]
	if !ok {
		return nil, false
	}
	if err := e.ensureBuiltinTypes(); err != nil {
		return nil, false
	}
	return e.resolveBuiltinExport(e.builtinModuleValue(canonical, "").Exports, functions, canonical, name)
}

// NativeModuleDirNames lists a native module's dir() members, for the VM's source-backed module dir().
func (e *Evaluator) NativeModuleDirNames(canonical string) []string {
	return native.ModuleDirNames(canonical, CachedNativeModuleSymbols())
}

// ConstructNativeClass instantiates a native module class value (http.Request) for the VM.
func (e *Evaluator) ConstructNativeClass(class *runtime.Class, args []runtime.Value) (runtime.Value, error) {
	if err := e.ensureBuiltinTypes(); err != nil {
		return nil, err
	}
	return e.instantiateClass(class, args)
}

func hasArgName(names []string) bool {
	for _, name := range names {
		if name != "" {
			return true
		}
	}
	return false
}

// callNativeValue runs a native function value the way a direct call to it runs.
func (e *Evaluator) callNativeValue(key string, args []runtime.Value, names []string) (runtime.Value, error) {
	ordered, err := native.BindNativeValueArgs(key, args, names)
	if err != nil {
		return nil, err
	}
	module, name, _ := strings.Cut(key, ".")
	return e.callBuiltinScoped(nil, module, name, ordered, nil)
}

func (e *Evaluator) wrapBuiltinAsFunction(canonical, name string, fn builtinFunc) runtime.Function {
	syntheticCall := &ast.CallExpression{
		Callee: &ast.SelectorExpression{
			Object: &ast.Identifier{Value: canonical},
			Name:   &ast.Identifier{Value: name},
		},
	}
	return runtime.Function{
		Name: canonical + "." + name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return fn(syntheticCall, args)
		},
	}
}

// BuiltinModule lets the bytecode loader fall back to native on self-import.
func (e *Evaluator) BuiltinModule(canonical, alias string) *runtime.Module {
	e.ensureBuiltinFunctions()
	if _, ok := e.builtins[canonical]; !ok {
		return nil
	}
	// Builtin object classes are installed lazily; ensure they exist before
	// reading the class-export fields so module Exports are populated.
	if err := e.ensureBuiltinTypes(); err != nil {
		return nil
	}
	return e.builtinModuleValue(canonical, alias)
}

func (e *Evaluator) builtinModuleValue(canonical, alias string) *runtime.Module {
	exports := map[string]runtime.Value{}
	switch canonical {
	case "http":
		if e.httpRequestClass != nil {
			exports["Request"] = e.httpRequestClass
		}
		if e.httpResponseClass != nil {
			exports["Response"] = e.httpResponseClass
		}
		if e.httpClientClass != nil {
			exports["Client"] = e.httpClientClass
		}
		if e.httpBuilderClass != nil {
			exports["Builder"] = e.httpBuilderClass
		}
		if e.httpCookieJarClass != nil {
			exports["CookieJar"] = e.httpCookieJarClass
		}
		if e.httpFetchStreamClass != nil {
			exports["FetchStream"] = e.httpFetchStreamClass
		}
	case "re", "pcre":
		for name, class := range native.ModuleClasses(canonical) {
			exports[name] = class
		}
	case "net":
		exports["IpSet"] = ipSetClass
	case "process":
		if e.processClass != nil {
			exports["Process"] = e.processClass
		}
		if e.processResultClass != nil {
			exports["Result"] = e.processResultClass
		}
	case "db":
		if e.dbConnectionClass != nil {
			exports["Connection"] = e.dbConnectionClass
		}
		if e.dbTransactionClass != nil {
			exports["Transaction"] = e.dbTransactionClass
		}
		if e.dbStatementClass != nil {
			exports["Statement"] = e.dbStatementClass
		}
		if e.dbRowsClass != nil {
			exports["Rows"] = e.dbRowsClass
		}
	case "test":
		if e.testClass != nil {
			exports["Test"] = e.testClass
		}
	}
	for name, iface := range native.ModuleInterfaces(canonical) {
		exports[name] = iface
	}
	if policy := native.ActiveRestriction(); policy != nil {
		dropRestrictedExports(policy, canonical, exports)
	}
	return &runtime.Module{Name: alias, Canonical: canonical, Exports: exports}
}

func (e *Evaluator) loadUserModule(canonical, alias string) (*runtime.Module, error) {
	module, loaded := e.modules[canonical]
	if !loaded {
		if module, loaded = e.isolation.programModule(canonical); loaded {
			e.modules[canonical] = module
		}
	}
	if loaded {
		return module, e.program.Check(e.currentModule, canonical)
	}
	importer := e.importer()
	path, err := e.program.Resolve(importer, canonical)
	if err != nil {
		return nil, err
	}
	if e.loading[path] {
		return nil, fmt.Errorf("circular import detected for %s", canonical)
	}
	e.loading[path] = true
	defer func() {
		delete(e.loading, path)
		if len(e.loading) == 0 {
			e.typeSources = nil
		}
	}()
	e.moduleLoadOrder = append(e.moduleLoadOrder, canonical)

	loading := e.program.Loading(importer, canonical, path)
	program, err := e.parseAnalyzedModule(canonical, path, loading)
	if err != nil {
		return nil, err
	}

	importFrames, _, importTop, importSource := e.captureFrames()
	importLine := e.currentLine
	moduleEnv := runtime.NewEnvironment()
	previousPaths := e.modulePaths
	e.modulePaths = loading.Paths
	// Declarations record their declaring module so reflect.location reports it.
	prevModule, prevTop := e.currentModule, e.topModule
	previousDebugPath := e.debugPath
	e.debugPath = path
	e.currentModule, e.topModule = canonical, canonical
	importerStack := e.callStack
	e.callStack = nil
	e.pushDeferFrame()
	sig, err := e.evalTopLevelStatements(program.Statements, moduleEnv)
	if err != nil {
		e.deferFrames = e.deferFrames[:len(e.deferFrames)-1]
	} else {
		sig, err = e.runAndPopDefers(sig)
	}
	e.callStack = importerStack
	e.currentModule, e.topModule = prevModule, prevTop
	e.debugPath = previousDebugPath
	e.modulePaths = previousPaths
	e.currentLine = importLine
	var thrown thrownError
	if errors.As(err, &thrown) {
		return nil, importedModuleThrow(thrown.value, canonical, path, importFrames, importLine, importTop, importSource)
	}
	if err != nil {
		return nil, fmt.Errorf("evaluate module %s: %w", canonical, err)
	}
	if sig.exited {
		return nil, exitError{code: sig.exitCode}
	}
	if sig.kind == "throw" && sig.thrown != nil {
		return nil, importedModuleThrow(*sig.thrown, canonical, path, importFrames, importLine, importTop, importSource)
	}
	if sig.kind != "" {
		return nil, fmt.Errorf("module %s cannot return, throw, break, continue, or exit during import", canonical)
	}
	exports, err := exportedValues(program, moduleEnv)
	if err != nil {
		return nil, fmt.Errorf("export module %s: %w", canonical, err)
	}
	typeAliases := typealias.ExportedFromProgram(program, canonical)
	e.exportAliasedTypes(canonical, exports, typeAliases)
	module = &runtime.Module{Name: alias, Canonical: canonical, Exports: exports, TypeAliases: typeAliases, Vars: exportedVariables(program), Env: moduleEnv}
	e.modules[canonical] = module
	return module, nil
}

func (e *Evaluator) parseAnalyzedModule(canonical string, path string, module modules.Importer) (*ast.Program, error) {
	if program, ok := e.modulePrograms[path]; ok {
		return program, nil
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read module %s: %w", canonical, err)
	}
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("parse module %s: %s", canonical, p.ErrorsIn(path))
	}
	if _, diags := embedfold.Fold(program, path, embedfold.Inline); len(diags) > 0 {
		d := diags[0]
		return nil, fmt.Errorf("module %s: %s:%d:%d: %s", canonical, path, d.Line, d.Column, d.Message)
	}
	reach := e.sourceModules(canonical, program, module)
	analyzer := analysis.NewAnalyzer(program, reach)
	analyzer.SetModuleMemberResolver(moduleMembers(reach.Load))
	analyzer.SetModuleNote(e.shadowNote)
	// The analyzer checks inferred arrow bodies; an arrow left untyped is reported below.
	_ = desugar.Arrows(program)
	if diagnostics := analyzer.Analyze(program); len(diagnostics) > 0 {
		errorMessages := make([]string, 0, len(diagnostics))
		for _, diagnostic := range diagnostics {
			if diagnostic.Severity == semantic.SeverityWarning {
				fmt.Fprintf(e.stderr, "warning: module %s: %s\n", canonical, diagnostic.Message)
				continue
			}
			if diagnostic.Line > 0 {
				errorMessages = append(errorMessages, fmt.Sprintf("%s:%d:%d: %s", path, diagnostic.Line, diagnostic.Column, diagnostic.Message))
				continue
			}
			errorMessages = append(errorMessages, fmt.Sprintf("%s: %s", path, diagnostic.Message))
		}
		if len(errorMessages) > 0 {
			return nil, fmt.Errorf("module %s: %s", canonical, strings.Join(errorMessages, "\n"))
		}
	}
	if err := e.moduleStaticCheck(canonical, path, source, program, module); err != nil {
		return nil, fmt.Errorf("module %s: %w", canonical, err)
	}
	desugar.ModuleTypeNames(program, nil)
	desugar.TypeParamsHideNames(program, nil)
	desugar.ScopedImportTypes(program)
	if err := desugar.Dataclasses(program); err != nil {
		return nil, fmt.Errorf("desugar module %s: %w", canonical, err)
	}
	if err := desugar.Memoize(program); err != nil {
		return nil, fmt.Errorf("desugar module %s: %w", canonical, err)
	}
	if err := desugar.Arrows(program); err != nil {
		return nil, fmt.Errorf("module %s: %w", canonical, err)
	}
	e.modulePrograms[path] = program
	delete(e.typeSources, path)
	return program, nil
}

// moduleMembers looks a member up in the export set geblang check uses, so module errors read the same on both runtimes.
func moduleMembers(load func(string) (*ast.Program, bool)) func(canonical, name string) (exists, known bool) {
	return func(canonical, name string) (exists, known bool) {
		if native.IsNativeModule(canonical) {
			if members := CachedNativeModuleSymbols()[canonical]; len(members) > 0 {
				if _, ok := members[name]; ok {
					return true, true
				}
				known = true
			}
		}
		if program, ok := load(canonical); ok {
			_, exists = semantic.ModuleExports(program)[name]
			return exists, true
		}
		return false, known
	}
}

func (e *Evaluator) shadowNote(canonical string) string {
	return e.importer().Resolver().ShadowNote(canonical)
}

// importer is the module whose code is running, or the entry file.
func (e *Evaluator) importer() modules.Importer {
	return e.program.Importer(e.currentModule)
}

func (e *Evaluator) resolveModulePath(canonical string) (string, error) {
	return e.importer().Resolver().Resolve(canonical)
}

func (e *Evaluator) findPackageManifest(start string) (*packageManifest, error) {
	current, err := filepath.Abs(start)
	if err != nil {
		current = filepath.Clean(start)
	}
	if info, err := os.Stat(current); err == nil && !info.IsDir() {
		current = filepath.Dir(current)
	}
	for {
		for _, name := range []string{"geblang.yaml", "geblang.yml", "geblang.json"} {
			path := filepath.Join(current, name)
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				return e.loadPackageManifest(path)
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return nil, nil
		}
		current = parent
	}
}

func (e *Evaluator) loadPackageManifest(path string) (*packageManifest, error) {
	path = filepath.Clean(path)
	if manifest, ok := e.manifests[path]; ok {
		return manifest, nil
	}
	manifest, err := parsePackageManifest(path)
	if err != nil {
		return nil, err
	}
	e.manifests[path] = manifest
	return manifest, nil
}

func parsePackageManifest(path string) (*packageManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var parsed packageManifestFile
	if err := yamllib.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("parse package manifest %s: %w", path, err)
	}
	name := parsed.Name
	if name == "" {
		name = parsed.Package.Name
	}
	version := parsed.Version
	if version == "" {
		version = parsed.Package.Version
	}
	manifest := &packageManifest{
		Path:       path,
		Root:       filepath.Dir(path),
		Name:       name,
		Version:    version,
		Extensions: parsed.Extensions,
	}
	if manifest.Extensions == nil {
		manifest.Extensions = map[string]*ExtensionConfig{}
	}
	return manifest, nil
}

func manifestName(manifest *packageManifest) string {
	if manifest.Name != "" {
		return manifest.Name
	}
	return manifest.Root
}

func packageRelativeModuleBases(canonical, packageName string) []string {
	bases := []string{filepath.Join(strings.Split(canonical, ".")...)}
	if packageName == "" {
		return bases
	}
	if canonical == packageName {
		return append(bases, "init")
	}
	prefix := packageName + "."
	if strings.HasPrefix(canonical, prefix) {
		stripped := strings.TrimPrefix(canonical, prefix)
		bases = append(bases, filepath.Join(strings.Split(stripped, ".")...))
	}
	return bases
}

func exportedValues(program *ast.Program, env *runtime.Environment) (map[string]runtime.Value, error) {
	exports := map[string]runtime.Value{}
	for _, stmt := range program.Statements {
		exportStmt, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		if _, isAlias := exportStmt.Statement.(*ast.TypeAliasStatement); isAlias {
			continue
		}
		names := exportedStatementNames(exportStmt.Statement)
		if len(names) == 0 {
			return nil, fmt.Errorf("unsupported export %T", exportStmt.Statement)
		}
		for _, name := range names {
			value, ok := env.Get(name)
			if !ok {
				return nil, fmt.Errorf("export %q was not declared", name)
			}
			exports[name] = value
		}
	}
	return exports, nil
}

func exportedStatementNames(stmt ast.Statement) []string {
	if ds, ok := stmt.(*ast.DestructuringStatement); ok {
		if !ds.Define {
			return nil
		}
		names := make([]string, len(ds.Names))
		for i, n := range ds.Names {
			names[i] = n.Value
		}
		return names
	}
	if name := exportedStatementName(stmt); name != "" {
		return []string{name}
	}
	return nil
}

// exportedVariables lists the exported non-const variables, whose reads must see the module's current value.
func exportedVariables(program *ast.Program) map[string]int64 {
	var vars map[string]int64
	for _, stmt := range program.Statements {
		exportStmt, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		var names []string
		switch s := exportStmt.Statement.(type) {
		case *ast.DeclarationStatement:
			if s.Name != nil && s.Kind != "const" {
				names = []string{s.Name.Value}
			}
		case *ast.DestructuringStatement:
			if !s.Const {
				names = exportedStatementNames(s)
			}
		}
		for _, name := range names {
			if vars == nil {
				vars = map[string]int64{}
			}
			vars[name] = -1
		}
	}
	return vars
}

func exportedStatementName(stmt ast.Statement) string {
	switch stmt := stmt.(type) {
	case *ast.DeclarationStatement:
		return stmt.Name.Value
	case *ast.FunctionStatement:
		return stmt.Name.Value
	case *ast.ClassStatement:
		return stmt.Name.Value
	case *ast.InterfaceStatement:
		return stmt.Name.Value
	case *ast.EnumStatement:
		return stmt.Name.Value
	default:
		return ""
	}
}

func moduleImportFailure(err error) (signal, error) {
	if exit, ok := asExitError(err); ok {
		return signal{exited: true, exitCode: exit.code}, nil
	}
	return signal{}, err
}

// importedModuleThrow keeps the module's error and adds the module and importer frames.
func importedModuleThrow(value runtime.Error, module, path string, importFrames []runtime.StackFrame, importLine, importTop int, importSource runtime.FrameSource) error {
	value = runtime.WithModuleFrame(value, module, path)
	if len(importFrames) > 0 {
		importFrames[0].CallLine = importLine
		value.AppendOuterFrames(importFrames)
		value.TopLevelLine = importTop
	} else {
		value.TopLevelLine = importLine
	}
	value.TopLevelSource = importSource
	return thrownError{value: value}
}
