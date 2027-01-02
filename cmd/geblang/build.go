package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"geblang/internal/ast"
	"geblang/internal/bundle"
	"geblang/internal/bytecode"
	"geblang/internal/check"
	"geblang/internal/embedfold"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/limits"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/notices"
	"geblang/internal/parser"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

func runBuild(args []string) {
	var entry, outPath, pkgDir string
	pkgDir = "."
	var extraResources []resourceSpec
	withDocker := false
	dockerForce := false
	dockerPort := 0
	emitNative, nativeCheck, installGo, explain := false, false, false, false
	target := hostTarget()
	targetSet := false
	runtimePath := ""
	var cliAllowFFI []string
	cliAllowOnnx := false
	cliAllowProcessControl := false
	cliAllowBrowser := false
	serve := false
	restrict := &restrictFlags{}

	for i := 0; i < len(args); i++ {
		if last, ok := restrict.takeOrExit(args, i); ok {
			i = last
			continue
		}
		switch args[i] {
		case "--native":
			emitNative = true
		case "--check":
			nativeCheck = true
		case "--target":
			if i+1 >= len(args) {
				fmt.Fprintf(os.Stderr, "geblang build: --target requires a platform: %s\n", strings.Join(nativeTargets, ", "))
				profiling.Exit(2)
			}
			i++
			parsed, err := parseNativeTarget(args[i])
			if err != nil {
				fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
				profiling.Exit(2)
			}
			target, targetSet = parsed, true
		case "--install-go":
			installGo = true
		case "--explain":
			explain = true
		case "--runtime":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --runtime requires a path")
				profiling.Exit(2)
			}
			i++
			runtimePath = args[i]
		case "--allow-ffi":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --allow-ffi requires a path or glob")
				profiling.Exit(2)
			}
			i++
			cliAllowFFI = append(cliAllowFFI, args[i])
		case "--allow-onnx":
			cliAllowOnnx = true
		case "--allow-process-control":
			cliAllowProcessControl = true
		case "--allow-browser":
			cliAllowBrowser = true
		case "--entry":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --entry requires a value")
				profiling.Exit(2)
			}
			i++
			entry = args[i]
		case "--out":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --out requires a value")
				profiling.Exit(2)
			}
			i++
			outPath = args[i]
		case "--resource":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --resource requires a value")
				profiling.Exit(2)
			}
			i++
			extraResources = append(extraResources, parseResourceSpec(args[i]))
		case "--no-assert":
			bytecode.AssertionsDisabled = true
		case "--serve":
			serve = true
		case "--docker":
			withDocker = true
		case "--docker-port":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang build: --docker-port requires a value")
				profiling.Exit(2)
			}
			i++
			p, err := strconv.Atoi(args[i])
			if err != nil || p <= 0 {
				fmt.Fprintf(os.Stderr, "geblang build: invalid --docker-port %q\n", args[i])
				profiling.Exit(2)
			}
			dockerPort = p
		case "--force":
			dockerForce = true
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(os.Stderr, "geblang build: unknown flag %s\n", args[i])
				profiling.Exit(2)
			}
			pkgDir = args[i]
		}
	}

	if (nativeCheck || installGo || explain) && !emitNative {
		fmt.Fprintln(os.Stderr, "geblang build: --check, --explain and --install-go need --native")
		profiling.Exit(2)
	}
	if targetSet && !emitNative {
		fmt.Fprintln(os.Stderr, "geblang build: --target needs --native; a bundled build takes the target's geblang through --runtime")
		profiling.Exit(2)
	}
	if nativeCheck || installGo && entry == "" && outPath == "" {
		profiling.Exit(runNativeCheck(newNativeGo(installGo), os.Stdout, !installGo))
	}

	docRoot := serve && entry == ""
	if entry == "" && !docRoot {
		fmt.Fprintln(os.Stderr, "geblang build: --entry is required")
		fmt.Fprintln(os.Stderr, "usage: geblang build --entry module.name --out <path> [--native [--target <os/arch>] [--install-go] | --native --check | --native --explain] [--runtime <path>] [--allow-ffi <path-or-glob>] [--allow-onnx] [--allow-process-control] [--allow-browser] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... [--docker [--docker-port N] [--force]] [<package-dir>]")
		profiling.Exit(2)
	}
	if outPath == "" && !explain {
		fmt.Fprintln(os.Stderr, "geblang build: --out is required")
		fmt.Fprintln(os.Stderr, "usage: geblang build --entry module.name --out <path> [--native [--target <os/arch>] [--install-go] | --native --check | --native --explain] [--runtime <path>] [--allow-ffi <path-or-glob>] [--allow-onnx] [--allow-process-control] [--allow-browser] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... [--docker [--docker-port N] [--force]] [<package-dir>]")
		profiling.Exit(2)
	}

	if emitNative && withDocker && target.os != "linux" {
		fmt.Fprintf(os.Stderr, "geblang build: --docker needs a Linux program, not %s; add --target linux/%s\n", target, target.arch)
		profiling.Exit(2)
	}
	if emitNative && runtimePath != "" {
		fmt.Fprintln(os.Stderr, "geblang build: --runtime cannot be combined with --native")
		profiling.Exit(2)
	}

	absPkgDir, err := filepath.Abs(pkgDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
		profiling.Exit(1)
	}

	launch, err := restrict.resolve([]string{absPkgDir})
	if err != nil {
		exitRestrict(err)
	}
	policy := launch.Policy
	if (policy != nil || launch.Limits.Any()) && serve {
		exitRestrict(errors.New("build --serve does not support restricted mode or limits"))
	}
	if policy != nil {
		if err := native.InstallRestriction(policy); err != nil {
			exitRestrict(err)
		}
	}

	resolver := modules.NewImportResolver(absPkgDir, []string{absPkgDir})

	entryName := entry
	var docRootFiles map[string][]byte
	var entryPath string
	if docRoot {
		if real, err := native.RealPath(absPkgDir); err == nil {
			absPkgDir = real
		}
		resolver = modules.NewImportResolver(absPkgDir, []string{absPkgDir})
		entryPath, docRootFiles, err = prepareDocRootBuild(absPkgDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", strings.TrimPrefix(err.Error(), "geblang serve: "))
			profiling.Exit(1)
		}
		entry = docRootEntryModule
	} else if own := resolver.ShadowedSource(entry); own != "" && !serve {
		// Its own folder in the bundle keeps it apart from the library module of the same name.
		entryPath, entry = own, bundledEntryFolder+"."+entry
	} else {
		entryPath, err = resolver.Resolve(entry)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: cannot resolve entry module %q: %v\n", entry, err)
		profiling.Exit(1)
	}

	entrySrc, err := os.ReadFile(entryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: read entry %s: %v\n", entryPath, err)
		profiling.Exit(1)
	}
	entryParser := parser.New(lexer.New(string(entrySrc)))
	entryProg := entryParser.ParseProgram()
	if errs := entryParser.Errors(); len(errs) != 0 {
		fmt.Fprintf(os.Stderr, "geblang build: parse entry %s: %s\n", entryPath, strings.Join(errs, "; "))
		profiling.Exit(1)
	}
	var entrySig entryMainSig
	if serve && !docRoot {
		if _, err := serveEntryExports(entry, entryProg); err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", strings.TrimPrefix(err.Error(), "geblang serve: "))
			profiling.Exit(1)
		}
		if native.IsNativeModule(entry) {
			fmt.Fprintf(os.Stderr, "geblang build: entry module %s shares its name with a native module; rename it\n", entry)
			profiling.Exit(1)
		}
	} else if !docRoot {
		entrySig, err = validateEntry(entryProg, entryName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
			profiling.Exit(1)
		}
	}

	allModules, err := bundle.WalkProgram(entry, entryPath, resolver, check.IsNativeImport)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
		profiling.Exit(1)
	}

	stdlibDirs := modules.DefaultStdlibPaths()

	files := map[string][]byte{}
	var records []bundle.ModuleRecord
	moduleManifests := map[string]*modules.Manifest{}
	var pending []pendingChunk
	zipPaths := map[string]string{}

	for _, canonical := range buildModuleOrder(allModules, entry) {
		absPath := allModules[canonical].Path
		moduleResolver := allModules[canonical].Importer.Resolver()
		src, err := os.ReadFile(absPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: read %s: %v\n", absPath, err)
			profiling.Exit(1)
		}

		isStdlib := false
		for _, sd := range stdlibDirs {
			if strings.HasPrefix(absPath, sd+string(os.PathSeparator)) {
				isStdlib = true
				break
			}
		}

		prefix := "src"
		if isStdlib {
			prefix = "stdlib"
		} else if m, err := resolver.FindManifest(absPath); err == nil && m != nil && m.Name != "" {
			moduleManifests[m.Root] = m
		}

		relPath := strings.ReplaceAll(canonical, ".", "/") + ".gb"
		zipSrcPath := prefix + "/" + relPath
		files[zipSrcPath] = src
		zipPaths[absPath] = zipSrcPath

		p := parser.New(lexer.New(string(src)))
		prog := p.ParseProgram()
		if errs := p.Errors(); len(errs) > 0 && !isStdlib {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", parseDiagnosticsError(check.ParseDiagnostics(absPath, errs)))
			profiling.Exit(1)
		}
		if len(p.Errors()) == 0 {
			// A bundle whose source cannot fold can never run, so a fold failure is a hard build error.
			embeds, foldDiags := embedfold.Fold(prog, absPath, embedfold.Inline)
			if len(foldDiags) > 0 {
				d := foldDiags[0]
				fmt.Fprintf(os.Stderr, "geblang build: %s:%d:%d: %s\n", absPath, d.Line, d.Column, d.Message)
				profiling.Exit(1)
			}
			for _, rec := range embeds {
				data, err := os.ReadFile(rec.Abs)
				if err != nil {
					fmt.Fprintf(os.Stderr, "geblang build: embed %s: %v\n", rec.Abs, err)
					profiling.Exit(1)
				}
				files[path.Join(path.Dir(zipSrcPath), rec.Path)] = data
			}
			// Fail the build on a user-module semantic error rather than emit a binary that rejects at launch.
			if !isStdlib {
				if err := analyzeCrossModule(absPath, prog, moduleResolver); err != nil {
					fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
					profiling.Exit(1)
				}
			}
			target := moduleCacheTarget{canonical: canonical, paths: moduleResolver.ModulePaths}
			chunk, err := compileModuleChunk(prog, src, moduleResolver, target)
			if err == nil {
				pending = append(pending, pendingChunk{canonical: canonical, zipPath: prefix + "/" + strings.ReplaceAll(canonical, ".", "/") + ".gbc", chunk: chunk, program: prog, source: src, resolver: moduleResolver})
			} else {
				reportBuildCompileError(canonical, err)
			}
		}

		records = append(records, bundle.ModuleRecord{
			Canonical:  canonical,
			SourcePath: zipSrcPath,
			SourceHash: bundle.SourceHash(src),
			IsStdlib:   isStdlib,
		})
	}

	if !serve || docRoot {
		entryChunk, err := compileBundleEntry(entryPath, entrySrc, allModules[entry].Importer.Resolver())
		if err != nil {
			reportBuildCompileError(entry, err)
		} else if encoded, err := bytecode.Encode(entryChunk); err == nil {
			files["src/"+strings.ReplaceAll(entry, ".", "/")+bundle.EntryChunkSuffix] = encoded
		}
	}

	for _, p := range pending {
		chunk := p.chunk
		if !bundleRelativeSources(&chunk, zipPaths) {
			// An alias source outside the bundle cannot be revalidated after extraction, so this module keeps the parse-on-load path.
			plain, err := bytecode.CompileWithOptions(p.program, p.source, version, bytecode.CompileOptions{NativeSymbols: evaluator.CachedNativeModuleSymbols(), TypeAliasLookup: check.TypeAliasLookup(p.program, p.resolver, nil), ClassRelations: check.ClassRelations(p.program, p.resolver, nil)})
			if err != nil {
				reportBuildCompileError(p.canonical, err)
				continue
			}
			chunk = plain
		}
		encoded, err := bytecode.Encode(chunk)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: warn: encode %s: %v\n", p.canonical, err)
			continue
		}
		files[p.zipPath] = encoded
	}

	specs := append([]resourceSpec(nil), extraResources...)
	resourceRoot := absPkgDir
	appName := entryName
	appVersion := ""
	var manifestPerm modules.ManifestPermissions
	var resourcePaths []string
	if pkgManifest, err := resolver.FindManifest(absPkgDir); err == nil && pkgManifest != nil {
		resourceRoot = pkgManifest.Root
		for _, pattern := range pkgManifest.Resources {
			specs = append(specs, resourceSpec{src: pattern})
		}
		if pkgManifest.Name != "" {
			appName = pkgManifest.Name
		}
		appVersion = pkgManifest.Version
		permEntry := entryPath
		if docRoot {
			permEntry = absPkgDir
		}
		if perms := modules.ManifestPermissionsFor(pkgManifest, permEntry, modules.ScopeModuleRoots, os.Stderr); perms != nil {
			manifestPerm = *perms
		}
	}
	if len(specs) > 0 {
		resources, err := collectResources(resourceRoot, specs)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: collect resources: %v\n", err)
			profiling.Exit(1)
		}
		for zipPath, data := range resources {
			files[zipPath] = data
			resourcePaths = append(resourcePaths, zipPath)
		}
		sort.Strings(resourcePaths)
	}

	for zipPath, data := range docRootFiles {
		files[zipPath] = data
		if !strings.HasSuffix(zipPath, "/") {
			resourcePaths = append(resourcePaths, zipPath)
		}
	}
	sort.Strings(resourcePaths)

	appRoot := ""
	var extensions json.RawMessage
	if pkgManifest, err := resolver.FindManifest(absPkgDir); err == nil && pkgManifest != nil {
		appRoot = pkgManifest.Root
		extensions, err = bundledExtensionConfig(pkgManifest.Path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
			profiling.Exit(1)
		}
	}
	var packages []bundle.PackageVersion
	for root, m := range moduleManifests {
		if root != appRoot {
			packages = append(packages, bundle.PackageVersion{Name: m.Name, Version: m.Version})
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].Name < packages[j].Name })

	manifest := bundle.Manifest{
		Packages:      packages,
		Version:       version,
		Entry:         entry,
		Name:          appName,
		AppVersion:    appVersion,
		EntryMainArgs: entrySig.WantsArgs,
		Serve:         serve,
		ServeDocRoot:  docRoot,
		Modules:       records,
		Resources:     resourcePaths,
		Permissions:   resolveBundlePermissions(manifestPerm, cliAllowFFI, cliAllowOnnx, cliAllowProcessControl, cliAllowBrowser),
		Restrict:      bundledRestriction(policy),
		Limits:        launch.Limits.Values(),
		Extensions:    extensions,
	}

	if explain {
		if err := explainNative(files, os.Stdout); err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
			profiling.Exit(1)
		}
		return
	}
	if emitNative {
		outPath = target.outputPath(outPath)
	}
	exeData, exe, err := buildRuntime(runtimePath, emitNative, target, newNativeGo(installGo), files)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
		profiling.Exit(1)
	}
	if policy != nil && !bytes.Contains(exeData, []byte(native.RestrictedModeText)) {
		fmt.Fprintf(os.Stderr, "geblang build: runtime %s does not support restricted mode\n", exe)
		profiling.Exit(1)
	}
	if launch.Limits.Any() && !bytes.Contains(exeData, []byte(limits.ExceededText)) {
		fmt.Fprintf(os.Stderr, "geblang build: runtime %s does not support limits\n", exe)
		profiling.Exit(1)
	}

	absOut, err := filepath.Abs(outPath)
	if err != nil {
		absOut = outPath
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: create output dir: %v\n", err)
		profiling.Exit(1)
	}

	outFile, err := os.Create(absOut)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: create output: %v\n", err)
		profiling.Exit(1)
	}

	if _, err := outFile.Write(exeData); err != nil {
		outFile.Close()
		fmt.Fprintf(os.Stderr, "geblang build: write executable: %v\n", err)
		profiling.Exit(1)
	}

	if err := bundle.Write(outFile, manifest, files); err != nil {
		outFile.Close()
		fmt.Fprintf(os.Stderr, "geblang build: write bundle: %v\n", err)
		profiling.Exit(1)
	}

	if err := outFile.Close(); err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: close output: %v\n", err)
		profiling.Exit(1)
	}

	if err := os.Chmod(absOut, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: chmod: %v\n", err)
		profiling.Exit(1)
	}

	// Sidecar NOTICES keeps distribution dirs licence-compliant even when
	// nobody runs the binary's --notices flag.
	noticesPath := absOut + ".NOTICES.txt"
	if err := os.WriteFile(noticesPath, []byte(notices.Text), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "geblang build: warn: write notices: %v\n", err)
	}

	fmt.Fprintf(os.Stdout, "built %s\n", absOut)
	fmt.Fprintf(os.Stdout, "wrote %s\n", noticesPath)

	if withDocker {
		if err := writeBuildDockerfile(absOut, dockerPort, dockerForce, serve); err != nil {
			fmt.Fprintf(os.Stderr, "geblang build: %v\n", err)
			profiling.Exit(1)
		}
	}
}

