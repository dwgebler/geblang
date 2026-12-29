package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/bcloader"
	"geblang/internal/bundle"
	"geblang/internal/bytecode"
	"geblang/internal/check"
	"geblang/internal/embedfold"
	"geblang/internal/evaluator"
	"geblang/internal/idehost"
	"geblang/internal/lexer"
	"geblang/internal/limits"
	"geblang/internal/memwatch"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/privdir"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
	geblangver "geblang/internal/version"
)

const version = geblangver.Geblang
const bannerString = "Geblang Version %s, ©2026 David Gebler.\n===========================================\n"

type executionMode int

const (
	executionAuto executionMode = iota
	executionEvaluatorOnly
	executionVMStrict
)

func main() {
	defer privdir.RemoveTemps()
	defer limits.Settle()
	native.InstallHeapFloor()
	// GEBLANG_PPROF=addr starts Go's pprof HTTP endpoint for engine
	// profiling (dev tool; no effect when unset).
	if addr := os.Getenv("GEBLANG_PPROF"); addr != "" {
		// Mutex/block sampling so /debug/pprof/mutex and /block attribute contention.
		goruntime.SetMutexProfileFraction(5)
		goruntime.SetBlockProfileRate(1000000)
		if ln, err := pprofListener(addr); err != nil {
			fmt.Fprintf(os.Stderr, "geblang: pprof listener: %v\n", err)
		} else {
			go func() { _ = http.Serve(ln, nil) }()
		}
	}
	// GEBLANG_PROFILE=path samples the program's Geblang call stacks and
	// writes a report there (and folded stacks beside it) when it exits.
	if path := os.Getenv("GEBLANG_PROFILE"); path != "" {
		profiling.Start(path)
	}
	// GEBLANG_GO_PROFILE=path writes Go CPU, lock-contention and heap
	// profiles of the engine itself when the program exits.
	if path := os.Getenv("GEBLANG_GO_PROFILE"); path != "" {
		startGoProfile(path)
	}
	if usesProcessModuleCache(os.Args[1:]) {
		modules.EnableProcessCache()
		analysisModuleCache.EnableAnalysisMemo()
	}
	if wd, err := os.Getwd(); err == nil {
		runtime.SetTraceSourceRoot(wd)
	}
	if b, err := bundle.OpenFromExecutable(); err == nil && b != nil {
		profiling.Exit(runBundled(b))
	}

	if len(os.Args) > 1 && (os.Args[1] == "help" || os.Args[1] == "--help" || os.Args[1] == "-h") {
		fmt.Fprintf(os.Stdout, bannerString, version)
		topic := ""
		if len(os.Args) > 2 {
			topic = os.Args[2]
		}
		if !printHelp(os.Stdout, topic) {
			fmt.Fprintf(os.Stderr, "unknown help topic %s\n", topic)
			profiling.Exit(2)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Fprintf(os.Stdout, "geblang %s\n", version)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "licenses" {
		noPager := false
		for _, a := range os.Args[2:] {
			if a == "--no-pager" {
				noPager = true
			}
			if a == "--help" || a == "-h" {
				printHelp(os.Stdout, "licenses")
				return
			}
		}
		writePaged(os.Stdout, licenseText, noPager)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "completion" {
		runCompletion(os.Args[2:])
		return
	}
	if len(os.Args) > 2 && isHelpArg(os.Args[2]) {
		topic := os.Args[1]
		if topic == "--module" || topic == "-m" {
			topic = "module"
		}
		if printHelp(os.Stdout, topic) {
			return
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "run" {
		// Explicit alias for the default script path (never re-read as a subcommand).
		runScriptOrModule(os.Args[2:])
		profiling.Finish()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		profiling.Exit(runServeCommand(os.Args[2:], os.Stdout, os.Stderr))
	}
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		code, err := runWorkerCommand(os.Args[2:], os.Stdout, os.Stderr)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		profiling.Exit(code)
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "test" {
		runTests(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "cache" {
		runCache(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "check" {
		runCheck(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "init" {
		runInit(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "doctor" {
		runDoctor(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "doc" {
		runDoc(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "install" {
		runInstall(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "resolve" {
		runResolve(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "fmt" {
		runFmt(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "dap" {
		runDap(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "lsp" {
		runLsp(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "build" {
		runBuild(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "bind" {
		runBind(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "-m" || os.Args[1] == "--module") {
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "usage: geblang -m <module> [args...]")
			profiling.Exit(2)
		}
		if err := (&restrictFlags{}).install(moduleEntryPath()); err != nil {
			exitRestrict(err)
		}
		exitCode, err := runModule(os.Args[2], os.Args[3:], executionAuto, false, nil, limits.Stdout(), limits.Stderr())
		if err != nil {
			fmt.Fprintln(limits.Stderr(), err)
			profiling.Exit(1)
		}
		profiling.Exit(exitCode)
	}
	if len(os.Args) == 1 {
		installREPLRestriction(&restrictFlags{})
		profiling.Exit(runREPL(os.Stdin, limits.Stdout(), limits.Stderr(), replConfig{}))
	}
	if len(os.Args) > 1 && os.Args[1] == "repl" {
		mode := executionEvaluatorOnly
		traceExec := false
		restrict := &restrictFlags{}
		args := os.Args[2:]
		for len(args) > 0 {
			if last, ok := restrict.takeOrExit(args, 0); ok {
				args = args[last+1:]
				continue
			}
			switch args[0] {
			case "--disable-vm":
				mode = executionEvaluatorOnly
				args = args[1:]
			case "--vm-strict", "--vm":
				mode = executionVMStrict
				args = args[1:]
			case "--trace-exec":
				traceExec = true
				args = args[1:]
			default:
				fmt.Fprintf(os.Stderr, "unknown repl option %s\n", args[0])
				profiling.Exit(2)
			}
		}
		installREPLRestriction(restrict)
		profiling.Exit(runREPL(os.Stdin, limits.Stdout(), limits.Stderr(), replConfig{mode: mode, traceExec: traceExec}))
	}

	runScriptOrModule(os.Args[1:])
	profiling.Finish()
}

func runScriptOrModule(args []string) {
	mode := executionAuto
	traceExec := false
	moduleName := ""
	var allowFFI []string
	restrict := &restrictFlags{}
	for len(args) > 0 {
		if last, ok := restrict.takeOrExit(args, 0); ok {
			args = args[last+1:]
			continue
		}
		switch args[0] {
		case "--disable-vm":
			mode = executionEvaluatorOnly
			args = args[1:]
		case "--vm-strict", "--vm":
			mode = executionVMStrict
			args = args[1:]
		case "--trace-exec":
			traceExec = true
			args = args[1:]
		case "--allow-ffi":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: --allow-ffi <path-or-glob>")
				profiling.Exit(2)
			}
			allowFFI = append(allowFFI, args[1])
			args = args[2:]
		case "--no-assert":
			bytecode.AssertionsDisabled = true
			args = args[1:]
		case "--allow-process-control":
			native.SetProcessControlEnabled(true)
			args = args[1:]
		case "--allow-onnx":
			native.SetOnnxEnabled(true)
			args = args[1:]
		case "--allow-browser":
			native.SetBrowserEnabled(true)
			args = args[1:]
		case "--profile":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: --profile <report-path>")
				profiling.Exit(2)
			}
			profiling.Start(args[1])
			args = args[2:]
		case "--go-profile":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: --go-profile <cpu.pprof>")
				profiling.Exit(2)
			}
			startGoProfile(args[1])
			args = args[2:]
		case "-m", "--module":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: geblang -m <module> [args...]")
				profiling.Exit(2)
			}
			moduleName = args[1]
			args = args[2:]
			goto doneFlags
		default:
			goto doneFlags
		}
	}
doneFlags:
	if moduleName != "" {
		if err := restrict.install(moduleEntryPath()); err != nil {
			exitRestrict(err)
		}
		exitCode, err := runModule(moduleName, args, mode, traceExec, allowFFI, limits.Stdout(), limits.Stderr())
		if err != nil {
			fmt.Fprintln(limits.Stderr(), err)
			profiling.Exit(1)
		}
		if exitCode != 0 {
			profiling.Exit(exitCode)
		}
		return
	}

	if len(args) < 1 {
		printUsage(os.Stderr)
		profiling.Exit(2)
	}
	if err := restrict.install(args[0]); err != nil {
		exitRestrict(err)
	}

	source, err := os.ReadFile(args[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "read %s: %v\n", args[0], err)
		profiling.Exit(1)
	}

	p := parser.New(lexer.New(string(source)))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		for _, msg := range p.Errors() {
			fmt.Fprintln(limits.Stderr(), msg)
		}
		profiling.Exit(1)
	}
	if err := foldEmbeds(program, args[0]); err != nil {
		fmt.Fprintln(limits.Stderr(), err)
		profiling.Exit(1)
	}
	source = withMainInvocation(program, source)
	// Cross-module analysis runs inside runScript: gated on the .gbc
	// cache miss for the VM, every invocation for the evaluator.
	exitCode, err := runScript(args[0], args[1:], source, program, mode, allowFFI, limits.Stdout(), traceWriter(traceExec, limits.Stderr()))
	if err != nil {
		fmt.Fprintln(limits.Stderr(), err)
		profiling.Exit(1)
	}
	if exitCode != 0 {
		profiling.Exit(exitCode)
	}
}

// foldEmbeds inlines embed(...) calls; the first fold problem is a load error.
func foldEmbeds(program *ast.Program, sourcePath string) error {
	if _, diags := embedfold.Fold(program, sourcePath, embedfold.Inline); len(diags) > 0 {
		d := diags[0]
		return fmt.Errorf("%s:%d:%d: %s", sourcePath, d.Line, d.Column, d.Message)
	}
	return nil
}

func printUsage(writer io.Writer) {
	fmt.Fprintln(writer, "Usage: geblang <command> [arguments...]")
	fmt.Fprintln(writer, "       geblang <script.gb> [args...]    run a script directly (shorthand)")
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "Running code:")
	fmt.Fprintln(writer, "  geblang <script.gb> [args...]      run a script with the bytecode VM (fallback to evaluator on unsupported constructs)")
	fmt.Fprintln(writer, "  geblang run <script.gb> [args...]  explicit alias for the bare script form")
	fmt.Fprintln(writer, "  geblang serve <app.gb|dir> [flags] serve handle() exports over HTTP")
	fmt.Fprintln(writer, "  geblang worker --entry <module>   run a durable job worker or queue operator command")
	fmt.Fprintln(writer, "  geblang --disable-vm <script.gb>   run a script with the tree-walking evaluator")
	_, _ = fmt.Fprintln(writer, "  geblang --vm-strict <script.gb>    run a script with the VM only (alias: --vm), failing instead of falling back")
	fmt.Fprintln(writer, "  geblang --trace-exec <script.gb>   print which engine handled the script")
	fmt.Fprintln(writer, "  geblang --no-assert <script.gb>    elide assert(...) calls (arguments are not evaluated)")
	fmt.Fprintln(writer, "  geblang --allow-ffi <path-or-glob> <script.gb>  enable FFI access to matching libraries (repeatable)")
	fmt.Fprintln(writer, "  geblang --allow-process-control <script.gb>  enable privileged process ops (setuid/setgid, kill/signal by pid)")
	fmt.Fprintln(writer, "  geblang --allow-onnx <script.gb>   enable local ONNX model inference (loads a native shared library)")
	fmt.Fprintln(writer, "  geblang --allow-browser <script.gb>  enable headless-browser automation (launches a browser subprocess)")
	fmt.Fprintln(writer, "  geblang --restrict pure [--grant <group>] <script.gb>  deny files, network, processes, environment and host details")
	fmt.Fprintln(writer, "  geblang --max-time <duration> <script.gb>  end the program at a limit; also --max-cpu, --max-memory, --max-output, --max-tasks, --max-depth, --max-value")
	fmt.Fprintln(writer, "  geblang --profile <report> <script.gb>  sample where the program spends its time; write a report and folded stacks")
	fmt.Fprintln(writer, "  geblang -m <module> [args...]      run the named module's exported main()")
	fmt.Fprintln(writer, "  geblang repl                       start the interactive REPL")
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "Project workflow:")
	fmt.Fprintln(writer, "  geblang init [--name n] [--source d]  scaffold a geblang.yaml manifest in the current directory")
	fmt.Fprintln(writer, "  geblang install [git-url[@ver]]    install a package or all manifest dependencies")
	_, _ = fmt.Fprintln(writer, "  geblang build --entry m --out p [--no-assert] [--native]  bundle the project into a single self-contained binary (more options: geblang help build)")
	fmt.Fprintln(writer, "  geblang fmt <file.gb> [...]        format files in place (use --stdin for piped input)")
	fmt.Fprintln(writer, "  geblang check [--strict] <path>    parse + lint without executing")
	fmt.Fprintln(writer, "  geblang test [--tag n] [-v] <p>    discover and run *_test.gb files")
	fmt.Fprintln(writer, "  geblang doc [--format m|json] <p>  extract API documentation from doc comments")
	fmt.Fprintln(writer, "  geblang bind <manifest.yaml>       generate a Geblang module wrapping a C-ABI shared library (FFI)")
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "IDE / tooling integration:")
	fmt.Fprintln(writer, "  geblang resolve [--explain] <module>  inspect module resolution and competing providers")
	fmt.Fprintln(writer, "  geblang lsp                        start the Language Server Protocol server (stdio)")
	fmt.Fprintln(writer, "  geblang dap                        start the Debug Adapter Protocol server (stdio)")
	fmt.Fprintln(writer, "  geblang doctor [--json]            inspect the local install for common setup issues")
	fmt.Fprintln(writer, "  geblang cache clean                purge the bytecode cache and unused standard library copies")
	fmt.Fprintln(writer, "  geblang cache stats [--json]       report bytecode cache size and entries")
	fmt.Fprintln(writer, "  geblang completion bash            print a bash completion script (source <(geblang completion bash))")
	fmt.Fprintln(writer)
	fmt.Fprintln(writer, "Help:")
	fmt.Fprintln(writer, "  geblang help [topic]               show detailed help for a command (topic == repl, run, build, ...)")
	fmt.Fprintln(writer, "  geblang --version                  print the Geblang version and exit")
	fmt.Fprintln(writer, "  geblang licenses [--no-pager]      print third-party attribution notices (paged on a terminal)")
}

func isHelpArg(arg string) bool {
	return arg == "--help" || arg == "-help" || arg == "-h" || arg == "help"
}

func writeRestrictHelp(writer io.Writer) {
	fmt.Fprintln(writer, "--restrict pure turns on restricted mode: files, network, processes, environment and host details are denied.")
	fmt.Fprintf(writer, "--grant <group> gives one group back and may be repeated; groups: %s. It cannot be used with --allow-*.\n", strings.Join(native.RestrictGroupNames(), ", "))
	writeLimitsHelp(writer)
}

func writeLimitsHelp(writer io.Writer) {
	fmt.Fprintln(writer, "Limits work with or without --restrict. Reaching one of the first four ends the program with the exit code shown:")
	fmt.Fprintln(writer, "  --max-time <duration>  time since the start, such as 5s or 500ms (exit 120)")
	fmt.Fprintln(writer, "  --max-cpu <duration>   processor time (exit 121)")
	fmt.Fprintln(writer, "  --max-memory <size>    memory, such as 128M; checked every few milliseconds (exit 122)")
	fmt.Fprintln(writer, "  --max-output <size>    standard output and standard error together (exit 123)")
	fmt.Fprintf(writer, "  --max-tasks <n>        tasks running at once; --max-depth <n> nested calls (default %d);\n", limits.MaxDepth)
	fmt.Fprintln(writer, "  --max-value <size>     one string or list built in a single step (default 1G)")
}

func printHelp(writer io.Writer, topic string) bool {
	switch strings.ToLower(topic) {
	case "":
		printUsage(writer)
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Run geblang with no arguments to start the REPL.")
		fmt.Fprintln(writer, "Use `geblang help <topic>` or `geblang <command> --help` for command details.")
		fmt.Fprintln(writer, "Topics: repl, run, module, worker, build, install, resolve, bind, fmt, lsp, dap, test, check, init, doctor, doc, cache, completion, licenses")
		return true
	case "repl":
		fmt.Fprintln(writer, "usage: geblang repl [--disable-vm|--vm-strict|--trace-exec] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]...")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Starts an interactive Geblang session. REPL commands include:")
		fmt.Fprintln(writer, "  :help, :quit, :reset, :load <file>, :vars, :imports, :stdlib, :modules, :members <module>, :mode, :history")
		writeRestrictHelp(writer)
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang repl")
		fmt.Fprintln(writer, "  geblang repl --vm-strict")
		return true
	case "run":
		fmt.Fprintln(writer, "usage: geblang [run] [--disable-vm|--vm-strict|--trace-exec] [--allow-ffi <path-or-glob>] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... [--profile <report>] [--go-profile <cpu.pprof>] <script.gb> [args...]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Runs a script. VM execution is attempted by default and falls back to the evaluator when needed.")
		fmt.Fprintln(writer, "The `run` verb is optional; `geblang app.gb` and `geblang run app.gb` are equivalent.")
		_, _ = fmt.Fprintln(writer, "--vm is an alias of --vm-strict.")
		fmt.Fprintln(writer, "`--allow-ffi <path-or-glob>` grants FFI access to matching libraries and may be repeated.")
		writeRestrictHelp(writer)
		fmt.Fprintln(writer, "`--profile <report>` samples the program's call stacks about once a millisecond and, when it exits,")
		fmt.Fprintln(writer, "writes a report of where the time went to <report> and folded stacks (for flame graphs) beside it.")
		fmt.Fprintln(writer, "GEBLANG_PROFILE=<report> does the same for any run, including a built binary.")
		fmt.Fprintln(writer, "`--go-profile <cpu.pprof>` profiles the engine itself rather than your code: it writes Go's CPU profile")
		fmt.Fprintln(writer, "there, and lock-contention and heap profiles beside it (<name>.mutex.pprof, <name>.heap.pprof), for")
		fmt.Fprintln(writer, "`go tool pprof`. Use it when time goes to garbage collection, memory or contention between workers.")
		fmt.Fprintln(writer, "GEBLANG_GO_PROFILE=<cpu.pprof> does the same for any run, including a built binary.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang app.gb")
		fmt.Fprintln(writer, "  geblang run app.gb")
		fmt.Fprintln(writer, "  geblang run --allow-ffi 'libm.so.*' app.gb")
		fmt.Fprintln(writer, "  geblang --vm-strict app.gb --port 8080")
		fmt.Fprintln(writer, "  geblang --trace-exec app.gb")
		fmt.Fprintln(writer, "  geblang run --restrict pure --grant env app.gb")
		fmt.Fprintln(writer, "  geblang --profile profile.txt app.gb")
		return true
	case "serve":
		fmt.Fprintln(writer, "usage: geblang serve [runtime flags] [serve flags] <app.gb|folder> [-- args...]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Serves the entry's exported handle(http.Request): http.Response over HTTP without")
		fmt.Fprintln(writer, "writing a server. Optional exports: serverOptions(): dict<string, any> (http.listen options,")
		fmt.Fprintln(writer, "overridden by flags) and shutdown(): void (runs after in-flight requests finish).")
		fmt.Fprintln(writer, "Given a folder, each .gb file is a page exporting handle (/about runs about.gb, the rest of")
		fmt.Fprintln(writer, "the path in req.pathInfo), other files are served as-is, and _ or . paths never are;")
		fmt.Fprintln(writer, "optional _404.gb, _error.gb and _serve.gb (serverOptions, shutdown) sit at the top.")
		fmt.Fprintln(writer, "Flags take `--flag value` or `--flag=value`; arguments after -- reach sys.args().")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "  --host <addr>            bind address (default 127.0.0.1)")
		fmt.Fprintln(writer, "  --port <n>               HTTP port (default 8080; 0 picks a free port)")
		fmt.Fprintln(writer, "  --https-port <n>         HTTPS port; needs one certificate source below")
		fmt.Fprintln(writer, "  --tls-cert <file> --tls-key <file>   PEM certificate and key")
		fmt.Fprintln(writer, "  --self-signed            in-memory development certificate")
		fmt.Fprintln(writer, "  --autocert <host>        ACME certificate for host (repeatable; needs a public --host)")
		fmt.Fprintln(writer, "  --autocert-cache <dir>   ACME cache directory")
		fmt.Fprintln(writer, "  --autocert-email <addr>  ACME account contact")
		fmt.Fprintln(writer, "  --redirect-https         HTTP port redirects to the HTTPS port")
		fmt.Fprintln(writer, "  --no-http                serve HTTPS only")
		fmt.Fprintln(writer, "  --dev                    reload when .gb or embedded files change; send stack traces in 500 responses")
		fmt.Fprintln(writer, "Runtime flags: --disable-vm, --vm-strict, --trace-exec, --no-assert, --allow-ffi <glob>,")
		fmt.Fprintln(writer, "--allow-process-control, --allow-onnx, --allow-browser.")
		fmt.Fprintln(writer, "Restricted mode is not supported: serve stops with an error when a flag, geblang.yaml or GEBLANG_RESTRICT asks for it.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang serve app.gb")
		fmt.Fprintln(writer, "  geblang serve --dev app.gb --port 9000")
		fmt.Fprintln(writer, "  geblang serve public --dev")
		fmt.Fprintln(writer, "  geblang serve app.gb --https-port 8443 --self-signed --redirect-https")
		return true
	case "worker":
		fmt.Fprintln(writer, "usage: geblang worker --entry module.name [--disable-vm|--vm-strict] [worker options] [-- worker options]")
		fmt.Fprintln(writer, "Run an ordinary worker module using jobs.cli. Options: --queue NAME, --job NAME, --concurrency N, --once, --max-jobs N, --scheduler-only.")
		fmt.Fprintln(writer, "Operations: stats --format json; dlq list --limit N; dlq retry/purge ID... or --all.")
		fmt.Fprintln(writer, "Everything after -- goes to the program, also an option that geblang has too, such as --max-time.")
		fmt.Fprintln(writer, "Restricted mode and limits are not supported: worker stops with an error when a flag, geblang.yaml or GEBLANG_RESTRICT asks for them.")
		return true
	case "build":
		fmt.Fprintln(writer, "usage: geblang build --entry module.name --out <path> [--native] [--runtime <path>] [--resource <path>] [--allow-ffi <glob>] [--allow-onnx] [--allow-process-control] [--allow-browser] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... [--docker [--docker-port N] [--force]] [<package-dir>]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Produces a self-contained executable from a Geblang package.")
		fmt.Fprintln(writer, "The output binary bundles reachable source files, precompiled bytecode,")
		fmt.Fprintln(writer, "source stdlib modules, and imported vendored package dependencies.")
		fmt.Fprintln(writer, "Running the output binary requires no separate geblang installation.")
		fmt.Fprintln(writer, "The entry module must `export func main()` or `export func main(list<string> args)`,")
		fmt.Fprintln(writer, "optionally returning : int used as the process exit code. A missing or")
		fmt.Fprintln(writer, "incompatible main is a build error and produces no binary.")
		fmt.Fprintln(writer, "--entry  canonical module name whose exported main is the entry point (required)")
		fmt.Fprintln(writer, "--out    output file path (required)")
		fmt.Fprintln(writer, "--native compile to a standalone native binary via the Go transpiler (experimental);")
		fmt.Fprintln(writer, "         calls the entry module's exported main, same as the bundled build")
		fmt.Fprintln(writer, "--runtime <p> embed the bundle into the runtime binary at p instead of this one")
		fmt.Fprintln(writer, "         (for cross-platform builds; p must be the same geblang version - see scripts/cross-build.sh)")
		fmt.Fprintln(writer, "--docker        also write a Dockerfile next to the binary")
		fmt.Fprintln(writer, "--docker-port N add EXPOSE N to the generated Dockerfile")
		fmt.Fprintln(writer, "--force         overwrite an existing generated Dockerfile")
		fmt.Fprintln(writer, "--no-assert     strip assert() calls from the bundled program")
		fmt.Fprintln(writer, "--resource <p>  embed the file or directory at p into the binary as a resource (repeat for multiple)")
		fmt.Fprintln(writer, "--allow-ffi <glob>       bake FFI access to libraries matching glob into the binary (capability)")
		fmt.Fprintln(writer, "--allow-onnx             bake local ONNX inference into the binary (capability)")
		fmt.Fprintln(writer, "--allow-process-control  bake process-control access into the binary (capability)")
		fmt.Fprintln(writer, "--allow-browser          bake headless-browser access into the binary (capability)")
		fmt.Fprintln(writer, "--restrict pure [--grant <group>]...  bake restricted mode into the binary; GEBLANG_RESTRICT can only tighten it")
		fmt.Fprintln(writer, "         (not with --serve, --native or an --allow-* flag)")
		fmt.Fprintln(writer, "--max-<limit> <value>...  bake limits into the binary: time, cpu, memory, output, tasks, depth or value")
		fmt.Fprintln(writer, "         (not with --serve or --native; `geblang help run` describes them)")
		fmt.Fprintln(writer, "<package-dir>  package root directory containing geblang.yaml (default: .)")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang build --entry app.main --out build/app")
		fmt.Fprintln(writer, "  geblang build --entry app.main --out build/app ./packages/app")
		fmt.Fprintln(writer, "  geblang build --entry app.main --out build/app --native")
		return true
	case "resolve":
		fmt.Fprintln(writer, "usage: geblang resolve [--explain] [--strict] [--from path] [--entry file] <module>")
		fmt.Fprintln(writer, "Show the selected source file or native built-in. --explain lists candidates and manifests.")
		fmt.Fprintln(writer, "--strict fails on multiple providers; normal execution keeps first-match resolution.")
		return true
	case "install":
		fmt.Fprintln(writer, "geblang install --workspace installs each listed workspace package's Git dependencies.")
		fmt.Fprintln(writer, "usage: geblang install [--update]")
		fmt.Fprintln(writer, "       geblang install <git-url>[@version] [<name>]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Without arguments, fetches all git dependencies declared in geblang.yaml")
		fmt.Fprintln(writer, "into vendor/ and pins their commit SHAs in geblang.lock. A dependency")
		fmt.Fprintln(writer, "already in geblang.lock is checked out at its locked commit; --update")
		fmt.Fprintln(writer, "resolves every dependency again and re-pins it.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "With a git URL, adds the dependency to geblang.yaml and fetches it.")
		fmt.Fprintln(writer, "The package name is derived from the URL's last path segment unless")
		fmt.Fprintln(writer, "an explicit <name> is provided.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "geblang.lock should be committed to source control for reproducible builds.")
		fmt.Fprintln(writer, "vendor/ may be gitignored and regenerated with geblang install.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang install")
		fmt.Fprintln(writer, "  geblang install https://github.com/acme/tools.git")
		fmt.Fprintln(writer, "  geblang install https://github.com/acme/tools.git@v1.2.0 acme.tools")
		return true
	case "fmt":
		_, _ = fmt.Fprintln(writer, "usage: geblang fmt [--check] [--clean] [--strip-comments] <file-or-dir> [...] | geblang fmt [...] --stdin")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Formats Geblang source files in place using canonical style:")
		fmt.Fprintln(writer, "  4-space indentation, braces on the same line, blank lines between top-level declarations.")
		fmt.Fprintln(writer, "Files with syntax errors are reported and left unchanged.")
		fmt.Fprintln(writer, "A directory formats every .gb file under it, skipping vendor/ and hidden directories.")
		_, _ = fmt.Fprintln(writer, "--check           list files that are not formatted and exit 1; change nothing")
		_, _ = fmt.Fprintln(writer, "--clean           drop redundant parentheses and flatten multi-line chains")
		_, _ = fmt.Fprintln(writer, "--strip-comments  remove comments")
		_, _ = fmt.Fprintln(writer, "--stdin (or -)    read stdin and write stdout; takes no file arguments")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang fmt src/main.gb")
		fmt.Fprintln(writer, "  geblang fmt src/")
		fmt.Fprintln(writer, "  geblang fmt --check .")
		return true
	case "lsp":
		_, _ = fmt.Fprintln(writer, "usage: geblang lsp [--tcp] [--port N] [--host <addr>]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Starts a Language Server Protocol (LSP) server on stdin/stdout.")
		fmt.Fprintln(writer, "The server publishes parse and semantic diagnostics on open/change.")
		fmt.Fprintln(writer, "Intended to be launched by an IDE extension (e.g. vscode-geblang).")
		fmt.Fprintln(writer)
		_, _ = fmt.Fprintln(writer, "--tcp          listen on 127.0.0.1 and print the address to stdout")
		_, _ = fmt.Fprintln(writer, "--port N       bind port N (default: 0, a random port); implies --tcp")
		_, _ = fmt.Fprintln(writer, "--host <addr>  bind this host instead of 127.0.0.1; implies --tcp; wildcard hosts are rejected")
		_, _ = fmt.Fprintln(writer, "Remote clients are unauthenticated; use a trusted interface or tunnel.")
		_, _ = fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang lsp")
		_, _ = fmt.Fprintln(writer, "  geblang lsp --tcp")
		return true
	case "dap":
		_, _ = fmt.Fprintln(writer, "usage: geblang dap [--tcp] [--port N] [--host <addr>]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Starts a Debug Adapter Protocol (DAP) server on stdin/stdout.")
		fmt.Fprintln(writer, "Supports breakpoints, step over/into/out, and variable inspection.")
		fmt.Fprintln(writer, "Intended to be launched by an IDE debug configuration (e.g. vscode-geblang).")
		fmt.Fprintln(writer)
		_, _ = fmt.Fprintln(writer, "--tcp          listen on 127.0.0.1 and print the address to stdout")
		_, _ = fmt.Fprintln(writer, "--port N       bind port N (default: 0, a random port); implies --tcp")
		_, _ = fmt.Fprintln(writer, "--host <addr>  bind this host instead of 127.0.0.1; implies --tcp; wildcard hosts are rejected")
		_, _ = fmt.Fprintln(writer, "Remote clients are unauthenticated; use a trusted interface or tunnel.")
		_, _ = fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang dap")
		_, _ = fmt.Fprintln(writer, "  geblang dap --tcp")
		return true
	case "module", "-m":
		fmt.Fprintln(writer, "usage: geblang [--disable-vm|--vm-strict|--trace-exec] [--allow-ffi <path-or-glob>] [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... -m <module> [args...]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Resolves a module and invokes its exported main() or main(args) function without a wrapper script.")
		fmt.Fprintln(writer, "VM execution is attempted by default and falls back to the evaluator when needed.")
		fmt.Fprintln(writer, "`--allow-ffi <path-or-glob>` grants FFI access in addition to permissions from geblang.yaml.")
		writeRestrictHelp(writer)
		fmt.Fprintln(writer, "Execution options must appear before `-m`; later arguments are passed to the module.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang -m http.server 8080")
		fmt.Fprintln(writer, "  geblang --allow-ffi 'libsqlite3*' -m app.cli")
		fmt.Fprintln(writer, "  geblang --vm-strict -m app.main --verbose")
		return true
	case "test":
		fmt.Fprintln(writer, "usage: geblang test [--jobs N] [--tag name] [--class pattern] [--method pattern] [--filter pattern]")
		fmt.Fprintln(writer, "                    [--runtime vm|evaluator] [--verbose|-v|--format <summary|verbose|teamcity>]")
		fmt.Fprintln(writer, "                    [--allow-ffi <glob>] [--allow-process-control] [--allow-onnx] [--allow-browser]")
		fmt.Fprintln(writer, "                    [--restrict pure [--grant <group>]...] [--max-<limit> <value>]... <file-or-dir>...")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Runs Geblang test files. Directory paths discover *_test.gb files recursively.")
		fmt.Fprintln(writer, "Several paths run in the order given; a file named twice runs once.")
		fmt.Fprintln(writer, "Tests run on the bytecode VM by default; a file the VM cannot compile fails loudly.")
		fmt.Fprintln(writer, "--jobs N runs up to N files in isolated processes (default 1); methods remain sequential.")
		fmt.Fprintln(writer, "Parallel output is buffered per file and printed in discovery order; failures are aggregated.")
		fmt.Fprintln(writer, "Each run points the temp dir (TMPDIR) at its own directory and removes it when the run ends.")
		fmt.Fprintln(writer, "--runtime evaluator (alias --disable-vm) runs the whole suite on the tree-walking evaluator.")
		fmt.Fprintln(writer, "A file with a '# @vm-divergence: <key>' comment and a matching KNOWN_DIVERGENCES.md row")
		fmt.Fprintln(writer, "runs on the evaluator as an accepted divergence and is reported in the summary.")
		fmt.Fprintln(writer, "--tag name runs only tests decorated with the given tag. Repeat to include multiple tags.")
		fmt.Fprintln(writer, "Name patterns are case-insensitive and accept * and ? wildcards; each flag can repeat.")
		fmt.Fprintln(writer, "--class pattern restricts the run to matching test classes; files with none are skipped.")
		fmt.Fprintln(writer, "--method pattern restricts the run to matching methods.")
		fmt.Fprintln(writer, "--filter pattern matches Class.method, or a class or method name when it has no dot.")
		fmt.Fprintln(writer, "A run whose filters match no tests fails with 'no tests matched the filters'.")
		fmt.Fprintln(writer, "--verbose / -v prints each test class and method with PASS/FAIL status (testdox-style).")
		fmt.Fprintln(writer, "--format teamcity emits ##teamcity[...] service messages for JetBrains IDE test runners.")
		fmt.Fprintln(writer, "--allow-ffi <glob> / --allow-process-control / --allow-onnx / --allow-browser grant the matching capability to the run (default-deny).")
		writeRestrictHelp(writer)
		fmt.Fprintln(writer, "Limits cover the whole run; with --jobs, --max-time does and each file gets the other limits to itself.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang test tests/user_test.gb")
		fmt.Fprintln(writer, "  geblang test tests/")
		fmt.Fprintln(writer, "  geblang test --jobs 4 tests/")
		fmt.Fprintln(writer, "  geblang test --tag integration tests/")
		fmt.Fprintln(writer, "  geblang test --verbose tests/")
		fmt.Fprintln(writer, "  geblang test --format teamcity tests/")
		fmt.Fprintln(writer, "  geblang test --class UserTest --method login tests/user_test.gb")
		fmt.Fprintln(writer, "  geblang test tests/core/ tests/stdlib/web_router_test.gb")
		fmt.Fprintln(writer, "  geblang test --filter 'User*.login*' tests/")
		return true
	case "check":
		fmt.Fprintln(writer, "usage: geblang check [--json] [--no-lint] [--strict] <file-or-dir>")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Parses, semantically checks, and lints Geblang files without executing them.")
		fmt.Fprintln(writer, "--json writes a structured report for CI and editor tooling.")
		fmt.Fprintln(writer, "--no-lint disables lint diagnostics. --strict exits non-zero on warnings.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang check src/")
		fmt.Fprintln(writer, "  geblang check --strict docs/examples/")
		fmt.Fprintln(writer, "  geblang check --json src/main.gb")
		return true
	case "init":
		fmt.Fprintln(writer, "usage: geblang init [--name name] [--source dir] [--force]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Creates a minimal geblang.yaml package manifest in the current directory.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang init --name acme.api")
		fmt.Fprintln(writer, "  geblang init --name acme.api --source src")
		return true
	case "licenses":
		_, _ = fmt.Fprintln(writer, "usage: geblang licenses [--no-pager]")
		_, _ = fmt.Fprintln(writer)
		_, _ = fmt.Fprintln(writer, "Prints the third-party attribution notices for this toolchain.")
		_, _ = fmt.Fprintln(writer, "On a terminal the text is paged through $PAGER (then less -R, then more);")
		_, _ = fmt.Fprintln(writer, "piped or redirected output is plain. --no-pager forces plain output.")
		_, _ = fmt.Fprintln(writer)
		_, _ = fmt.Fprintln(writer, "Examples:")
		_, _ = fmt.Fprintln(writer, "  geblang licenses")
		_, _ = fmt.Fprintln(writer, "  geblang licenses > NOTICES.txt")
		return true
	case "completion":
		fmt.Fprintln(writer, "usage: geblang completion bash")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Prints a shell completion script. Enable it for the current shell:")
		fmt.Fprintln(writer, "  source <(geblang completion bash)")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Or install it permanently by adding that line to ~/.bashrc.")
		fmt.Fprintln(writer, "Completes subcommands at the first position and filenames after.")
		return true
	case "doctor":
		fmt.Fprintln(writer, "usage: geblang doctor [--json]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Reports local Geblang tooling, manifest, and bytecode cache state.")
		fmt.Fprintln(writer, "--json writes a structured report for CI and editor tooling.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang doctor")
		fmt.Fprintln(writer, "  geblang doctor --json")
		return true
	case "doc":
		fmt.Fprintln(writer, "usage: geblang doc [--format markdown|json] [--out file] <file-or-dir>")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Generates source API documentation from Geblang declarations and docblocks.")
		fmt.Fprintln(writer, "When a file uses export, only exported declarations are included.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang doc src/")
		fmt.Fprintln(writer, "  geblang doc --format json src/")
		fmt.Fprintln(writer, "  geblang doc --out build/api.md src/")
		return true
	case "bind":
		fmt.Fprintln(writer, "usage: geblang bind [--out file] <manifest.yaml>")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Generates a Geblang module wrapping a C-ABI shared library according to the")
		fmt.Fprintln(writer, "manifest. With no --out, prints the generated source to stdout.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Manifest sections: module, library, doc, constants, structs, functions.")
		fmt.Fprintln(writer, "Types: VOID, INT8..INT64, UINT8..UINT64, FLOAT, DOUBLE, PTR, CSTRING, BYTES.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang bind bindings/sqlite.yaml --out src/sqlite.gb")
		fmt.Fprintln(writer, "  geblang bind bindings/libm.yaml > src/libm.gb")
		return true
	case "cache":
		fmt.Fprintln(writer, "usage: geblang cache clean")
		fmt.Fprintln(writer, "       geblang cache stats [--json]")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Inspects or removes your per-user bytecode cache (geblang/bytecode in the user cache directory).")
		fmt.Fprintln(writer, "clean also removes the standard library copies other Geblang builds left beside it.")
		fmt.Fprintln(writer, "--json writes structured cache stats.")
		fmt.Fprintln(writer)
		fmt.Fprintln(writer, "Examples:")
		fmt.Fprintln(writer, "  geblang cache stats")
		fmt.Fprintln(writer, "  geblang cache stats --json")
		fmt.Fprintln(writer, "  geblang cache clean")
		return true
	default:
		return false
	}
}

func runDoctor(args []string) {
	config, err := parseDoctorArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, "usage: geblang doctor [--json]")
		profiling.Exit(2)
	}
	report, err := collectDoctorReport(exec.LookPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		profiling.Exit(1)
	}
	if config.JSON {
		if err := writeDoctorJSON(os.Stdout, report); err != nil {
			fmt.Fprintln(os.Stderr, err)
			profiling.Exit(1)
		}
		return
	}
	writeDoctorReport(os.Stdout, report)
}

type doctorConfig struct {
	JSON bool
}

type doctorReport struct {
	GeblangVersion   string              `json:"geblangVersion"`
	WorkingDirectory string              `json:"workingDirectory"`
	GoPath           string              `json:"goPath,omitempty"`
	GoFound          bool                `json:"goFound"`
	Manifest         *doctorManifest     `json:"manifest,omitempty"`
	ManifestError    string              `json:"manifestError,omitempty"`
	Cache            doctorCacheSnapshot `json:"cache"`
	CacheError       string              `json:"cacheError,omitempty"`
	FFI              doctorFFI           `json:"ffi"`
	Permissions      doctorPermissions   `json:"permissions"`
	TestPermissions  doctorPermissions   `json:"testPermissions"`
	Restrict         *doctorRestrict     `json:"restrict,omitempty"`
}

// doctorRestrict is the restricted mode the manifest or GEBLANG_RESTRICT asks for.
type doctorRestrict struct {
	Preset string            `json:"preset,omitempty"`
	Source string            `json:"source,omitempty"`
	Error  string            `json:"error,omitempty"`
	Limits map[string]string `json:"limits,omitempty"`
	limits string
}

// doctorPermissions is what a script in the working directory receives from the manifest.
type doctorPermissions struct {
	Granted []string `json:"granted,omitempty"`
	Ignored string   `json:"ignored,omitempty"`
}

type doctorFFI struct {
	Enabled bool             `json:"enabled"`
	Source  string           `json:"source,omitempty"` // "manifest" or "none"
	Entries []doctorFFIEntry `json:"entries,omitempty"`
}

type doctorFFIEntry struct {
	Path string `json:"path,omitempty"`
	Glob string `json:"glob,omitempty"`
}

type doctorManifest struct {
	Path    string `json:"path"`
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
}

type doctorCacheSnapshot struct {
	Root     string `json:"root"`
	Files    int64  `json:"files"`
	Bytes    int64  `json:"bytes"`
	Disabled bool   `json:"disabled,omitempty"`
}

func parseDoctorArgs(args []string) (doctorConfig, error) {
	config := doctorConfig{}
	for _, arg := range args {
		switch arg {
		case "--json":
			config.JSON = true
		default:
			return config, fmt.Errorf("unknown doctor option %s", arg)
		}
	}
	return config, nil
}

// doctorPermissionsFor reports what the shared permissions rule grants a script in dir under scope.
func doctorPermissionsFor(manifest *modules.Manifest, dir string, scope modules.PermissionScope) (doctorPermissions, doctorFFI) {
	perms, reason := modules.PermissionsDecision(manifest, dir, scope)
	out := doctorPermissions{Ignored: reason}
	ffi := doctorFFI{Source: "none"}
	if perms == nil {
		return out, ffi
	}
	if perms.Onnx {
		out.Granted = append(out.Granted, "onnx")
	}
	if perms.ProcessControl {
		out.Granted = append(out.Granted, "processControl")
	}
	if perms.Browser {
		out.Granted = append(out.Granted, "browser")
	}
	if perms.FFI != nil {
		ffi = doctorFFI{Source: "manifest", Enabled: perms.FFI.Enabled}
		for _, lib := range perms.FFI.Libraries {
			ffi.Entries = append(ffi.Entries, doctorFFIEntry{Path: lib.Path, Glob: lib.Glob})
		}
		if perms.FFI.Enabled {
			out.Granted = append(out.Granted, "ffi")
		}
	}
	return out, ffi
}

func collectDoctorReport(lookPath func(string) (string, error)) (doctorReport, error) {
	wd, err := os.Getwd()
	if err != nil {
		return doctorReport{}, err
	}
	report := doctorReport{GeblangVersion: version, WorkingDirectory: wd}
	if path, err := lookPath("go"); err == nil {
		report.GoFound = true
		report.GoPath = path
	}
	resolver := modules.NewResolver([]string{wd})
	manifest, err := resolver.FindManifest(wd)
	if err != nil {
		report.ManifestError = err.Error()
	} else if manifest != nil {
		report.Manifest = &doctorManifest{
			Path:    manifest.Path,
			Name:    manifest.Name,
			Version: manifest.Version,
			Source:  manifest.Source,
		}
		report.Permissions, report.FFI = doctorPermissionsFor(manifest, wd, modules.ScopeModuleRoots)
		report.TestPermissions, _ = doctorPermissionsFor(manifest, wd, modules.ScopeManifestDir)
	}
	if launch, source, err := modules.CombineRestriction(modules.Launch{}, []string{wd}, nil); err != nil {
		report.Restrict = &doctorRestrict{Error: err.Error()}
	} else if launch.Policy != nil {
		report.Restrict = &doctorRestrict{Preset: launch.Policy.Preset(), Source: source, Limits: launch.Limits.Values(), limits: launch.Limits.String()}
		ignored := doctorPermissions{Ignored: "restricted mode is on"}
		report.Permissions, report.TestPermissions, report.FFI = ignored, ignored, doctorFFI{Source: "none"}
	}
	stats, err := bytecodeCacheStats()
	if err != nil {
		report.Cache = doctorCacheSnapshot{Root: bytecodeCacheLocation()}
		report.CacheError = err.Error()
	} else {
		report.Cache = doctorCacheSnapshot{Root: stats.Root, Files: stats.Files, Bytes: stats.Bytes}
	}
	report.Cache.Disabled = bytecodeCacheRoot() == ""
	return report, nil
}

func writeDoctorReport(writer io.Writer, report doctorReport) {
	fmt.Fprintf(writer, "geblang: %s\n", report.GeblangVersion)
	fmt.Fprintf(writer, "working directory: %s\n", report.WorkingDirectory)
	if report.GoFound {
		fmt.Fprintf(writer, "go: %s\n", report.GoPath)
	} else {
		fmt.Fprintln(writer, "go: not found")
	}
	if report.ManifestError != "" {
		fmt.Fprintf(writer, "manifest: error: %v\n", report.ManifestError)
	} else if report.Manifest == nil {
		fmt.Fprintln(writer, "manifest: not found")
	} else {
		fmt.Fprintf(writer, "manifest: %s\n", report.Manifest.Path)
		fmt.Fprintf(writer, "package: %s %s\n", valueOrDash(report.Manifest.Name), valueOrDash(report.Manifest.Version))
		fmt.Fprintf(writer, "source: %s\n", valueOrDash(report.Manifest.Source))
	}
	if report.Cache.Disabled {
		fmt.Fprintf(writer, "cache: disabled (no cache directory private to this user; %s is missing, shared or owned by another user)\n", report.Cache.Root)
	} else if report.CacheError != "" {
		fmt.Fprintf(writer, "cache: error: %v\n", report.CacheError)
	} else {
		fmt.Fprintf(writer, "cache: %s files=%d bytes=%d\n", report.Cache.Root, report.Cache.Files, report.Cache.Bytes)
	}
	if r := report.Restrict; r != nil {
		if r.Error != "" {
			fmt.Fprintf(writer, "restricted mode: error: %s\n", r.Error)
		} else {
			fmt.Fprintf(writer, "restricted mode: %s (from %s); manifest permissions and --grant are ignored\n", r.Preset, r.Source)
			if r.limits != "" {
				fmt.Fprintf(writer, "limits: %s\n", r.limits)
			}
			return
		}
	}
	writeDoctorPermissions(writer, "permissions", report.Permissions)
	if report.TestPermissions.Ignored != report.Permissions.Ignored {
		writeDoctorPermissions(writer, "test permissions", report.TestPermissions)
	}
	if report.Permissions.Ignored != "" {
		fmt.Fprintln(writer, "ffi: not granted (the manifest's permissions are ignored here; pass --allow-ffi)")
		return
	}
	writeDoctorFFI(writer, report.FFI)
}

func writeDoctorPermissions(writer io.Writer, label string, perms doctorPermissions) {
	switch {
	case perms.Ignored != "":
		fmt.Fprintf(writer, "%s: ignored: %s\n", label, perms.Ignored)
	case len(perms.Granted) == 0:
		fmt.Fprintf(writer, "%s: none from the manifest\n", label)
	default:
		fmt.Fprintf(writer, "%s: %s\n", label, strings.Join(perms.Granted, ", "))
	}
}

func writeDoctorFFI(writer io.Writer, ffi doctorFFI) {
	switch ffi.Source {
	case "manifest":
		if !ffi.Enabled {
			fmt.Fprintln(writer, "ffi: disabled by manifest (permissions.ffi.enabled is false)")
			return
		}
		if len(ffi.Entries) == 0 {
			fmt.Fprintln(writer, "ffi: enabled, allow-list empty (no libraries can load)")
			return
		}
		fmt.Fprintf(writer, "ffi: enabled, %d allow-list rule(s)\n", len(ffi.Entries))
		for _, entry := range ffi.Entries {
			if entry.Path != "" {
				fmt.Fprintf(writer, "  path %s\n", entry.Path)
			} else if entry.Glob != "" {
				fmt.Fprintf(writer, "  glob %s\n", entry.Glob)
			}
		}
	default:
		fmt.Fprintln(writer, "ffi: not configured (pass --allow-ffi or add a permissions.ffi block)")
	}
}

func writeDoctorJSON(writer io.Writer, report doctorReport) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

func valueOrDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

type initConfig struct {
	name   string
	source string
	force  bool
}

func runInit(args []string) {
	config, err := parseInitArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, "usage: geblang init [--name name] [--source dir] [--force]")
		profiling.Exit(2)
	}
	path, err := initPackage(config)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		profiling.Exit(1)
	}
	fmt.Printf("created %s\n", path)
}

func parseInitArgs(args []string) (initConfig, error) {
	config := initConfig{source: "src"}
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--name":
			if i+1 >= len(args) {
				return config, fmt.Errorf("geblang init --name expects a value")
			}
			config.name = args[i+1]
			i++
		case "--source":
			if i+1 >= len(args) {
				return config, fmt.Errorf("geblang init --source expects a directory")
			}
			config.source = args[i+1]
			i++
		case "--force":
			config.force = true
		default:
			return config, fmt.Errorf("unknown init option %s", args[i])
		}
	}
	return config, nil
}

func initPackage(config initConfig) (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if config.name == "" {
		config.name = packageNameFromDir(wd)
	}
	if config.name == "" {
		return "", fmt.Errorf("package name is required")
	}
	if config.source == "" {
		config.source = "src"
	}
	manifestPath := filepath.Join(wd, "geblang.yaml")
	if _, err := os.Stat(manifestPath); err == nil && !config.force {
		return "", fmt.Errorf("%s already exists; use --force to overwrite", manifestPath)
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Join(wd, config.source), 0o755); err != nil {
		return "", err
	}
	manifest := fmt.Sprintf("name: %s\nversion: 0.1.0\nsource: %s\npaths: []\ndependencies: {}\n", config.name, config.source)
	if err := os.WriteFile(manifestPath, []byte(manifest), 0o644); err != nil {
		return "", err
	}
	return manifestPath, nil
}

func packageNameFromDir(path string) string {
	name := strings.ToLower(filepath.Base(path))
	var b strings.Builder
	lastWasDot := false
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastWasDot = false
			continue
		}
		if !lastWasDot && b.Len() > 0 {
			b.WriteByte('.')
			lastWasDot = true
		}
	}
	return strings.Trim(b.String(), ".")
}

func runCheck(args []string) {
	config, err := parseCheckArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		fmt.Fprintln(os.Stderr, "usage: geblang check [--json] [--no-lint] [--strict] [--restrict pure [--grant group]...] <file-or-dir>")
		profiling.Exit(2)
	}
	result, err := checkGeblangPath(config)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		profiling.Exit(1)
	}
	if config.JSON {
		if err := writeCheckJSON(os.Stdout, result); err != nil {
			fmt.Fprintln(os.Stderr, err)
			profiling.Exit(1)
		}
	} else {
		for _, diagnostic := range result.Diagnostics {
			fmt.Fprintln(os.Stderr, diagnostic.String())
		}
		if len(result.Diagnostics) == 0 {
			fmt.Printf("checked %d file(s)\n", result.Checked)
		}
	}
	if result.HasErrors() || (config.Strict && result.HasWarnings()) {
		profiling.Exit(1)
	}
}

type checkConfig struct {
	Path   string
	JSON   bool
	Lint   bool
	Strict bool

	// nativeSymbols and moduleCache back the cross-module symbol check;
	// built once per run in checkGeblangPath and shared across files.
	nativeSymbols map[string]map[string]struct{}
	moduleCache   *check.ModuleCache

	restrict restrictFlags
}

type checkResult struct {
	Checked     int               `json:"checked"`
	Diagnostics []checkDiagnostic `json:"diagnostics"`
}

type checkDiagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Severity string `json:"severity"`
	Rule     string `json:"rule,omitempty"`
	Message  string `json:"message"`
}

func (d checkDiagnostic) String() string {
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

func (r checkResult) HasErrors() bool {
	for _, diagnostic := range r.Diagnostics {
		if diagnostic.Severity == "error" {
			return true
		}
	}
	return false
}

func (r checkResult) HasWarnings() bool {
	for _, diagnostic := range r.Diagnostics {
		if diagnostic.Severity == "warning" {
			return true
		}
	}
	return false
}

func parseCheckArgs(args []string) (checkConfig, error) {
	config := checkConfig{Lint: true}
	paths := []string{}
	for i := 0; i < len(args); i++ {
		if last, ok, err := config.restrict.take(args, i); err != nil {
			return config, err
		} else if ok {
			i = last
			continue
		}
		switch arg := args[i]; arg {
		case "--json":
			config.JSON = true
		case "--no-lint":
			config.Lint = false
		case "--strict":
			config.Strict = true
		default:
			paths = append(paths, arg)
		}
	}
	if len(paths) != 1 {
		return config, fmt.Errorf("geblang check expects one file or directory")
	}
	config.Path = paths[0]
	if config.restrict.limits.Any() {
		return config, fmt.Errorf("geblang check does not run the program and takes no --max-* limits")
	}
	_, err := config.restrict.resolve(nil)
	return config, err
}

func writeCheckJSON(writer io.Writer, result checkResult) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(result)
}

func checkGeblangPath(config checkConfig) (checkResult, error) {
	files, err := discoverGeblangFiles(config.Path)
	if err != nil {
		return checkResult{}, err
	}
	if len(files) == 0 {
		return checkResult{}, fmt.Errorf("no Geblang files found")
	}
	config.nativeSymbols = evaluator.CachedNativeModuleSymbols()
	config.moduleCache = check.NewModuleCache()
	result := checkResult{Checked: len(files), Diagnostics: []checkDiagnostic{}}
	programs := map[string]*ast.Program{}
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			result.Diagnostics = append(result.Diagnostics, checkDiagnostic{File: file, Severity: "error", Rule: "read", Message: err.Error()})
			continue
		}
		program, diagnostics := checkGeblangSource(file, string(source), config)
		result.Diagnostics = append(result.Diagnostics, diagnostics...)
		if program != nil {
			programs[file] = program
		}
	}
	result.Diagnostics = append(result.Diagnostics, checkModuleDeclarations(config, programs)...)
	imported := check.NewImportedModules(func(file string) check.Options {
		return checkOptions(config, file)
	})
	for _, file := range files {
		imported.AddChecked(file, programs[file])
	}
	for _, d := range imported.Diagnostics() {
		result.Diagnostics = append(result.Diagnostics, checkDiagnostic{File: d.File, Line: d.Line, Column: d.Column, Severity: string(d.Severity), Rule: d.Rule, Message: d.Message})
	}
	result.Diagnostics = uniqueCheckDiagnostics(result.Diagnostics)
	return result, nil
}

// uniqueCheckDiagnostics drops a module's error repeated by a same-module test file checked alongside it.
func uniqueCheckDiagnostics(diags []checkDiagnostic) []checkDiagnostic {
	seen := map[checkDiagnostic]bool{}
	out := diags[:0]
	for _, d := range diags {
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func checkOptions(config checkConfig, file string) check.Options {
	launch, err := config.restrict.resolve([]string{file})
	if err != nil {
		exitRestrict(err)
	}
	return check.Options{
		Restriction:   launch.Policy,
		Lint:          config.Lint,
		Resolver:      checkResolver(config, file),
		CrossModule:   true,
		NativeSymbols: config.nativeSymbols,
		ModuleCache:   config.moduleCache,
	}
}

func checkGeblangSource(file, source string, config checkConfig) (*ast.Program, []checkDiagnostic) {
	program, raw := check.Source(file, source, checkOptions(config, file))
	diagnostics := make([]checkDiagnostic, 0, len(raw))
	for _, d := range raw {
		diagnostics = append(diagnostics, checkDiagnostic{
			File:     d.File,
			Line:     d.Line,
			Column:   d.Column,
			Severity: string(d.Severity),
			Rule:     d.Rule,
			Message:  d.Message,
		})
	}
	return program, diagnostics
}

// isBytecodeParityError is the cmd/-package alias for
// bytecode.IsParityError. Kept as a thin wrapper so existing callers
// in this file don't need touching while the helper lives in the
// bytecode package, where it can also be reused by the DAP server's
// pre-flight check.
func isBytecodeParityError(err error) bool {
	return bytecode.IsParityError(err)
}

type moduleDeclaration struct {
	name   string
	file   string
	line   int
	column int
}

func checkModuleDeclarations(config checkConfig, programs map[string]*ast.Program) []checkDiagnostic {
	diagnostics := []checkDiagnostic{}
	declared := map[string][]moduleDeclaration{}
	files := make([]string, 0, len(programs))
	for file := range programs {
		files = append(files, file)
	}
	sort.Strings(files)
	for _, file := range files {
		program := programs[file]
		modules := []moduleDeclaration{}
		for index, stmt := range program.Statements {
			moduleStmt, ok := stmt.(*ast.ModuleStatement)
			if !ok {
				continue
			}
			name := strings.Join(moduleStmt.Path, ".")
			decl := moduleDeclaration{name: name, file: file, line: moduleStmt.Token.Line, column: moduleStmt.Token.Column}
			modules = append(modules, decl)
			if index != 0 {
				diagnostics = append(diagnostics, checkDiagnostic{
					File:     file,
					Line:     moduleStmt.Token.Line,
					Column:   moduleStmt.Token.Column,
					Severity: "error",
					Rule:     "module",
					Message:  "module declaration must be the first statement",
				})
			}
		}
		if len(modules) > 1 {
			for _, decl := range modules[1:] {
				diagnostics = append(diagnostics, checkDiagnostic{
					File:     decl.file,
					Line:     decl.line,
					Column:   decl.column,
					Severity: "error",
					Rule:     "module",
					Message:  "file contains more than one module declaration",
				})
			}
		}
		if len(modules) == 0 {
			continue
		}
		decl := modules[0]
		resolver := checkResolver(config, file)
		decl.name = check.CanonicalModuleName(file, decl.name, resolver)
		resolved, err := resolver.Resolve(decl.name)
		if err != nil {
			declared[decl.name] = append(declared[decl.name], decl)
			diagnostics = append(diagnostics, checkDiagnostic{
				File:     decl.file,
				Line:     decl.line,
				Column:   decl.column,
				Severity: "error",
				Rule:     "module",
				Message:  fmt.Sprintf("cannot resolve declared module %s", decl.name),
			})
			continue
		}
		if !sameFilePath(resolved, file) {
			if strings.HasSuffix(file, "_test.gb") {
				// Same-module test file: tests module X from inside X
				// (check.SameModuleTestProgram), not a duplicate.
				continue
			}
			diagnostics = append(diagnostics, checkDiagnostic{
				File:     decl.file,
				Line:     decl.line,
				Column:   decl.column,
				Severity: "error",
				Rule:     "module",
				Message:  fmt.Sprintf("declared module %s resolves to %s", decl.name, resolved),
			})
		}
		declared[decl.name] = append(declared[decl.name], decl)
	}
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		decls := declared[name]
		if len(decls) < 2 {
			continue
		}
		for _, decl := range decls {
			diagnostics = append(diagnostics, checkDiagnostic{
				File:     decl.file,
				Line:     decl.line,
				Column:   decl.column,
				Severity: "error",
				Rule:     "duplicate-module",
				Message:  fmt.Sprintf("module %s is declared in multiple checked files", name),
			})
		}
	}
	return diagnostics
}

func checkResolver(config checkConfig, file string) *modules.Resolver {
	// Root at the importing file's own directory (plus stdlib/manifest
	// paths added by NewResolver), matching how the runtime resolves
	// imports. Rooting at the check-target directory would let dotted
	// imports (async.http) resolve to sibling files under it instead of
	// the bundled stdlib module.
	return modules.NewImportResolver(file, []string{filepath.Dir(file)})
}

func sameFilePath(left, right string) bool {
	leftAbs, leftErr := filepath.Abs(left)
	rightAbs, rightErr := filepath.Abs(right)
	if leftErr == nil && rightErr == nil {
		return filepath.Clean(leftAbs) == filepath.Clean(rightAbs)
	}
	return filepath.Clean(left) == filepath.Clean(right)
}

func discoverGeblangFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	files := []string{}
	root := path
	err = filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && skippedSourceDir(entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), ".gb") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)
	return files, err
}

// skippedSourceDir excludes caches, installed dependencies and hidden directories from a directory walk; naming one explicitly still includes it.
func skippedSourceDir(name string) bool {
	return name == "vendor" || strings.HasPrefix(name, ".")
}

// permissionEntry is the script whose project manifest may grant capabilities; a built binary uses only its baked grants.
func permissionEntry(sourcePath string) string {
	if bundleSourceRoot != "" {
		return ""
	}
	if servePermissionEntry != "" {
		return servePermissionEntry
	}
	return sourcePath
}

type capabilitySet struct{ onnx, processControl, browser bool }

// launchCapabilities is the state before any manifest grant: launch flags, or a built binary's baked grants.
var launchCapabilities = sync.OnceValue(func() capabilitySet {
	return capabilitySet{onnx: native.OnnxEnabled(), processControl: native.ProcessControlEnabled(), browser: native.BrowserEnabled()}
})

// applyRunCapabilities recomputes the capabilities for each run or test file, so a grant never outlives the manifest or file that made it.
func applyRunCapabilities(entry string, scope modules.PermissionScope) {
	set := launchCapabilities()
	if _, perms := modules.ProjectPermissions(entry, scope, os.Stderr); perms != nil {
		set = capabilitySet{onnx: set.onnx || perms.Onnx, processControl: set.processControl || perms.ProcessControl, browser: set.browser || perms.Browser}
	}
	if native.ActiveRestriction() != nil {
		return
	}
	native.SetOnnxEnabled(set.onnx)
	native.SetProcessControlEnabled(set.processControl)
	native.SetBrowserEnabled(set.browser)
}

func runScript(sourcePath string, scriptArgs []string, source []byte, program *ast.Program, mode executionMode, allowFFI []string, stdout io.Writer, trace io.Writer) (code int, err error) {
	defer recoverInternalError(&code, &err)
	applyRunCapabilities(permissionEntry(sourcePath), modules.ScopeModuleRoots)
	memwatch.Start()
	// Keep advisory analysis warnings off the program's stdout (stderr instead).
	scriptResolver := modules.NewImportResolver(scriptDir(sourcePath), []string{scriptDir(sourcePath)})
	analyze := crossModuleAnalyzer(sourcePath, program, scriptResolver, limits.Stderr(), "warning: ")
	// On the VM path the cross-module analysis runs inside the compile
	// (cache-miss) step; track whether it ran so the eval fallback does
	// not re-run it.
	analyzedDuringCompile := false
	if mode != executionEvaluatorOnly {
		chunk, err := loadOrCompileBytecode(sourcePath, source, program, analyze, scriptResolver, nil)
		analyzedDuringCompile = true
		if err == nil {
			traceExecution(trace, "vm", "")
			basePaths := []string{scriptDir(sourcePath)}
			stateful := evaluator.NewWithArgsAndModulePaths(stdout, scriptArgs, basePaths)
			stateful.AssertionsDisabled = bytecode.AssertionsDisabled
			defer stateful.Cleanup()
			if policy, perr := stateful.BuildFFIPolicy(permissionEntry(sourcePath), modules.ScopeModuleRoots, allowFFI); perr == nil {
				stateful.SetFFIPolicy(policy)
			} else {
				return 1, perr
			}
			loaderOpts := bcloader.Options{
				Compile: func(canonical, sp string, src []byte, prog *ast.Program, modPaths []string) (bytecode.Chunk, error) {
					moduleResolver := modules.NewImportResolver(sp, modPaths)
					an := moduleAnalyzer(sp, src, prog, moduleResolver, stdout, fmt.Sprintf("warning: module %s: ", canonical))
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
			loader.SetEntry(modules.EntryImporter(program.DeclaredModule(), sourcePath, basePaths))
			bytecode.ResolveClassTypeAliases(&chunk, bcloader.ChunkTypeAliasLookup(chunk, program, "", basePaths))
			chunk.SetTraceSource("", sourcePath)
			loader.SetMainChunk(chunk)
			vm := bytecode.NewVMWithModuleLoader(chunk, stdout, loader)
			defer vm.Cleanup()
			loader.SetMainVM(vm)
			vm.OnImportsLoaded(analysisModuleCache.Release)
			vm.SetModulePaths(basePaths)
			vm.SetStatefulNativeCaller(stateful)
			stateful.SetMethodDispatcher(vm)
			if err := vm.Run(); err != nil {
				var exitErr bytecode.ExitError
				if errors.As(err, &exitErr) {
					return exitErr.Code, nil
				}
				return 1, err
			}
			return 0, nil
		}
		if mode == executionVMStrict {
			return 1, err
		}
		// A cross-module analysis error is a hard error on both backends;
		// never fall back to the evaluator on it.
		var aerr analysisError
		if errors.As(err, &aerr) {
			return 1, err
		}
		// Bytecode-compile errors that are NOT parity gaps are real
		// static-analysis errors (type mismatches, no-matching-overload,
		// undeclared identifiers). Abort instead of falling back to the
		// evaluator: running half the script before crashing on a
		// known-bad call is the worst possible failure mode.
		if !isBytecodeParityError(err) {
			return 1, err
		}
		traceExecution(trace, "evaluator", err.Error())
	} else {
		traceExecution(trace, "evaluator", "--disable-vm")
	}
	// The evaluator has no .gbc cache, so the analysis must run every
	// invocation to reject uncalled cross-module errors runtime alone
	// misses. Skip only when the VM compile step already analyzed.
	if !analyzedDuringCompile {
		if err := analyze(); err != nil {
			return 1, err
		}
	}
	return runEvaluator(sourcePath, scriptArgs, program, allowFFI, stdout)
}

// recoverInternalError reports a Go panic as an uncaught RuntimeError instead of a stack dump.
func recoverInternalError(code *int, err *error) {
	if r := recover(); r != nil {
		*code = 1
		*err = &runtime.UncaughtError{Class: "RuntimeError", Message: fmt.Sprintf("internal error: %v", r)}
	}
}

const moduleEntryName = "__geblang_module__.gb"

// moduleEntryPath stands for the generated entry of `geblang -m`, which runs in the working directory.
func moduleEntryPath() string {
	wd, err := os.Getwd()
	if err != nil {
		return moduleEntryName
	}
	return filepath.Join(wd, moduleEntryName)
}

func runModule(moduleName string, moduleArgs []string, mode executionMode, traceExec bool, allowFFI []string, stdout io.Writer, stderr io.Writer) (int, error) {
	if moduleName == "" {
		return 2, fmt.Errorf("module name is required")
	}
	wd, err := os.Getwd()
	if err != nil {
		return 1, err
	}
	callArgs := "sys.args()"
	if moduleMainTakesNoArgs(wd, moduleName) {
		callArgs = ""
	}
	alias := "__geb_module"
	source := []byte(fmt.Sprintf(`import sys;
import %s as %s;

let __geb_result = %s.main(%s);
if (__geb_result != null) {
    sys.exit(__geb_result as int);
}
`, moduleName, alias, alias, callArgs))
	sourcePath := filepath.Join(wd, moduleEntryName)
	program, err := parseAndAnalyze(sourcePath, string(source))
	if err != nil {
		return 1, err
	}
	return runScript(sourcePath, moduleArgs, source, program, mode, allowFFI, stdout, traceWriter(traceExec, stderr))
}

// moduleMainTakesNoArgs reports whether the module's exported main declares no parameters, as the direct-run path checks.
func moduleMainTakesNoArgs(wd, moduleName string) bool {
	path, err := modules.NewImportResolver(wd, []string{wd}).Resolve(moduleName)
	if err != nil {
		return false
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	p := parser.New(lexer.New(string(source)))
	main := exportedMain(p.ParseProgram())
	return main != nil && len(main.Parameters) == 0
}

func traceWriter(enabled bool, writer io.Writer) io.Writer {
	if !enabled {
		return nil
	}
	return writer
}

func traceExecution(writer io.Writer, engine string, reason string) {
	if writer == nil {
		return
	}
	if reason == "" {
		fmt.Fprintf(writer, "geblang: execution=%s\n", engine)
		return
	}
	fmt.Fprintf(writer, "geblang: execution=%s reason=%s\n", engine, reason)
}

func runEvaluator(sourcePath string, scriptArgs []string, program *ast.Program, allowFFI []string, stdout io.Writer) (int, error) {
	e := evaluator.NewWithArgsAndModulePaths(stdout, scriptArgs, []string{scriptDir(sourcePath)})
	e.AssertionsDisabled = bytecode.AssertionsDisabled
	e.SetModuleStaticChecker(cachedModuleStaticCheck)
	e.SetSourcePath(sourcePath)
	if policy, err := e.BuildFFIPolicy(permissionEntry(sourcePath), modules.ScopeModuleRoots, allowFFI); err == nil {
		e.SetFFIPolicy(policy)
	} else {
		return 1, err
	}
	defer e.Cleanup()
	result, err := e.Eval(program)
	if err != nil {
		return 1, err
	}
	if result.Exited {
		return result.ExitCode, nil
	}
	return 0, nil
}

// cachedModuleStaticCheck compiles an evaluator-imported module as the VM loader would, so a warm bytecode cache skips the work.
func cachedModuleStaticCheck(canonical, path string, source []byte, program *ast.Program, modulePaths []string) error {
	resolver := modules.NewImportResolver(path, modulePaths)
	analyze := moduleAnalyzer(path, nil, program, resolver, io.Discard, "")
	_, err := loadOrCompileBytecode(path, source, program, analyze, resolver, &moduleCacheTarget{canonical: canonical, paths: modulePaths})
	return err
}

func runCache(args []string) {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr, "usage: geblang cache clean")
		fmt.Fprintln(os.Stderr, "       geblang cache stats [--json]")
		profiling.Exit(2)
	}
	switch args[0] {
	case "clean":
		if len(args) != 1 {
			fmt.Fprintln(os.Stderr, "usage: geblang cache clean")
			profiling.Exit(2)
		}
		if err := cleanBytecodeCache(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			profiling.Exit(1)
		}
		fmt.Println("bytecode cache cleaned")
		removed, err := modules.RemoveUnusedStdlib()
		for _, dir := range removed {
			fmt.Printf("removed unused standard library %s\n", dir)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			profiling.Exit(1)
		}
	case "stats":
		config, err := parseCacheStatsArgs(args[1:])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			fmt.Fprintln(os.Stderr, "usage: geblang cache stats [--json]")
			profiling.Exit(2)
		}
		stats, err := bytecodeCacheStats()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			profiling.Exit(1)
		}
		if config.JSON {
			if err := writeCacheStatsJSON(os.Stdout, stats); err != nil {
				fmt.Fprintln(os.Stderr, err)
				profiling.Exit(1)
			}
			return
		}
		fmt.Printf("cache root: %s\n", stats.Root)
		fmt.Printf("files: %d\n", stats.Files)
		fmt.Printf("bytes: %d\n", stats.Bytes)
		if stats.Limit > 0 {
			fmt.Printf("limit: %d\n", stats.Limit)
		} else {
			fmt.Println("limit: off")
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: geblang cache clean")
		fmt.Fprintln(os.Stderr, "       geblang cache stats [--json]")
		profiling.Exit(2)
	}
}

func cleanBytecodeCache() error {
	return os.RemoveAll(bytecodeCacheLocation())
}

type cacheStats struct {
	Root  string `json:"root"`
	Files int64  `json:"files"`
	Bytes int64  `json:"bytes"`
	// Limit is 0 when the cache has none.
	Limit int64 `json:"limit"`
}

type cacheStatsConfig struct {
	JSON bool
}

func parseCacheStatsArgs(args []string) (cacheStatsConfig, error) {
	config := cacheStatsConfig{}
	for _, arg := range args {
		switch arg {
		case "--json":
			config.JSON = true
		default:
			return config, fmt.Errorf("unknown cache stats option %s", arg)
		}
	}
	return config, nil
}

func writeCacheStatsJSON(writer io.Writer, stats cacheStats) error {
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	return encoder.Encode(stats)
}

func bytecodeCacheStats() (cacheStats, error) {
	root := bytecodeCacheLocation()
	stats := cacheStats{Root: root, Limit: bytecodeCacheLimit()}
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return stats, nil
	} else if err != nil {
		return stats, err
	}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || filepath.Ext(path) != ".gbc" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		stats.Files++
		stats.Bytes += info.Size()
		return nil
	})
	return stats, err
}

func runTests(args []string) {
	sel := testSelection{}
	paths := []string{}
	format := "summary"
	allowFFI := []string{}
	evaluatorLane := false
	jobs := 1
	workerResultPath := ""
	workerLedgerRoot := ""
	capabilityArgs := []string{}
	restrict := &restrictFlags{}
	for i := 0; i < len(args); i++ {
		if last, ok := restrict.takeOrExit(args, i); ok {
			i = last
			continue
		}
		if strings.HasPrefix(args[i], "--jobs=") {
			var err error
			jobs, err = parseTestJobs(strings.TrimPrefix(args[i], "--jobs="))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				profiling.Exit(2)
			}
			continue
		}
		if strings.HasPrefix(args[i], "--runtime=") {
			if err := selectTestRuntime(strings.TrimPrefix(args[i], "--runtime="), &evaluatorLane); err != nil {
				fmt.Fprintln(os.Stderr, err)
				profiling.Exit(2)
			}
			continue
		}
		switch args[i] {
		case "--jobs":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --jobs expects a positive integer")
				profiling.Exit(2)
			}
			var err error
			jobs, err = parseTestJobs(args[i+1])
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				profiling.Exit(2)
			}
			i++
		case "--internal-test-ledger-root":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "missing test worker ledger root")
				profiling.Exit(2)
			}
			workerLedgerRoot = args[i+1]
			i++
		case "--internal-test-result":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "missing test worker result path")
				profiling.Exit(2)
			}
			workerResultPath = args[i+1]
			i++
		case "--runtime":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --runtime expects vm or evaluator")
				profiling.Exit(2)
			}
			if err := selectTestRuntime(args[i+1], &evaluatorLane); err != nil {
				fmt.Fprintln(os.Stderr, err)
				profiling.Exit(2)
			}
			i++
		case "--disable-vm":
			evaluatorLane = true
		case "--tag":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --tag expects a name")
				profiling.Exit(2)
			}
			sel.tags = append(sel.tags, args[i+1])
			i++
		case "--class":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --class expects a class name or pattern")
				profiling.Exit(2)
			}
			sel.classes = append(sel.classes, args[i+1])
			i++
		case "--method":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --method expects a method name or pattern")
				profiling.Exit(2)
			}
			sel.methods = append(sel.methods, args[i+1])
			i++
		case "--filter":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --filter expects a pattern such as Class.method")
				profiling.Exit(2)
			}
			sel.filters = append(sel.filters, args[i+1])
			i++
		case "--verbose", "-v":
			format = "verbose"
		case "--format":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --format expects one of summary, verbose, teamcity")
				profiling.Exit(2)
			}
			format = args[i+1]
			i++
		case "--allow-ffi":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "geblang test --allow-ffi expects a path or glob")
				profiling.Exit(2)
			}
			allowFFI = append(allowFFI, args[i+1])
			i++
		case "--allow-process-control":
			native.SetProcessControlEnabled(true)
			capabilityArgs = append(capabilityArgs, args[i])
		case "--allow-onnx":
			native.SetOnnxEnabled(true)
			capabilityArgs = append(capabilityArgs, args[i])
		case "--allow-browser":
			native.SetBrowserEnabled(true)
			capabilityArgs = append(capabilityArgs, args[i])
		default:
			paths = append(paths, args[i])
		}
	}
	switch format {
	case "summary", "verbose", "teamcity":
	default:
		fmt.Fprintf(os.Stderr, "geblang test --format must be one of summary, verbose, teamcity (got %q)\n", format)
		profiling.Exit(2)
	}
	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "usage: geblang test [--jobs N] [--tag name] [--class pattern] [--method pattern] [--filter pattern] [--verbose|--format <summary|verbose|teamcity>] <file-or-dir>...")
		profiling.Exit(2)
	}
	if err := sel.validate(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		profiling.Exit(2)
	}
	cleanupTemp := func() {}
	if workerResultPath == "" {
		cleanupTemp = useTestTempRoot()
	} else {
		endWithRunner()
	}
	defer cleanupTemp()
	exit := func(code int) {
		cleanupTemp()
		profiling.Exit(code)
	}
	files, ledgerRoots, err := discoverTestPaths(paths)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		exit(1)
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "no test files found")
		exit(1)
	}
	launch, err := restrict.resolve(files)
	if err != nil {
		exitRestrict(err)
	}
	if policy := launch.Policy; policy != nil {
		if err := native.InstallRestriction(policy.ForTests()); err != nil {
			exitRestrict(err)
		}
	}
	enforced := launch.Limits
	if jobs > 1 {
		// Each worker enforces the other limits on itself.
		enforced = limits.Set{limits.Time: enforced[limits.Time]}
	}
	if err := applyLimits(enforced); err != nil {
		exitRestrict(err)
	}
	limits.OnExit(cleanupTemp)
	if workerResultPath != "" && workerLedgerRoot != "" {
		for _, file := range files {
			ledgerRoots[file] = workerLedgerRoot
		}
	}
	annotations := map[string]string{}
	for _, file := range files {
		key, err := scanVMDivergence(file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			exit(1)
		}
		annotations[file] = key
	}
	if err := validateDivergencesByRoot(files, annotations, ledgerRoots); err != nil {
		fmt.Fprintln(os.Stderr, err)
		exit(1)
	}
	if workerResultPath != "" {
		if jobs != 1 || len(files) != 1 {
			fmt.Fprintln(os.Stderr, "a test worker requires one file and jobs=1")
			exit(2)
		}
		file := files[0]
		total, failed, skipped, runErr := runTestFile(file, sel, format, allowFFI, evaluatorLane || annotations[file] != "")
		result := testFileResult{Total: total, Failed: failed, Skipped: skipped}
		if runErr != nil {
			result.Error = runErr.Error()
		}
		if err := writeTestFileResult(workerResultPath, result); err != nil {
			fmt.Fprintln(os.Stderr, err)
			exit(1)
		}
		if runErr != nil || failed > 0 {
			exit(1)
		}
		return
	}
	total := int64(0)
	failed := int64(0)
	skipped := int64(0)
	divergences := 0
	fileErrors := 0
	limitCode := 0
	for _, file := range files {
		if !evaluatorLane && annotations[file] != "" {
			divergences++
		}
	}
	if jobs > 1 {
		workerArgs := []string{"test", "--jobs", "1", "--format", format}
		if evaluatorLane {
			workerArgs = append(workerArgs, "--runtime", "evaluator")
		}
		workerArgs = append(workerArgs, sel.args()...)
		for _, path := range allowFFI {
			workerArgs = append(workerArgs, "--allow-ffi", path)
		}
		workerArgs = append(workerArgs, capabilityArgs...)
		workerArgs = append(workerArgs, launchArgs(launch)...)
		results, err := runParallelTestFiles(files, ledgerRoots, jobs, workerArgs, launch.Limits)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			exit(1)
		}
		for index, result := range results {
			_, _ = os.Stderr.Write(result.stderr)
			_, _ = os.Stdout.Write(result.stdout)
			if result.Error != "" {
				reportTestFileFailure(files[index], result.Error, format)
				fileErrors++
			}
			if limitCode == 0 {
				limitCode = result.limitCode
			}
			total += result.Total
			failed += result.Failed
			skipped += result.Skipped
		}
	} else {
		for _, file := range files {
			useEval := evaluatorLane || annotations[file] != ""
			fileTotal, fileFailed, fileSkipped, err := runTestFile(file, sel, format, allowFFI, useEval)
			if err != nil {
				reportTestFileFailure(file, err.Error(), format)
				fileErrors++
			}
			total += fileTotal
			failed += fileFailed
			skipped += fileSkipped
		}
	}
	if total == 0 && fileErrors == 0 && sel.active() {
		fmt.Fprintln(os.Stderr, "no tests matched the filters")
		exit(1)
	}
	// A file that failed to load or run counts as one failed test.
	total += int64(fileErrors)
	failed += int64(fileErrors)
	passed := total - failed - skipped
	if divergences > 0 {
		if format == "teamcity" {
			fmt.Printf("##teamcity[message text='accepted divergences: %d file(s) ran on the evaluator' status='NORMAL']\n", divergences)
		} else {
			fmt.Printf("accepted divergences: %d file(s) ran on the evaluator (see %s)\n", divergences, ledgerFileName)
		}
	}
	if format == "teamcity" {
		fmt.Printf("##teamcity[message text='tests: total=%d failed=%d passed=%d skipped=%d' status='NORMAL']\n", total, failed, passed, skipped)
	} else {
		fmt.Printf("tests: total=%d failed=%d passed=%d skipped=%d\n", total, failed, passed, skipped)
	}
	if limitCode != 0 {
		exit(limitCode)
	}
	if failed > 0 || fileErrors > 0 {
		exit(1)
	}
}

