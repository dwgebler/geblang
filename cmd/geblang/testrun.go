package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/check"
	"geblang/internal/evaluator"
	"geblang/internal/limits"
	"geblang/internal/modules"
	"geblang/internal/runtime"
)

// ledgerFileName is the per-corpus divergence ledger, found by walking up from the test path.
const ledgerFileName = "KNOWN_DIVERGENCES.md"

type preparedTest struct {
	program *ast.Program
	source  []byte
	dir     string
	path    string
}

// prepareTestProgram builds the merged runner program; a nil result (no error) means a class filter matched no test class in the file.
func prepareTestProgram(path string, sel testSelection) (*preparedTest, error) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parsed, err := parseOnly(string(source))
	if err != nil {
		return nil, err
	}
	resolver := check.NewDefaultResolver(path)
	base, sameModule := check.SameModuleTestProgram(path, parsed, resolver)
	if !sameModule {
		if declared := check.DeclaredModuleName(parsed); declared != "" {
			if modulePath, rerr := resolver.Resolve(declared); rerr == nil {
				if err := parseDiagnosticsError(check.ModuleParseErrors(modulePath, analysisModuleCache)); err != nil {
					return nil, err
				}
			}
			return nil, fmt.Errorf("%s declares module %s but no module source resolves to that name; a same-module test file must sit alongside the module it tests", path, declared)
		}
		base = parsed
	}
	if err := foldEmbeds(base, path); err != nil {
		return nil, err
	}
	classes := testClasses(parsed, base, resolver)
	declared := len(classes)
	filtered := classes[:0]
	for _, name := range classes {
		if sel.classSelected(name) {
			filtered = append(filtered, name)
		}
	}
	classes = filtered
	// Analyze before appending the runner, whose imports would hide a missing import in the test file.
	if err := analyzeCrossModule(path, base, resolver); err != nil {
		return nil, err
	}
	// A file without test classes still runs its top-level code so a failure there is reported.
	if len(classes) == 0 && (declared > 0 || len(sel.classes) > 0) {
		return nil, nil
	}
	runnerProgram, err := parseOnly(buildTestRunner(classes, sel))
	if err != nil {
		return nil, err
	}
	program := &ast.Program{Statements: append(append([]ast.Statement{}, base.Statements...), runnerProgram.Statements...), MergedModule: base.MergedModule}
	return &preparedTest{program: program, source: source, dir: filepath.Dir(path), path: path}, nil
}

func runTestFileEvaluator(prep *preparedTest, format string, allowFFI []string) (testFileResult, error) {
	var out testOutput
	stdout, release := limits.Capture(&out)
	defer release()
	report := newTestFileReport(format, &out, stdout)
	ev := evaluator.NewWithArgsAndModulePaths(stdout, nil, []string{prep.dir})
	ev.SetModuleStaticChecker(cachedModuleStaticCheck)
	ev.SetSourcePath(prep.path)
	ev.SetTestReporter(report.add)
	applyRunCapabilities(prep.path, modules.ScopeManifestDir)
	if policy, perr := ev.BuildFFIPolicy(prep.path, modules.ScopeManifestDir, allowFFI); perr == nil {
		ev.SetFFIPolicy(policy)
	} else {
		return testFileResult{}, perr
	}
	result, err := ev.Eval(prep.program)
	if err != nil {
		report.print()
		return testFileResult{}, err
	}
	if result.Exited && result.ExitDestructor != "" {
		return destructorExitFailure(report, result.ExitDestructor, result.ExitCode)
	}
	if result.Exited {
		report.print()
		return testFileResult{}, earlyExit(result.ExitCode)
	}
	report.print()
	return report.result(), nil
}

// destructorExitFailure keeps a file's test results but fails it when an exit-sweep destructor called sys.exit.
func destructorExitFailure(report *testFileReport, class string, code int) (testFileResult, error) {
	report.print()
	return report.result(), fmt.Errorf("destructor for %s called sys.exit(%d)", class, code)
}

// earlyExit is the failure of a file that ended before all its tests ran.
func earlyExit(code int) error {
	return fmt.Errorf("test runner exited with %d", code)
}