// entryMainSig describes the validated entry `main`: WantsArgs reports whether
// it takes the list<string> argument; ReturnsInt whether its : int return is
// used as the process exit code.
type entryMainSig struct {
	WantsArgs  bool
	ReturnsInt bool
	Line       int
}

const entryMainExpected = "expected `export func main()` or `export func main(list<string> args)`, optionally returning : int"

const bundledEntryFolder = "__entry__"

// validateEntry accepts an entry with a main, or one that runs code of its own, as geblang run does.
func validateEntry(prog *ast.Program, entry string) (entryMainSig, error) {
	if exportedMain(prog) != nil {
		return validateEntryMain(prog, entry)
	}
	for _, stmt := range prog.Statements {
		if fn, ok := stmt.(*ast.FunctionStatement); ok && fn.Name != nil && fn.Name.Value == "main" && !runsCode(prog) {
			return entryMainSig{}, fmt.Errorf("entry module %q declares main but does not export it, so nothing would run; write `export func main`", entry)
		}
	}
	if runsCode(prog) {
		// The script sees every argument through sys.args().
		return entryMainSig{WantsArgs: true}, nil
	}
	return validateEntryMain(prog, entry)
}

// runsCode reports that the file is a script that does something, not a module or a file that only declares things.
func runsCode(prog *ast.Program) bool {
	exports, calls := false, false
	for _, stmt := range prog.Statements {
		switch stmt := stmt.(type) {
		case *ast.ModuleStatement:
			return false
		case *ast.ImportStatement, *ast.FromImportStatement, *ast.FunctionStatement, *ast.ClassStatement, *ast.InterfaceStatement, *ast.EnumStatement, *ast.TypeAliasStatement:
		case *ast.ExportStatement:
			exports = true
		case *ast.DeclarationStatement, *ast.DestructuringStatement:
			ast.Inspect(stmt, func(node any) {
				if _, ok := node.(*ast.CallExpression); ok {
					calls = true
				}
			})
		default:
			return true
		}
	}
	return calls && !exports
}