func reportTestFileFailure(file, message, format string) {
	fmt.Fprintf(limits.Stderr(), "%s: %s\n", file, message)
	if format != "teamcity" {
		return
	}
	summary, details, _ := strings.Cut(message, "\n")
	name := teamcityEscape(file)
	out := limits.Stdout()
	fmt.Fprintf(out, "##teamcity[testStarted name='%s' locationHint='file://%s']\n", name, name)
	fmt.Fprintf(out, "##teamcity[testFailed name='%s' message='%s' details='%s']\n", name, teamcityEscape(summary), teamcityEscape(details))
	fmt.Fprintf(out, "##teamcity[testFinished name='%s']\n", name)
}

func teamcityEscape(s string) string {
	return strings.NewReplacer("|", "||", "'", "|'", "[", "|[", "]", "|]", "\n", "|n", "\r", "|r").Replace(s)
}

func parseTestJobs(value string) (int, error) {
	jobs, err := strconv.Atoi(value)
	if err != nil || jobs < 1 {
		return 0, fmt.Errorf("geblang test --jobs expects a positive integer (got %q)", value)
	}
	return jobs, nil
}

func selectTestRuntime(value string, evaluatorLane *bool) error {
	switch value {
	case "vm":
		*evaluatorLane = false
	case "evaluator", "eval":
		*evaluatorLane = true
	default:
		return fmt.Errorf("geblang test --runtime must be one of vm, evaluator (got %q)", value)
	}
	return nil
}

func discoverTestFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	files := []string{}
	err = filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if strings.HasSuffix(entry.Name(), "_test.gb") {
			files = append(files, path)
		}
		return nil
	})
	return files, err
}

// runTestFile runs one file on the VM (default) or the evaluator when useEval is set (whole-run evaluator lane or an accepted per-file divergence).
func runTestFile(path string, sel testSelection, format string, allowFFI []string, useEval bool) (int64, int64, int64, error) {
	prep, err := prepareTestProgram(path, sel, format)
	if err != nil {
		return 0, 0, 0, err
	}
	if prep == nil {
		return 0, 0, 0, nil
	}
	limits.SetSubject(path)
	defer limits.SetSubject("")
	// Patches made outside a @test method must not reach the next file.
	defer runtime.RestoreMethodPatches(runtime.MethodPatchSnapshot{})
	if useEval {
		return runTestFileEvaluator(prep, allowFFI)
	}
	return runTestFileVM(prep, path, allowFFI)
}

// analyzeCrossModule runs the cross-module static checks (unknown members,
// methods, and qualified types) in the compile path, returning the first
// error-severity diagnostic as a Go error. Warnings are ignored (the compile
// path is not --strict). resolver must resolve imports as geblang check does.
func analyzeCrossModule(file string, program *ast.Program, resolver *modules.Resolver) error {
	opts := check.Options{
		Resolver:      resolver,
		CrossModule:   true,
		NativeSymbols: evaluator.CachedNativeModuleSymbols(),
		ModuleCache:   analysisModuleCache,
	}
	if err := importError(file, program, opts); err != nil {
		return err
	}
	for _, d := range check.CrossModuleAnalysis(file, program, opts) {
		if d.Severity == check.SeverityError {
			if err := clashError(file, program, opts); err != nil {
				return err
			}
			return fmt.Errorf("%s:%d:%d: error[%s]: %s", file, d.Line, d.Column, d.Rule, d.Message)
		}
	}
	return nil
}