// runTestFileVM runs the runner program on the bytecode VM; a VM compile gap is a loud failure, never a silent evaluator fallback.
func runTestFileVM(prep *preparedTest, format string, allowFFI []string) (testFileResult, error) {
	var out testOutput
	stdout, release := limits.Capture(&out)
	defer release()
	report := newTestFileReport(format, &out, stdout)
	basePaths := []string{prep.dir}
	resolver := check.NewDefaultResolver(prep.path)
	chunk, err := bytecode.CompileWithOptions(prep.program, prep.source, version, bytecode.CompileOptions{NativeSymbols: evaluator.CachedNativeModuleSymbols(), TypeAliasLookup: check.TypeAliasLookup(prep.program, resolver, nil), ClassRelations: check.ClassRelations(prep.program, resolver, analysisModuleCache)})
	if err != nil {
		return testFileResult{}, vmTestCompileError(err)
	}
	if folder := os.Getenv("GEBLANG_SAVE_BYTECODE"); folder != "" {
		if err := saveBytecode(folder, chunk); err != nil {
			return testFileResult{}, err
		}
	}
	stateful := evaluator.NewWithArgsAndModulePaths(stdout, nil, basePaths)
	stateful.AssertionsDisabled = bytecode.AssertionsDisabled
	defer stateful.Cleanup()
	stateful.SetTestReporter(report.add)
	applyRunCapabilities(prep.path, modules.ScopeManifestDir)
	if policy, perr := stateful.BuildFFIPolicy(prep.path, modules.ScopeManifestDir, allowFFI); perr == nil {
		stateful.SetFFIPolicy(policy)
	} else {
		return testFileResult{}, perr
	}
	loaderOpts := bcloader.Options{
		Compile: func(canonical, sp string, src []byte, prog *ast.Program, modPaths []string) (bytecode.Chunk, error) {
			// Imported-module warnings go to stderr so the captured test output stays clean.
			moduleResolver := modules.NewImportResolver(sp, modPaths)
			an := moduleAnalyzer(sp, src, prog, moduleResolver, os.Stderr, fmt.Sprintf("warning: module %s: ", canonical))
			return loadOrCompileBytecode(sp, src, prog, an, moduleResolver, &moduleCacheTarget{canonical: canonical, paths: modPaths})
		},
		Cached: func(canonical, sp string, src []byte, modPaths []string) (bytecode.Chunk, bool) {
			return cachedModuleChunk(sp, src, modPaths)
		},
		Parsed: analysisModuleCache.TakeParsed,
		LookupBuiltin: func(canonical, alias string) *runtime.Module {
			return stateful.BuiltinModule(canonical, alias)
		},
	}
	loader := bcloader.New(stdout, basePaths, stateful, loaderOpts)
	loader.SetEntry(modules.EntryImporter("", prep.path, basePaths))
	bytecode.ResolveClassTypeAliases(&chunk, bcloader.SourceTypeAliasLookup(prep.program, "", basePaths))
	chunk.SetTraceSource("", prep.path)
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, stdout, loader)
	defer vm.Cleanup()
	loader.SetMainVM(vm)
	vm.SetModulePaths(basePaths)
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	if err := vm.Run(); err != nil {
		var exitErr bytecode.ExitError
		if errors.As(err, &exitErr) {
			if exitErr.Destructor != "" {
				return destructorExitFailure(report, exitErr.Destructor, exitErr.Code)
			}
			report.print()
			return testFileResult{}, earlyExit(exitErr.Code)
		}
		report.print()
		return testFileResult{}, err
	}
	report.print()
	return report.result(), nil
}

// vmTestCompileError points a VM parity gap at the escape hatch; any other compile error passes through unchanged.
func vmTestCompileError(err error) error {
	if !isBytecodeParityError(err) {
		return err
	}
	return fmt.Errorf("cannot run on the bytecode VM: %v\n"+
		"  geblang test runs on the VM by default. If this is a known, accepted divergence,\n"+
		"  add a '# @vm-divergence: <key>' comment to the file and a matching %s row;\n"+
		"  otherwise the VM gap must be fixed. Pass --runtime=evaluator to run the whole suite on the evaluator", err, ledgerFileName)
}

// vmDivergenceRe matches the file-level escape-hatch marker, e.g. `# @vm-divergence: some-key`.
var vmDivergenceRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`@vm-divergence\s*:?\s*([A-Za-z0-9._-]+)`) })

// scanVMDivergence returns the file's accepted-divergence key, or "" when absent; a file declares at most one.
func scanVMDivergence(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	key := ""
	for _, line := range strings.Split(string(data), "\n") {
		m := vmDivergenceRe().FindStringSubmatch(line)
		if m == nil {
			continue
		}
		if key != "" && key != m[1] {
			return "", fmt.Errorf("%s: multiple @vm-divergence keys (%s, %s); use one key per file", path, key, m[1])
		}
		key = m[1]
	}
	return key, nil
}