// validateEntryMain checks the signature of an exported main; a failure means no binary.
func validateEntryMain(prog *ast.Program, entry string) (entryMainSig, error) {
	for _, stmt := range prog.Statements {
		exp, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		fn, ok := exp.Statement.(*ast.FunctionStatement)
		if !ok || fn.Name == nil || fn.Name.Value != "main" {
			continue
		}
		if fn.Async || len(fn.Generics) > 0 {
			return entryMainSig{}, fmt.Errorf("entry module %q exports an incompatible main; %s", entry, entryMainExpected)
		}
		sig := entryMainSig{ReturnsInt: isIntTypeRef(fn.ReturnType), Line: fn.Token.Line}
		switch len(fn.Parameters) {
		case 0:
		case 1:
			p := fn.Parameters[0]
			if p.Variadic || !isStringListTypeRef(p.Type) {
				return entryMainSig{}, fmt.Errorf("entry module %q main has an unsupported parameter; %s", entry, entryMainExpected)
			}
			sig.WantsArgs = true
		default:
			return entryMainSig{}, fmt.Errorf("entry module %q main takes too many parameters; %s", entry, entryMainExpected)
		}
		if fn.ReturnType != nil && !sig.ReturnsInt && !isVoidTypeRef(fn.ReturnType) {
			return entryMainSig{}, fmt.Errorf("entry module %q main has an unsupported return type; %s", entry, entryMainExpected)
		}
		return sig, nil
	}
	return entryMainSig{}, fmt.Errorf("entry module %q does not export a main function; %s", entry, entryMainExpected)
}