func parseAndAnalyze(file, source string) (*ast.Program, error) {
	program, err := parseOnly(source)
	if err != nil {
		return nil, err
	}
	if err := foldEmbeds(program, file); err != nil {
		return nil, err
	}
	if err := analyzeCrossModule(file, program, check.NewDefaultResolver(file)); err != nil {
		return nil, err
	}
	return program, nil
}

func parseOnly(source string) (*ast.Program, error) {
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(p.Errors(), "\n"))
	}
	return program, nil
}

// testClasses lists the classes declared in the test file that descend from test.Test; scope resolves parents, including same-module sources.
func testClasses(program *ast.Program, scope *ast.Program, resolver *modules.Resolver) []string {
	index := indexTestProgram(scope)
	ancestry := &testAncestry{resolver: resolver.FollowingFiles(scope), modules: map[string]*testProgramIndex{}}
	classes := []string{}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		class, ok := stmt.(*ast.ClassStatement)
		if ok && class.Extends != nil && ancestry.reachesTest(&index, class.Name.Value, 0) {
			classes = append(classes, class.Name.Value)
		}
	}
	return classes
}

func buildTestRunner(classes []string, sel testSelection, format string) string {
	var b strings.Builder
	b.WriteString("import io;\nimport sys;\nimport test;\n")
	b.WriteString("let __geb_total = 0;\nlet __geb_failed = 0;\nlet __geb_skipped = 0;\n")
	if format == "teamcity" {
		// Helper that escapes a string per the TeamCity service-message
		// spec: | -> ||, ' -> |', [ -> |[, ] -> |], \n -> |n, \r -> |r.
		// IDEs reject unescaped messages, so this must run on every
		// name / message / details value we splice into the output.
		b.WriteString("func __geb_tc_escape(any value): string {\n")
		b.WriteString("    string s = value as string;\n")
		b.WriteString("    string out = \"\";\n")
		b.WriteString("    for (let i = 0; i < s.length(); i = i + 1) {\n")
		b.WriteString("        string c = s.substring(i, i + 1);\n")
		b.WriteString("        if (c == \"|\") { out = out + \"||\"; }\n")
		b.WriteString("        else if (c == \"'\") { out = out + \"|'\"; }\n")
		b.WriteString("        else if (c == \"[\") { out = out + \"|[\"; }\n")
		b.WriteString("        else if (c == \"]\") { out = out + \"|]\"; }\n")
		b.WriteString("        else if (c == \"\\n\") { out = out + \"|n\"; }\n")
		b.WriteString("        else if (c == \"\\r\") { out = out + \"|r\"; }\n")
		b.WriteString("        else { out = out + c; }\n")
		b.WriteString("    }\n")
		b.WriteString("    return out;\n")
		b.WriteString("}\n")
	}
	tagList := geblangStringList(sel.tags)
	methodList := geblangStringList(sel.methods)
	filterList := geblangStringList(sel.filters)
	for i, className := range classes {
		resultName := fmt.Sprintf("__geb_result_%d", i)
		fmt.Fprintf(&b, "let %s = test.run(%s, {\"tags\": %s, \"methods\": %s, \"filter\": %s});\n", resultName, className, tagList, methodList, filterList)
		fmt.Fprintf(&b, "__geb_total = __geb_total + %s[\"total\"];\n", resultName)
		fmt.Fprintf(&b, "__geb_failed = __geb_failed + %s[\"failed\"];\n", resultName)
		fmt.Fprintf(&b, "__geb_skipped = __geb_skipped + (%s[\"skipped\"] ?? 0);\n", resultName)
		switch format {
		case "teamcity":
			classTC := strconvQuote(className)
			fmt.Fprintf(&b, "io.println(\"##teamcity[testSuiteStarted name='\" + __geb_tc_escape(%s) + \"' locationHint='geblang_test://\" + __geb_tc_escape(%s) + \"']\");\n", classTC, classTC)
			fmt.Fprintf(&b, "for (__geb_case in %s[\"tests\"]) {\n", resultName)
			b.WriteString("    string __geb_tc_name = __geb_tc_escape(__geb_case[\"name\"]);\n")
			fmt.Fprintf(&b, "    string __geb_tc_loc = \"geblang_test://\" + __geb_tc_escape(%s) + \"/\" + __geb_tc_name;\n", classTC)
			b.WriteString("    io.println(\"##teamcity[testStarted name='\" + __geb_tc_name + \"' locationHint='\" + __geb_tc_loc + \"' captureStandardOutput='true']\");\n")
			b.WriteString("    if (__geb_case[\"skipped\"] ?? false) {\n")
			b.WriteString("        io.println(\"##teamcity[testIgnored name='\" + __geb_tc_name + \"' message='\" + __geb_tc_escape(__geb_case[\"message\"]) + \"']\");\n")
			b.WriteString("    } else if (!__geb_case[\"passed\"]) {\n")
			b.WriteString("        string __geb_tc_msg = __geb_tc_escape(__geb_case[\"message\"]);\n")
			b.WriteString("        io.println(\"##teamcity[testFailed name='\" + __geb_tc_name + \"' message='\" + __geb_tc_msg + \"']\");\n")
			b.WriteString("    }\n")
			b.WriteString("    io.println(\"##teamcity[testFinished name='\" + __geb_tc_name + \"']\");\n")
			b.WriteString("}\n")
			fmt.Fprintf(&b, "io.println(\"##teamcity[testSuiteFinished name='\" + __geb_tc_escape(%s) + \"']\");\n", classTC)
		case "verbose":
			fmt.Fprintf(&b, "io.println(%q);\n", className)
			fmt.Fprintf(&b, "for (__geb_case in %s[\"tests\"]) {\n", resultName)
			b.WriteString("  if (__geb_case[\"skipped\"] ?? false) {\n")
			b.WriteString("    io.println(\"  SKIP \" + __geb_case[\"name\"] + \": \" + __geb_case[\"message\"]);\n")
			b.WriteString("  } else if (__geb_case[\"passed\"]) {\n")
			b.WriteString("    io.println(\"  PASS \" + __geb_case[\"name\"]);\n")
			b.WriteString("  } else {\n")
			b.WriteString("    io.println(\"  FAIL \" + __geb_case[\"name\"] + \": \" + __geb_case[\"message\"]);\n")
			b.WriteString("  }\n")
			b.WriteString("}\n")
		default:
			fmt.Fprintf(&b, "for (__geb_failure in %s[\"failures\"]) { io.println(\"FAIL %s: \" + __geb_failure); }\n", resultName, className)
		}
	}
	b.WriteString("io.println(\"__GEB_TEST_SUMMARY__ \" + (__geb_total as string) + \" \" + (__geb_failed as string) + \" \" + (__geb_skipped as string));\n")
	return b.String()
}