type divergenceEntry struct {
	key     string
	file    string
	rawFile string
	reason  string
	date    string
}

type divergenceLedger struct {
	path    string // absolute path to the ledger, "" when none was found
	dir     string
	entries []divergenceEntry
}

// loadDivergenceLedger finds and parses the nearest ledger walking up from the test path; a missing ledger yields an empty one.
func loadDivergenceLedger(testPath string) (*divergenceLedger, error) {
	start := testPath
	if info, err := os.Stat(testPath); err == nil && !info.IsDir() {
		start = filepath.Dir(testPath)
	}
	abs, err := filepath.Abs(start)
	if err != nil {
		return nil, err
	}
	for dir := abs; ; {
		candidate := filepath.Join(dir, ledgerFileName)
		if data, err := os.ReadFile(candidate); err == nil {
			return parseDivergenceLedger(candidate, data)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return &divergenceLedger{}, nil
		}
		dir = parent
	}
}

func parseDivergenceLedger(path string, data []byte) (*divergenceLedger, error) {
	l := &divergenceLedger{path: path, dir: filepath.Dir(path)}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := splitLedgerRow(trimmed)
		if len(cells) != 4 {
			continue
		}
		if strings.EqualFold(cells[0], "key") && strings.EqualFold(cells[1], "file") {
			continue
		}
		if isLedgerSeparator(cells) {
			continue
		}
		if cells[0] == "" || cells[1] == "" {
			return nil, fmt.Errorf("%s: divergence row missing key or file: %q", path, line)
		}
		abs := cells[1]
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(l.dir, abs)
		}
		l.entries = append(l.entries, divergenceEntry{
			key:     cells[0],
			file:    filepath.Clean(abs),
			rawFile: cells[1],
			reason:  cells[2],
			date:    cells[3],
		})
	}
	return l, nil
}

func splitLedgerRow(line string) []string {
	parts := strings.Split(line, "|")
	if len(parts) >= 2 {
		parts = parts[1 : len(parts)-1]
	}
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = strings.TrimSpace(p)
	}
	return out
}

func isLedgerSeparator(cells []string) bool {
	for _, c := range cells {
		trimmed := strings.Trim(c, ": ")
		if trimmed == "" || strings.Trim(trimmed, "-") != "" {
			return false
		}
	}
	return true
}

// validateDivergences requires every annotation to have a ledger row and every ledger row to have a matching annotation.
func validateDivergences(files []string, annotations map[string]string, ledger *divergenceLedger) error {
	ledgerByFile := map[string]map[string]bool{}
	for _, e := range ledger.entries {
		if ledgerByFile[e.file] == nil {
			ledgerByFile[e.file] = map[string]bool{}
		}
		ledgerByFile[e.file][e.key] = true
	}
	for _, file := range files {
		key := annotations[file]
		if key == "" {
			continue
		}
		abs, err := filepath.Abs(file)
		if err != nil {
			return err
		}
		abs = filepath.Clean(abs)
		if ledger.path == "" {
			return fmt.Errorf("%s: @vm-divergence:%s annotation has no %s ledger; create one next to the tests with a matching row", file, key, ledgerFileName)
		}
		if !ledgerByFile[abs][key] {
			return fmt.Errorf("%s: @vm-divergence:%s annotation has no matching row in %s", file, key, ledger.path)
		}
	}
	for _, e := range ledger.entries {
		if _, err := os.Stat(e.file); err != nil {
			return fmt.Errorf("%s: lists %s (key %s) but the file does not exist", ledger.path, e.rawFile, e.key)
		}
		got, err := scanVMDivergence(e.file)
		if err != nil {
			return err
		}
		if got != e.key {
			return fmt.Errorf("%s: lists %s (key %s) but the file has no matching @vm-divergence:%s annotation", ledger.path, e.rawFile, e.key, e.key)
		}
	}
	return nil
}

// saveBytecode keeps a test file's bytecode, which is not cached, for cmd/gocompile.
func saveBytecode(folder string, chunk bytecode.Chunk) error {
	data, err := bytecode.Encode(chunk)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, fmt.Sprintf("%x.gbc", chunk.CodeKey())), data, 0o644)
}