func isStringListTypeRef(t *ast.TypeRef) bool {
	if t == nil || t.Nullable || t.Operator != "" {
		return false
	}
	if t.ListAlias && t.Name == "string" && len(t.Arguments) == 0 {
		return true
	}
	return t.Name == "list" && len(t.Arguments) == 1 && t.Arguments[0] != nil && t.Arguments[0].Name == "string"
}

func isIntTypeRef(t *ast.TypeRef) bool {
	return t != nil && !t.Nullable && t.Operator == "" && t.Name == "int" && !t.ListAlias && len(t.Arguments) == 0
}

func isVoidTypeRef(t *ast.TypeRef) bool {
	return t != nil && t.Operator == "" && t.Name == "void" && !t.ListAlias && len(t.Arguments) == 0
}

// writeBuildDockerfile emits a Dockerfile beside the built binary: the
// bundle is a static, CGO-free executable, so a distroless base is
// enough. EXPOSE is only added when --docker-port is given (a built
// binary is not necessarily a server). Existing Dockerfiles are
// preserved unless --force.
func writeBuildDockerfile(absOut string, port int, force bool, serve bool) error {
	dir := filepath.Dir(absOut)
	name := filepath.Base(absOut)
	path := filepath.Join(dir, "Dockerfile")
	if !force {
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintf(os.Stdout, "geblang build: %s exists; left unchanged (use --force to overwrite)\n", path)
			return nil
		}
	}
	var sb strings.Builder
	sb.WriteString("# Generated by `geblang build --docker`. Re-run with --force to regenerate.\n")
	sb.WriteString("# Build context: the directory containing the built binary.\n")
	sb.WriteString("# distroless/base ships glibc, which the binary links dynamically.\n")
	sb.WriteString("FROM gcr.io/distroless/base-debian12\n")
	sb.WriteString("COPY " + name + " /app\n")
	sb.WriteString("COPY " + name + ".NOTICES.txt /app.NOTICES.txt\n")
	if serve && port == 0 {
		port = 8080
	}
	if port > 0 {
		sb.WriteString("EXPOSE " + strconv.Itoa(port) + "\n")
	}
	sb.WriteString("ENTRYPOINT [\"/app\"]\n")
	if serve {
		sb.WriteString("CMD [\"--host\", \"0.0.0.0\", \"--port\", \"" + strconv.Itoa(port) + "\"]\n")
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stdout, "wrote %s\n", path)
	return nil
}