func strconvQuote(value string) string {
	return fmt.Sprintf("%q", value)
}

func parseTestSummary(output string) (int64, int64, int64, error) {
	for _, line := range strings.Split(output, "\n") {
		if !strings.HasPrefix(line, "__GEB_TEST_SUMMARY__ ") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 4 {
			return 0, 0, 0, fmt.Errorf("invalid test summary")
		}
		var total, failed, skipped int64
		if _, err := fmt.Sscan(parts[1], &total); err != nil {
			return 0, 0, 0, err
		}
		if _, err := fmt.Sscan(parts[2], &failed); err != nil {
			return 0, 0, 0, err
		}
		if _, err := fmt.Sscan(parts[3], &skipped); err != nil {
			return 0, 0, 0, err
		}
		return total, failed, skipped, nil
	}
	return 0, 0, 0, fmt.Errorf("missing test summary")
}

func printTestOutput(output string) {
	for _, line := range strings.SplitAfter(output, "\n") {
		if strings.HasPrefix(strings.TrimSuffix(line, "\n"), "__GEB_TEST_SUMMARY__ ") {
			continue
		}
		fmt.Print(line)
	}
}

// crossModuleAnalyzer returns a closure that runs the cross-module static
// analysis for the given file, prints warnings to stdout, and returns the
// first error-severity diagnostic. It is invoked only on a cache miss, so a
// .gbc hit provably implies a prior clean analysis.
// analysisError tags a cross-module analysis failure so the run path treats
// it as a hard error, not a VM parity gap (the message can contain words like
// "export" that the parity heuristic matches).
type analysisError struct{ msg string }

func (e analysisError) Error() string { return e.msg }

// analysisErrorText positions a diagnostic the way the bytecode compiler positions its own errors.
func analysisErrorText(d check.Diagnostic) string {
	if d.Line <= 0 {
		return d.Message
	}
	return fmt.Sprintf("line %d:%d: %s", d.Line, d.Column, d.Message)
}

// usesProcessModuleCache excludes the interactive and long-lived commands, which must see files created while they run.
func usesProcessModuleCache(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "repl", "lsp", "dap", "install", "init":
		return false
	}
	return true
}

// analysisModuleCache lets every module analyzed in one process share the parses of the modules they import.
var analysisModuleCache = check.NewModuleCache()

func crossModuleAnalyzer(sourcePath string, program *ast.Program, resolver *modules.Resolver, stdout io.Writer, warnPrefix string) func() error {
	return analyzer(sourcePath, nil, program, resolver, stdout, warnPrefix, analysisErrorText)
}

// moduleAnalyzer is crossModuleAnalyzer for an imported module, whose errors name its file; pass source only when program is its fresh parse, so an earlier analysis can stand in.
func moduleAnalyzer(sourcePath string, source []byte, program *ast.Program, resolver *modules.Resolver, stdout io.Writer, warnPrefix string) func() error {
	return analyzer(sourcePath, source, program, resolver, stdout, warnPrefix, func(d check.Diagnostic) string {
		if d.Line <= 0 {
			return fmt.Sprintf("%s: %s", d.File, d.Message)
		}
		return fmt.Sprintf("%s:%d:%d: %s", d.File, d.Line, d.Column, d.Message)
	})
}