func runBundled(b *bundle.Bundle) int {
	if err := installBundledRestriction(b.Manifest); err != nil {
		fmt.Fprintf(os.Stderr, "geblang: %v\n", err)
		return 2
	}
	if p := b.Manifest.Permissions; p != nil {
		if p.Onnx {
			native.SetOnnxEnabled(true)
		}
		if p.ProcessControl {
			native.SetProcessControlEnabled(true)
		}
		if p.Browser {
			native.SetBrowserEnabled(true)
		}
	}
	native.SetBundledAppInfo(bundledAppInfo(b.Manifest))
	args := os.Args[1:]
	if len(args) > 0 {
		flag := args[0]
		if short, ok := bundledShortFlags[flag]; ok && !b.Manifest.EntryMainArgs {
			flag = short
		}
		switch flag {
		case "--geblang-help":
			printBundledHelp(b)
			return 0
		case "--geblang-version":
			printBundledVersion(b)
			return 0
		case "--geblang-notices":
			fmt.Print(licenseText)
			return 0
		}
	}
	if b.Manifest.Serve {
		inv, err := parseServeArgs(args, true)
		if err != nil {
			fmt.Fprintln(os.Stderr, strings.Replace(err.Error(), "geblang serve", filepath.Base(os.Args[0]), 1))
			return 2
		}
		cfg, err := inv.flags.configJSON("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		native.SetServeConfig(cfg)
		stopOnSignals()
		args = inv.scriptArgs
	}
	return runBundledWithArgs(b, args)
}

// The unprefixed forms stay available when main() takes no arguments and so cannot use them.
var bundledShortFlags = map[string]string{
	"--help":     "--geblang-help",
	"-h":         "--geblang-help",
	"--version":  "--geblang-version",
	"--notices":  "--geblang-notices",
	"--licences": "--geblang-notices",
	"--licenses": "--geblang-notices",
}

func bundledAppInfo(m bundle.Manifest) native.AppInfo {
	name := m.Name
	if name == "" {
		name = m.Entry
	}
	info := native.AppInfo{Name: name, Version: m.AppVersion}
	for _, p := range m.Packages {
		info.Packages = append(info.Packages, native.AppPackage{Name: p.Name, Version: p.Version})
	}
	return info
}

func printBundledVersion(b *bundle.Bundle) {
	fmt.Print(bundledVersionText(b.Manifest))
}

// bundledVersionText is the app's name and version, then the runtime and each bundled package on its own line.
func bundledVersionText(m bundle.Manifest) string {
	name := m.Name
	if name == "" {
		name = m.Entry
	}
	var out strings.Builder
	out.WriteString(strings.TrimSpace(name+" "+m.AppVersion) + "\n")
	out.WriteString("  geblang " + version + "\n")
	for _, p := range m.Packages {
		out.WriteString("  " + strings.TrimSpace(p.Name+" "+p.Version) + "\n")
	}
	return out.String()
}

func printBundledHelp(b *bundle.Bundle) {
	bin := filepath.Base(os.Args[0])
	printBundledVersion(b)
	fmt.Printf(`
usage: %s [args...]

Runtime flags (recognised only as the first argument):
  --geblang-help      show this help
  --geblang-version   show the application, runtime and bundled package versions
  --geblang-notices   print third-party licence notices
%s`, bin, bundledHelpTail(b.Manifest.EntryMainArgs, b.Manifest.Serve))
}

func bundledHelpTail(mainTakesArgs bool, serve bool) string {
	if serve {
		return "\nThe application is a server: it accepts the geblang serve flags (--host, --port,\n--https-port, --tls-cert/--tls-key, --self-signed, --autocert, --redirect-https,\n--no-http); arguments after -- go to the application.\n"
	}
	if mainTakesArgs {
		return "\nAll other arguments, including --help and --version, go to the application.\n"
	}
	return "\nThe application takes no arguments, so --help, -h, --version and --notices\nare accepted as short forms.\n"
}

// pendingChunk is a bundled module's chunk held until every module's bundle path is known.
type pendingChunk struct {
	canonical string
	zipPath   string
	chunk     bytecode.Chunk
	program   *ast.Program
	source    []byte
	resolver  *modules.Resolver
}

// bundleRelativeSources rewrites alias-source paths to bundle zip paths; false when one lies outside the bundle.
func bundleRelativeSources(chunk *bytecode.Chunk, zipPaths map[string]string) bool {
	for i, src := range chunk.AliasSources {
		if src.Path == "" {
			continue
		}
		zipPath, ok := zipPaths[src.Path]
		if !ok {
			return false
		}
		chunk.AliasSources[i].Path = bytecode.BundleSourcePrefix + zipPath
	}
	return true
}

// rebasedBundleChunk points a bundled chunk's alias fingerprints at the extraction directory root; other chunks pass through unchanged.
func rebasedBundleChunk(gbc []byte, root string) []byte {
	chunk, err := bytecode.Decode(gbc)
	if err != nil || len(chunk.AliasSources) == 0 {
		return gbc
	}
	bytecode.RebaseBundleSources(&chunk, root)
	rebased, err := bytecode.Encode(chunk)
	if err != nil {
		return gbc
	}
	return rebased
}

// bundleDirName differs between engines that hold the same program, because each needs its own bytecode unpacked.
func bundleDirName(b *bundle.Bundle) string {
	sum := sha256.Sum256([]byte(b.Hash() + buildIdentity()))
	return bundleDirPrefix + hex.EncodeToString(sum[:])
}

func runBundledWithArgs(b *bundle.Bundle, args []string) int {
	tempRoot := os.TempDir()
	tempDir, private, err := extractBundleDir(tempRoot, bundleDirName(b), func(dir string) error {
		return b.ExtractToSeeding(dir, func(stage, sp string, src, gbc []byte, entry bool) {
			cacheDir := bytecodeCacheDirIn(filepath.Join(stage, cacheDirName))
			cachePath := moduleCachePath(cacheDir, sp, bytecode.SourceHash(src))
			if entry {
				cachePath = entryCachePath(cacheDir, sp, bytecode.SourceHash(markedMainSource(src)))
			}
			_ = os.MkdirAll(filepath.Dir(cachePath), 0o755)
			_ = os.WriteFile(cachePath, rebasedBundleChunk(gbc, dir), 0o644)
		})
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang: bundle extract: %v\n", err)
		return 1
	}
	if private {
		defer func() {
			// Windows cannot remove a file that is still open.
			_ = bundleDirLock.Close()
			_ = os.RemoveAll(tempDir)
		}()
	}
	if err := applyBundledLimits(b.Manifest); err != nil {
		fmt.Fprintf(os.Stderr, "geblang: %v\n", err)
		return 2
	}
	if private {
		limits.OnExit(func() { _ = os.RemoveAll(tempDir) })
	}
	evictStaleBundleDirs(tempRoot, filepath.Base(tempDir), bundleOwner(), time.Now())
	bundleCacheRoot = filepath.Join(tempDir, cacheDirName)
	runtime.SetTraceSourceRoot(tempDir)

	stdlibDir := filepath.Join(tempDir, "stdlib")
	modules.UseBundledStdlib(stdlibDir)
	modules.ConfineToBundle(tempDir)
	if err := useBundledExtensions(b.Manifest.Extensions, tempDir); err != nil {
		fmt.Fprintf(os.Stderr, "geblang: bundle extensions: %v\n", err)
		return 1
	}
	if info, err := os.Stat(stdlibDir); err == nil && info.IsDir() {
		if err := os.Setenv("GEBLANG_STDLIB", stdlibDir); err != nil {
			fmt.Fprintf(os.Stderr, "geblang: set GEBLANG_STDLIB: %v\n", err)
			return 1
		}
	}

	if err := os.Setenv("GEBLANG_BUNDLE_DIR", tempDir); err != nil {
		fmt.Fprintf(os.Stderr, "geblang: set GEBLANG_BUNDLE_DIR: %v\n", err)
		return 1
	}

	var allowFFI []string
	if p := b.Manifest.Permissions; p != nil {
		allowFFI = p.FFI
	}
	if b.Manifest.ServeDocRoot {
		static := filepath.Join(tempDir, docRootBundleDir)
		if err := os.MkdirAll(static, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "geblang: %v\n", err)
			return 1
		}
		if err := setServeRoot(static); err != nil {
			fmt.Fprintf(os.Stderr, "geblang: %v\n", err)
			return 1
		}
		return runBundledEntry(b.Manifest.Entry, args, filepath.Join(tempDir, "src"), allowFFI)
	}
	if b.Manifest.Serve {
		return runBundledServe(b.Manifest.Entry, args, filepath.Join(tempDir, "src"), allowFFI)
	}
	return runBundledEntry(b.Manifest.Entry, args, filepath.Join(tempDir, "src"), allowFFI)
}

// runBundledEntry runs the entry module as the program, as `geblang run` does, so its names read the same in a built binary.
func runBundledEntry(entry string, args []string, srcDir string, allowFFI []string) int {
	bundleSourceRoot = srcDir
	sourcePath := filepath.Join(srcDir, filepath.FromSlash(strings.ReplaceAll(entry, ".", "/"))+".gb")
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang: read %s: %v\n", sourcePath, err)
		return 1
	}
	program, source, err := entryProgram(sourcePath, raw)
	if err != nil {
		fmt.Fprintln(limits.Stderr(), err)
		return 1
	}
	exitCode, err := runScript(sourcePath, args, source, program, executionAuto, allowFFI, limits.Stdout(), nil)
	if err != nil {
		fmt.Fprintln(limits.Stderr(), err)
		return 1
	}
	return exitCode
}