func analyzer(sourcePath string, source []byte, program *ast.Program, resolver *modules.Resolver, stdout io.Writer, warnPrefix string, errorText func(check.Diagnostic) string) func() error {
	return func() error {
		opts := check.Options{Resolver: resolver, CrossModule: true, NativeSymbols: evaluator.CachedNativeModuleSymbols(), ModuleCache: analysisModuleCache}
		if err := importError(sourcePath, program, opts); err != nil {
			return err
		}
		var diags []check.Diagnostic
		if source != nil {
			diags = check.ModuleAnalysis(sourcePath, source, program, opts)
		} else {
			diags = check.CrossModuleAnalysis(sourcePath, program, opts)
		}
		var firstError error
		for _, d := range diags {
			if d.Severity == check.SeverityWarning {
				fmt.Fprintf(stdout, "%s%s\n", warnPrefix, d.Message)
				continue
			}
			if firstError == nil {
				firstError = analysisError{msg: errorText(d)}
			}
		}
		if firstError != nil {
			if err := clashError(sourcePath, program, opts); err != nil {
				return err
			}
		}
		return firstError
	}
}

// clashError reports a module name that program's imports take from two files, which explains analysis errors better than they do themselves.
func clashError(file string, program *ast.Program, opts check.Options) error {
	return parseDiagnosticsError(check.ModuleClashes(file, program, opts, true))
}