// entryProgram parses a file to run as the program, with embeds folded and an exported main invoked.
func entryProgram(sourcePath string, source []byte) (*ast.Program, []byte, error) {
	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		return nil, nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	if err := foldEmbeds(program, sourcePath); err != nil {
		return nil, nil, err
	}
	return program, withMainInvocation(program, source), nil
}

// compileBundleEntry compiles the entry as runBundledEntry runs it, so the built binary starts from a cached chunk.
func compileBundleEntry(sourcePath string, source []byte, resolver *modules.Resolver) (bytecode.Chunk, error) {
	program, source, err := entryProgram(sourcePath, source)
	if err != nil {
		return bytecode.Chunk{}, err
	}
	return bytecode.CompileWithOptions(program, source, version, bytecode.CompileOptions{NativeSymbols: evaluator.CachedNativeModuleSymbols(), TypeAliasLookup: check.TypeAliasLookup(program, resolver, nil), ClassRelations: check.ClassRelations(program, resolver, nil)})
}

// resourceSpec is one bundle resource: a source path or glob (relative to the
// project root), with an optional bundle destination. When dest is empty the
// file keeps its project-relative path, so dev and bundled reads share a path.
// A non-empty dest remaps the source there (a dir's contents mirror under dest,
// a single file lands at dest), letting a build stage processed copies without
// disturbing the source tree.
type resourceSpec struct {
	src  string
	dest string
	cli  bool
}