// importError reports the parse and analysis errors of the imported source modules, since analysing against a broken import yields misleading errors.
func importError(file string, program *ast.Program, opts check.Options) error {
	diags := check.ImportErrors(program, opts, moduleCompiled)
	if len(diags) == 0 {
		return nil
	}
	if err := clashError(file, program, opts); err != nil {
		return err
	}
	return parseDiagnosticsError(diags)
}

func moduleCompiled(path string, modulePaths []string) bool {
	sum, err := modules.FileHash(path)
	if err != nil {
		return false
	}
	cacheDir := bytecodeCacheDir()
	if cacheDir == "" {
		return false
	}
	header, err := bytecode.ReadHeaderBefore(moduleCachePath(cacheDir, canonicalSourcePath(path), sum), cacheTrailerSize())
	return err == nil && header.Compiler == version && header.SourceHash == sum && bcloader.AnalysisDepsFresh(bytecode.Chunk{AnalysisDeps: header.AnalysisDeps}, modulePaths)
}

func parseDiagnosticsError(diags []check.Diagnostic) error {
	if len(diags) == 0 {
		return nil
	}
	lines := make([]string, len(diags))
	for i, d := range diags {
		lines[i] = fmt.Sprintf("%s:%d:%d: %s", d.File, d.Line, d.Column, d.Message)
	}
	return analysisError{msg: strings.Join(lines, "\n")}
}

// moduleCacheTarget names an imported module and its alias search paths, so its cached chunk can later load without parsing.
type moduleCacheTarget struct {
	canonical string
	paths     []string
}

// aliasSourceSet collects the modules consulted for type aliases while a module compiles.
type aliasSourceSet map[[2]string][32]byte

func (s aliasSourceSet) add(canonical, path string, sum [32]byte) {
	s[[2]string{canonical, path}] = sum
}

func (s aliasSourceSet) list() []bytecode.AliasSource {
	out := make([]bytecode.AliasSource, 0, len(s))
	for key, sum := range s {
		out = append(out, bytecode.AliasSource{Module: key[0], Path: key[1], Hash: sum})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// cachedModuleChunk returns a module's cached chunk when it can be used without parsing the source.
func cachedModuleChunk(sourcePath string, source []byte, paths []string) (bytecode.Chunk, bool) {
	if bytecode.AssertionsDisabled {
		return bytecode.Chunk{}, false
	}
	cacheDir := bytecodeCacheDir()
	if cacheDir == "" {
		return bytecode.Chunk{}, false
	}
	sum := bytecode.SourceHash(source)
	canonical := canonicalSourcePath(sourcePath)
	data, ok := readCacheEntry(moduleCachePath(cacheDir, canonical, sum), canonical)
	if !ok {
		return bytecode.Chunk{}, false
	}
	chunk, err := bytecode.Decode(data)
	if err != nil || !chunk.ClassAliasesResolved || chunk.Compiler != version || chunk.SourceHash != sum || !bytecode.EmbedsFresh(chunk, sourcePath) || !bcloader.AnalysisDepsFresh(chunk, paths) || !bcloader.AliasSourcesFresh(chunk, paths) {
		return bytecode.Chunk{}, false
	}
	return chunk, true
}

// compileModuleChunk compiles an imported module with its aliases resolved and fingerprinted, so its cache entry loads without parsing.
func compileModuleChunk(program *ast.Program, source []byte, resolver *modules.Resolver, module moduleCacheTarget) (bytecode.Chunk, error) {
	sources := aliasSourceSet{}
	chunk, err := bytecode.CompileWithOptions(program, source, version, bytecode.CompileOptions{NativeSymbols: evaluator.CachedNativeModuleSymbols(), TypeAliasLookup: check.TypeAliasLookupRecording(program, resolver, sources.add), ClassRelations: check.ClassRelations(program, resolver, analysisModuleCache)})
	if err != nil {
		return bytecode.Chunk{}, err
	}
	bytecode.ResolveClassTypeAliases(&chunk, bcloader.SourceTypeAliasLookupRecording(program, module.canonical, module.paths, sources.add))
	chunk.ClassAliasesResolved = true
	chunk.ExportedTypeAliases = typealias.ExportedFromProgram(program, module.canonical)
	chunk.AliasSources = sources.list()
	return chunk, nil
}

func loadOrCompileBytecode(sourcePath string, source []byte, astProgram *ast.Program, analyze func() error, resolver *modules.Resolver, module *moduleCacheTarget) (bytecode.Chunk, error) {
	cacheDir := bytecodeCacheDir()
	sum := bytecode.SourceHash(source)
	canonical := canonicalSourcePath(sourcePath)
	cachePath := entryCachePath(cacheDir, canonical, sum)
	if module != nil {
		cachePath = moduleCachePath(cacheDir, canonical, sum)
	}
	useCache := cacheDir != "" && !bytecode.AssertionsDisabled
	// --no-assert mutates the compiled chunk in a way the cache key
	// doesn't capture; skip the cache on both read and write so the
	// next normal run doesn't pick up an asserts-elided chunk.
	if useCache {
		if data, ok := readCacheEntry(cachePath, canonical); ok {
			chunk, err := bytecode.Decode(data)
			if err == nil && chunk.Compiler == version && chunk.SourceHash == sum && bytecode.EmbedsFresh(chunk, sourcePath) && bcloader.AnalysisDepsFresh(chunk, resolver.ModulePaths) && bytecode.TypeAliasDepsFresh(chunk, check.CachedTypeAliasLookup(astProgram, resolver, bcloader.ChosenFiles(chunk.AnalysisDeps))) && bytecode.HiddenAliasesFresh(chunk, astProgram) && (!chunk.ClassAliasesResolved || (module != nil && bcloader.AliasSourcesFresh(chunk, module.paths))) {
				return chunk, nil
			}
		}
	}
	// A cached chunk must reflect a clean analysis against the dependencies it records.
	var deps []bytecode.AnalysisDep
	if analyze != nil {
		if err := analyze(); err != nil {
			return bytecode.Chunk{}, err
		}
	}
	if analyze != nil && !bytecode.AssertionsDisabled {
		for _, d := range check.AnalysisDependencies(astProgram, resolver, analysisModuleCache) {
			deps = append(deps, bytecode.AnalysisDep{Module: d.Module, Dirs: d.Dirs, Path: d.Path, Hash: d.Hash})
		}
	}
	var chunk bytecode.Chunk
	var err error
	if module != nil {
		chunk, err = compileModuleChunk(astProgram, source, resolver, *module)
		err = bytecode.InFile(sourcePath, err)
	} else {
		chunk, err = bytecode.CompileWithOptions(astProgram, source, version, bytecode.CompileOptions{NativeSymbols: evaluator.CachedNativeModuleSymbols(), TypeAliasLookup: check.TypeAliasLookup(astProgram, resolver, nil), ClassRelations: check.ClassRelations(astProgram, resolver, analysisModuleCache)})
	}
	if err != nil {
		return bytecode.Chunk{}, err
	}
	if !useCache {
		return chunk, nil
	}
	chunk.AnalysisDeps = deps
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		return bytecode.Chunk{}, err
	}
	writeCacheEntry(cachePath, canonical, encoded)
	return chunk, nil
}

const cacheDirName = ".geblang-cache"

// A file run as the program and the same file imported as a module compile differently, so they never share a cache entry.
func entryCachePath(dir, sourcePath string, sourceHash [32]byte) string {
	return bytecode.CachePathForHash(dir, sourcePath, sourceHash, version+"\x00entry")
}

func moduleCachePath(dir, sourcePath string, sourceHash [32]byte) string {
	return bytecode.CachePathForHash(dir, sourcePath, sourceHash, version+"\x00module")
}

// bundleCacheRoot keeps a built binary's cache inside its extraction dir, so it never writes to the working directory.
var bundleCacheRoot string

// bundleSourceRoot is a built binary's module root, which a dotted entry's own directory is not.
var bundleSourceRoot string

func scriptDir(sourcePath string) string {
	if bundleSourceRoot != "" {
		return bundleSourceRoot
	}
	return filepath.Dir(sourcePath)
}

// bytecodeCacheRoot is "" when no cache directory private to this user is available.
func bytecodeCacheRoot() string {
	if bundleCacheRoot != "" {
		return bundleCacheRoot
	}
	return diskCacheRoot()
}

// bytecodeCacheLocation is the cache root for reporting and cleaning; unlike bytecodeCacheRoot it is not created.
func bytecodeCacheLocation() string {
	if bundleCacheRoot != "" {
		return bundleCacheRoot
	}
	return diskCacheRootPath()
}

func bytecodeCacheDir() string {
	// Chunks compiled under a policy differ from ordinary ones.
	if native.ActiveRestriction() != nil {
		return ""
	}
	root := bytecodeCacheRoot()
	if root == "" {
		return ""
	}
	return bytecodeCacheDirIn(root)
}

// bytecodeCacheDirIn is per binary, so a rebuilt compiler never serves another build's chunks under the same chunk version.
func bytecodeCacheDirIn(root string) string {
	dir := version
	if id := buildIdentity(); id != "" {
		dir += "-" + id
	}
	return filepath.Join(root, dir)
}

// startGoProfile starts --go-profile, or exits when its file cannot be written.
func startGoProfile(path string) {
	if err := profiling.StartGo(path); err != nil {
		fmt.Fprintf(os.Stderr, "geblang: --go-profile: %v\n", err)
		profiling.Exit(2)
	}
}

// pprofListener binds only a concrete interface, since the profile endpoints expose heap and command-line data.
func pprofListener(addr string) (net.Listener, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return nil, fmt.Errorf("invalid port in GEBLANG_PPROF=%s", addr)
	}
	if idehost.Check(host) != nil {
		return nil, fmt.Errorf("GEBLANG_PPROF=%s listens on every interface; use a concrete address such as localhost:6060", addr)
	}
	return idehost.Listen(host, port)
}