// parseResourceSpec parses a --resource value of the form "src" or "src=dest".
func parseResourceSpec(arg string) resourceSpec {
	if i := strings.Index(arg, "="); i >= 0 {
		return resourceSpec{src: arg[:i], dest: filepath.ToSlash(arg[i+1:]), cli: true}
	}
	return resourceSpec{src: arg, cli: true}
}

// resolveBundlePermissions folds the manifest permissions block and --allow-* flags into the baked capability set (nil when empty).
func resolveBundlePermissions(m modules.ManifestPermissions, cliFFI []string, cliOnnx, cliProcessControl, cliBrowser bool) *bundle.Permissions {
	var ffiPatterns []string
	if m.FFI != nil && m.FFI.Enabled {
		for _, lib := range m.FFI.Libraries {
			if lib.Path != "" {
				ffiPatterns = append(ffiPatterns, lib.Path)
			} else if lib.Glob != "" {
				ffiPatterns = append(ffiPatterns, lib.Glob)
			}
		}
	}
	ffiPatterns = append(ffiPatterns, cliFFI...)
	onnx := m.Onnx || cliOnnx
	proc := m.ProcessControl || cliProcessControl
	browser := m.Browser || cliBrowser
	if len(ffiPatterns) == 0 && !onnx && !proc && !browser {
		return nil
	}
	return &bundle.Permissions{FFI: ffiPatterns, Onnx: onnx, ProcessControl: proc, Browser: browser}
}

// collectResources resolves resource specs into bundle ZIP entries keyed by
// their bundle path. Directories embed recursively; otherwise the source is
// treated as a glob.
func collectResources(root string, specs []resourceSpec) (map[string][]byte, error) {
	out := map[string][]byte{}
	resolvedRoot, err := native.RealPath(root)
	if err != nil {
		return nil, fmt.Errorf("resource root %q: %w", root, err)
	}

	put := func(bundlePath, diskPath, allowedRoot string) error {
		bundlePath = filepath.ToSlash(bundlePath)
		if bundlePath == ".." || strings.HasPrefix(bundlePath, "../") {
			return fmt.Errorf("resource %q maps outside the bundle", diskPath)
		}
		if bundlePath == "BUNDLE.json" || bundlePath == "src" || strings.HasPrefix(bundlePath, "src/") || bundlePath == "stdlib" || strings.HasPrefix(bundlePath, "stdlib/") {
			return fmt.Errorf("resource path %q collides with a reserved bundle directory", bundlePath)
		}
		resolvedPath, err := native.RealPath(diskPath)
		if err != nil {
			return fmt.Errorf("resource %q: %w", diskPath, err)
		}
		rel, err := filepath.Rel(allowedRoot, resolvedPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("resource %q escapes the project directory", diskPath)
		}
		data, err := os.ReadFile(diskPath)
		if err != nil {
			return err
		}
		out[bundlePath] = data
		return nil
	}

	// bundlePathFor maps a matched disk path to its bundle path. base is the
	// directory the match is relative to (the spec's source dir, or root for a
	// bare file/glob); dest, when set, replaces that base prefix.
	bundlePathFor := func(diskPath, base, dest string) (string, error) {
		rel, err := filepath.Rel(base, diskPath)
		if err != nil {
			return "", err
		}
		rel = filepath.ToSlash(rel)
		if dest != "" {
			if rel == "." {
				return dest, nil
			}
			return dest + "/" + rel, nil
		}
		projRel, err := filepath.Rel(root, diskPath)
		if err != nil {
			return "", err
		}
		projRel = filepath.ToSlash(projRel)
		if projRel == ".." || strings.HasPrefix(projRel, "../") {
			return "", fmt.Errorf("resource %q is outside the project directory", diskPath)
		}
		return projRel, nil
	}

	addPath := func(diskPath, dest string, explicitExternal bool) error {
		allowedRoot := resolvedRoot
		if explicitExternal {
			resolvedSource, resolveErr := native.RealPath(diskPath)
			if resolveErr != nil {
				return fmt.Errorf("resource %q: %w", diskPath, resolveErr)
			}
			allowedRoot = resolvedSource
		}
		info, err := os.Stat(diskPath)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return filepath.WalkDir(diskPath, func(p string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() {
					return nil
				}
				bundlePath, err := bundlePathFor(p, diskPath, dest)
				if err != nil {
					return err
				}
				return put(bundlePath, p, allowedRoot)
			})
		}
		if dest != "" {
			return put(dest, diskPath, allowedRoot)
		}
		bundlePath, err := bundlePathFor(diskPath, root, "")
		if err != nil {
			return err
		}
		return put(bundlePath, diskPath, allowedRoot)
	}

	for _, spec := range specs {
		if spec.src == "" {
			continue
		}
		abs := spec.src
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, spec.src)
		}
		explicitExternal := spec.cli && filepath.IsAbs(spec.src) && spec.dest != ""
		if _, err := os.Stat(abs); err == nil {
			if err := addPath(abs, spec.dest, explicitExternal); err != nil {
				return nil, err
			}
			continue
		}
		matches, err := filepath.Glob(abs)
		if err != nil {
			return nil, fmt.Errorf("resource pattern %q: %w", spec.src, err)
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("resource pattern %q matched no files", spec.src)
		}
		for _, m := range matches {
			dest := spec.dest
			if dest != "" {
				dest = dest + "/" + filepath.Base(m)
			}
			if err := addPath(m, dest, explicitExternal); err != nil {
				return nil, err
			}
		}
	}

	return out, nil
}

// reportBuildCompileError fails the build on a genuine static error; a VM capability gap only warns.
func reportBuildCompileError(canonical string, err error) {
	if bytecode.IsParityError(err) {
		fmt.Fprintf(os.Stderr, "geblang build: warn: compile %s: %v\n", canonical, err)
		return
	}
	fmt.Fprintf(os.Stderr, "geblang build: module %s: %v\n", canonical, err)
	profiling.Exit(1)
}

// buildModuleOrder puts the entry first so a broken import is reported as run reports it, then sorts the rest for reproducible builds.
func buildModuleOrder(all map[string]bundle.Module, entry string) []string {
	order := make([]string, 0, len(all))
	for canonical := range all {
		if canonical != entry {
			order = append(order, canonical)
		}
	}
	sort.Strings(order)
	if _, ok := all[entry]; ok {
		order = append([]string{entry}, order...)
	}
	return order
}

// bundledExtensionConfig is the manifest's extensions section as stored in a bundle, or nil when it has none.
func bundledExtensionConfig(manifestPath string) (json.RawMessage, error) {
	configs, err := evaluator.ManifestExtensions(manifestPath)
	if err != nil || len(configs) == 0 {
		return nil, err
	}
	return json.Marshal(configs)
}

// useBundledExtensions runs extension commands in the bundle root, where resources keep their project paths.
func useBundledExtensions(raw json.RawMessage, root string) error {
	configs := map[string]*evaluator.ExtensionConfig{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &configs); err != nil {
			return err
		}
	}
	evaluator.UseBundledExtensions(root, configs)
	return nil
}
