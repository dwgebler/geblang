package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	gosignal "os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/embedfold"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/sigexit"
)

type serveFlags struct {
	host          string
	port          int
	portSet       bool
	httpsPort     int
	httpsSet      bool
	noHTTP        bool
	tlsCert       string
	tlsKey        string
	selfSigned    bool
	autocert      []string
	autocertCache string
	autocertEmail string
	redirect      bool
	dev           bool
}

type serveInvocation struct {
	flags      serveFlags
	entry      string
	scriptArgs []string
	mode       executionMode
	traceExec  bool
	allowFFI   []string
}

type serveUsageError struct{ msg string }

func (e serveUsageError) Error() string { return "geblang serve: " + e.msg }

func usageErr(format string, args ...any) error {
	return serveUsageError{fmt.Sprintf(format, args...)}
}

var serveValueFlags = map[string]bool{
	"--host": true, "--port": true, "--https-port": true, "--tls-cert": true, "--tls-key": true,
	"--autocert": true, "--autocert-cache": true, "--autocert-email": true,
}

var serveBoolFlags = map[string]bool{
	"--no-http": true, "--self-signed": true, "--redirect-https": true, "--dev": true,
}

// parseServeArgs reads `geblang serve` arguments; a built binary passes bundled=true and has no entry or runtime flags.
func parseServeArgs(args []string, bundled bool) (serveInvocation, error) {
	inv := serveInvocation{mode: executionAuto, flags: serveFlags{host: "127.0.0.1", port: 8080}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			inv.scriptArgs = append([]string{}, args[i+1:]...)
			break
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if !strings.HasPrefix(arg, "-") {
			if bundled {
				return inv, usageErr("unexpected argument %q (pass script arguments after --)", arg)
			}
			if inv.entry != "" {
				return inv, usageErr("unexpected argument %q (pass script arguments after --)", arg)
			}
			inv.entry = arg
			continue
		}
		if serveValueFlags[name] {
			if !hasValue {
				if i+1 >= len(args) {
					return inv, usageErr("%s requires a value", name)
				}
				i++
				value = args[i]
			}
			if err := inv.flags.set(name, value); err != nil {
				return inv, err
			}
			continue
		}
		if serveBoolFlags[name] {
			if hasValue {
				return inv, usageErr("%s does not take a value", name)
			}
			if name == "--dev" && bundled {
				return inv, usageErr("--dev is not available in a built binary")
			}
			inv.flags.setBool(name)
			continue
		}
		if bundled {
			return inv, usageErr("unknown flag %s", arg)
		}
		if limitFlag(name) != "" {
			return inv, usageErr("%s is not available: geblang serve does not support limits", name)
		}
		if name == "--restrict" || name == "--grant" {
			return inv, usageErr("%s is not available: geblang serve does not support restricted mode", name)
		}
		switch arg {
		case "--disable-vm":
			inv.mode = executionEvaluatorOnly
		case "--vm-strict", "--vm":
			inv.mode = executionVMStrict
		case "--trace-exec":
			inv.traceExec = true
		case "--no-assert":
			bytecode.AssertionsDisabled = true
		case "--allow-process-control":
			native.SetProcessControlEnabled(true)
		case "--allow-onnx":
			native.SetOnnxEnabled(true)
		case "--allow-browser":
			native.SetBrowserEnabled(true)
		case "--allow-ffi":
			if i+1 >= len(args) {
				return inv, usageErr("--allow-ffi requires a path or glob")
			}
			i++
			inv.allowFFI = append(inv.allowFFI, args[i])
		default:
			return inv, usageErr("unknown flag %s", arg)
		}
	}
	if !bundled && inv.entry == "" {
		return inv, usageErr("missing entry file or folder (usage: geblang serve [flags] <app.gb|dir> [-- args...])")
	}
	return inv, inv.flags.validate()
}

func (f *serveFlags) set(name, value string) error {
	port := func() (int, error) {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 65535 {
			return 0, usageErr("%s must be a port number from 0 to 65535, got %q", name, value)
		}
		return n, nil
	}
	switch name {
	case "--host":
		f.host = value
	case "--port":
		n, err := port()
		if err != nil {
			return err
		}
		f.port, f.portSet = n, true
	case "--https-port":
		n, err := port()
		if err != nil {
			return err
		}
		f.httpsPort, f.httpsSet = n, true
	case "--tls-cert":
		f.tlsCert = value
	case "--tls-key":
		f.tlsKey = value
	case "--autocert":
		f.autocert = append(f.autocert, value)
	case "--autocert-cache":
		f.autocertCache = value
	case "--autocert-email":
		f.autocertEmail = value
	}
	return nil
}

func (f *serveFlags) setBool(name string) {
	switch name {
	case "--no-http":
		f.noHTTP = true
	case "--self-signed":
		f.selfSigned = true
	case "--redirect-https":
		f.redirect = true
	case "--dev":
		f.dev = true
	}
}

func (f serveFlags) validate() error {
	sources := 0
	if f.tlsCert != "" || f.tlsKey != "" {
		if f.tlsCert == "" || f.tlsKey == "" {
			return usageErr("--tls-cert and --tls-key must be given together")
		}
		sources++
	}
	if f.selfSigned {
		sources++
	}
	if len(f.autocert) > 0 {
		sources++
	}
	if (f.autocertCache != "" || f.autocertEmail != "") && len(f.autocert) == 0 {
		return usageErr("--autocert-cache and --autocert-email need --autocert")
	}
	if sources > 1 {
		return usageErr("give only one of --tls-cert/--tls-key, --self-signed and --autocert")
	}
	if sources == 1 && !f.httpsSet {
		return usageErr("a certificate flag needs --https-port")
	}
	if f.httpsSet && sources == 0 {
		return usageErr("--https-port needs --tls-cert/--tls-key, --self-signed or --autocert")
	}
	if f.redirect && !f.httpsSet {
		return usageErr("--redirect-https needs --https-port")
	}
	if f.noHTTP {
		if !f.httpsSet {
			return usageErr("--no-http needs --https-port")
		}
		if f.portSet || f.redirect {
			return usageErr("--no-http cannot be combined with --port or --redirect-https")
		}
	}
	if f.httpsSet && !f.noHTTP && f.port != 0 && f.port == f.httpsPort {
		return usageErr("--https-port must differ from --port")
	}
	if len(f.autocert) > 0 && isLoopbackHost(f.host) {
		return usageErr("--autocert needs a public --host (the certificate authority cannot reach %s)", f.host)
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (f serveFlags) configJSON(root string) (string, error) {
	cfg := map[string]any{"redirect": f.redirect, "options": map[string]any{}}
	if root != "" {
		cfg["root"] = root
	}
	if f.dev {
		cfg["options"] = map[string]any{"debug": true}
	}
	if !f.noHTTP {
		cfg["httpAddr"] = net.JoinHostPort(f.host, strconv.Itoa(f.port))
	}
	if f.httpsSet {
		cfg["httpsAddr"] = net.JoinHostPort(f.host, strconv.Itoa(f.httpsPort))
		tls := map[string]any{}
		switch {
		case f.tlsCert != "":
			tls["certFile"] = f.tlsCert
			tls["keyFile"] = f.tlsKey
		case f.selfSigned:
			tls["selfSigned"] = true
		default:
			tls["autoCert"] = f.autocert
			if f.autocertCache != "" {
				tls["autoCertCacheDir"] = f.autocertCache
			}
			if f.autocertEmail != "" {
				tls["autoCertEmail"] = f.autocertEmail
			}
		}
		cfg["tls"] = tls
	}
	out, err := json.Marshal(cfg)
	return string(out), err
}

type serveExports struct {
	serverOptions bool
	shutdown      bool
}

var serveModuleNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// serveEntryExports checks the serve-mode entry contract and reports which optional hooks it exports.
func serveEntryExports(entry string, program *ast.Program) (serveExports, error) {
	var out serveExports
	exported := map[string]bool{}
	for _, st := range program.Statements {
		export, ok := st.(*ast.ExportStatement)
		if !ok {
			continue
		}
		switch decl := export.Statement.(type) {
		case *ast.FunctionStatement:
			if decl.Name != nil {
				exported[decl.Name.Value] = true
			}
		case *ast.DeclarationStatement:
			if decl.Name != nil {
				exported[decl.Name.Value] = true
			}
		}
	}
	if !exported["handle"] {
		return out, usageErr("%s does not export handle (add `export func handle(http.Request req): http.Response`)", entry)
	}
	if exported["main"] {
		return out, usageErr("%s exports both handle and main; a serve-mode entry exports handle only", entry)
	}
	out.serverOptions = exported["serverOptions"]
	out.shutdown = exported["shutdown"]
	return out, nil
}

func serveModuleName(entry string) (string, error) {
	name := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	if !serveModuleNamePattern.MatchString(name) {
		return "", usageErr("entry file name %q must be a valid module name (letters, digits, underscore)", filepath.Base(entry))
	}
	if native.IsNativeModule(name) {
		return "", usageErr("entry file %s shares its name with the %s module; rename it", filepath.Base(entry), name)
	}
	resolved, err := modules.NewImportResolver(entry, []string{filepath.Dir(entry)}).Resolve(name)
	if err != nil {
		return "", usageErr("cannot load %s: %v", entry, err)
	}
	if !sameFile(resolved, entry) {
		return "", usageErr("entry file %s shares its name with %s; rename it", filepath.Base(entry), resolved)
	}
	return name, nil
}

func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

const serveDriverTemplate = `import async as __geb_async;
import http;
import io;
import json;
import servenative;
import sys;
@@IMPORTS@@

dict<string, any> __geb_cfg = json.parse(servenative.config() as string) as dict<string, any>;
@@BODY@@
func __geb_options(): dict<string, any> {
    dict<string, any> opts = {};
    @@OPTIONS@@
    if (opts.contains("tls")) {
        throw ValueError("serverOptions() cannot set tls; use --https-port with --tls-cert/--tls-key, --self-signed or --autocert");
    }
    dict<string, any> overrides = __geb_cfg["options"] as dict<string, any>;
    for (key in overrides.keys()) {
        opts[key as string] = overrides[key as string];
    }
    return opts;
}

func __geb_tls(dict<string, any> spec): dict<string, any> {
    if (spec.contains("certFile")) {
        return {"cert": io.readText(spec["certFile"] as string), "key": io.readText(spec["keyFile"] as string)};
    }
    return spec;
}

func __geb_port(string addr): string {
    return addr.substring(addr.lastIndexOf(":") + 1);
}

func __geb_redirector(string httpsPort): callable {
    return func(dict<string, any> req): dict<string, any> {
        string host = (req["host"] ?? "") as string;
        if (host.startsWith("[")) {
            host = host.substring(0, host.indexOf("]") + 1);
        } else if (host.contains(":")) {
            host = host.substring(0, host.indexOf(":"));
        }
        if (!host.matchesRegex("^([A-Za-z0-9-]+(\\.[A-Za-z0-9-]+)*\\.?|\\[[0-9A-Fa-f:.]+\\])$")) {
            return {"status": 400, "headers": {"Content-Type": "text/plain; charset=utf-8"}, "body": "Bad Request"};
        }
        string target = "https://" + host;
        if (httpsPort != "443") {
            target = target + ":" + httpsPort;
        }
        target = target + ((req["rawPath"] ?? "/") as string);
        string query = (req["query"] ?? "") as string;
        if (!query.isEmpty()) {
            target = target + "?" + query;
        }
        return {"status": 308, "headers": {"Location": target, "Cache-Control": "no-store"}, "body": ""};
    };
}

dict<string, any> __geb_opts = __geb_options();
list<http.ServerHandle> __geb_servers = [];
string __geb_httpsPort = "";
if (__geb_cfg["httpsAddr"] != null) {
    dict<string, any> tlsOpts = __geb_opts.copy();
    tlsOpts["tls"] = __geb_tls(__geb_cfg["tls"] as dict<string, any>);
    http.ServerHandle secure = http.listen(__geb_cfg["httpsAddr"] as string, @@HANDLER@@, tlsOpts);
    __geb_servers.push(secure);
    __geb_httpsPort = __geb_port(http.serverAddr(secure));
    io.stderrPrintln("geblang serve: listening on https://" + http.serverAddr(secure));
}
if (__geb_cfg["httpAddr"] != null) {
    callable plainHandler = @@HANDLER@@;
    if (__geb_cfg["redirect"] == true) {
        plainHandler = __geb_redirector(__geb_httpsPort);
    }
    http.ServerHandle plain = http.listen(__geb_cfg["httpAddr"] as string, plainHandler, __geb_opts);
    __geb_servers.push(plain);
    io.stderrPrintln("geblang serve: listening on http://" + http.serverAddr(plain));
}
servenative.awaitStop();
if (servenative.stopServers(__geb_servers, 5000)) {
    io.stderrPrintln("geblang serve: requests still running after 5s were cut off");
}
servenative.awaitHandlers(__geb_servers);
@@SHUTDOWN@@
`

func serveDriverSource(moduleName string, exports serveExports) []byte {
	return serveDriver("import "+moduleName+" as __geb_app;", "", "__geb_app.handle", exports)
}

// serveDriver fills the driver template; an app module, when present, is imported as __geb_app.
func serveDriver(imports, body, handler string, exports serveExports) []byte {
	options := ""
	if exports.serverOptions {
		options = `dict<string, any> declared = __geb_async.call(__geb_app.serverOptions) as dict<string, any>;
    for (key in declared.keys()) {
        opts[key as string] = declared[key as string];
    }`
	}
	shutdown := ""
	if exports.shutdown {
		shutdown = `try {
    __geb_async.call(__geb_app.shutdown);
} catch (Error e) {
    io.stderrPrintln("geblang serve: shutdown() failed: " + e.message);
    sys.exit(1);
}`
	}
	return []byte(strings.NewReplacer(
		"@@IMPORTS@@", imports,
		"@@BODY@@", body,
		"@@OPTIONS@@", options,
		"@@HANDLER@@", handler,
		"@@SHUTDOWN@@", shutdown,
	).Replace(serveDriverTemplate))
}

// prepareServeDriver validates the entry and returns the driver's virtual path, source and parsed program.
func prepareServeDriver(entry string) (string, []byte, *ast.Program, error) {
	abs, err := filepath.Abs(entry)
	if err != nil {
		return "", nil, nil, err
	}
	source, err := os.ReadFile(abs)
	if err != nil {
		return "", nil, nil, usageErr("read %s: %v", entry, err)
	}
	entryProgram, err := parseOnly(string(source))
	if err != nil {
		return "", nil, nil, fmt.Errorf("%s: %w", entry, err)
	}
	exports, err := serveEntryExports(entry, entryProgram)
	if err != nil {
		return "", nil, nil, err
	}
	name, err := serveModuleName(abs)
	if err != nil {
		return "", nil, nil, err
	}
	driverPath := filepath.Join(filepath.Dir(abs), "__geblang_serve__.gb")
	driver := serveDriverSource(name, exports)
	program, err := parseAndAnalyze(driverPath, string(driver))
	if err != nil {
		return "", nil, nil, err
	}
	return driverPath, driver, program, nil
}

func runServeCommand(args []string, stdout, stderr io.Writer) int {
	inv, err := parseServeArgs(args, false)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if err := refuseRestriction("geblang serve", inv.entry); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	root, err := serveDocRootPath(inv.entry)
	if err != nil {
		return reportServeError(stderr, err)
	}
	cfg, err := inv.flags.configJSON(root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	native.SetServeConfig(cfg)
	servePermissionEntry = root
	if root == "" {
		if servePermissionEntry, err = filepath.Abs(inv.entry); err != nil {
			return reportServeError(stderr, err)
		}
	}
	stopOnSignals()
	if inv.flags.dev {
		return runServeDev(inv, root, stdout, stderr)
	}
	driverPath, source, program, err := prepareServe(inv.entry, root)
	if err != nil {
		return reportServeError(stderr, err)
	}
	code, err := runScript(driverPath, inv.scriptArgs, source, program, inv.mode, inv.allowFFI, stdout, traceWriter(inv.traceExec, stderr))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return code
}

func reportServeError(stderr io.Writer, err error) int {
	fmt.Fprintln(stderr, err)
	var usage serveUsageError
	if errors.As(err, &usage) {
		return 2
	}
	return 1
}

var serveStopping atomic.Bool

// servePermissionEntry stands in for the generated driver, which has no file of its own, in the manifest trust check.
var servePermissionEntry string

func stopOnSignals() {
	ch := make(chan os.Signal, 2)
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		gosignal.Notify(ch, sig)
		sigexit.Claim(sig)
	}
	go func() {
		for range ch {
			serveStopping.Store(true)
			native.RequestServeStop("signal")
		}
	}()
}

const serveDevPoll = 300 * time.Millisecond

// serveDocRootPath returns the resolved folder when entry is a document root, or "" for an entry file.
func serveDocRootPath(entry string) (string, error) {
	info, err := os.Stat(entry)
	if err != nil || !info.IsDir() {
		return "", nil
	}
	real, err := native.RealPath(entry)
	if err != nil {
		return "", err
	}
	return filepath.Abs(real)
}

func prepareServe(entry, docRoot string) (string, []byte, *ast.Program, error) {
	if docRoot != "" {
		return prepareDocRootDriver(docRoot)
	}
	return prepareServeDriver(entry)
}

func runServeDev(inv serveInvocation, docRoot string, stdout, stderr io.Writer) int {
	root := filepath.Dir(inv.entry)
	if docRoot != "" {
		root = docRoot
	}
	watch := newDevSnapshot(root)
	snapshot := watch.take()
	changed := make(chan struct{}, 1)
	go func() {
		for {
			time.Sleep(serveDevPoll)
			next := watch.take()
			if next == snapshot {
				continue
			}
			snapshot = next
			forgetSourceMemos()
			if err := parseSources(root); err != nil {
				fmt.Fprintf(stderr, "geblang serve: not reloading: %v\n", err)
				continue
			}
			if _, _, _, err := prepareServe(inv.entry, docRoot); err != nil {
				fmt.Fprintf(stderr, "geblang serve: not reloading: %v\n", err)
				continue
			}
			native.RequestServeStop("reload")
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()
	for {
		code, err := runServeOnce(inv, docRoot, stdout, stderr)
		if serveStopping.Load() {
			return code
		}
		select {
		case <-changed:
		default:
			if err != nil {
				fmt.Fprintln(stderr, err)
			}
			fmt.Fprintln(stderr, "geblang serve: waiting for a change")
			if !awaitChange(changed) {
				return code
			}
		}
		drainServeStop()
		forgetSourceMemos()
		fmt.Fprintln(stderr, "geblang serve: reloading")
	}
}

// forgetSourceMemos drops answers memoised from sources that may have changed since.
func forgetSourceMemos() {
	modules.ResetProcessCache()
	analysisModuleCache.ResetAnalysisMemo()
}

func awaitChange(changed <-chan struct{}) bool {
	for !serveStopping.Load() {
		select {
		case <-changed:
			return true
		case <-time.After(serveDevPoll):
		}
	}
	return false
}

func runServeOnce(inv serveInvocation, docRoot string, stdout, stderr io.Writer) (int, error) {
	driverPath, source, program, err := prepareServe(inv.entry, docRoot)
	if err != nil {
		return 1, err
	}
	return runScript(driverPath, inv.scriptArgs, source, program, inv.mode, inv.allowFFI, stdout, traceWriter(inv.traceExec, stderr))
}

func drainServeStop() {
	native.RequestServeStop("")
	native.AwaitServeStop()
}

// parseSources rejects a reload while any app source has a syntax or embed error, since imported modules load only when first used.
func parseSources(root string) error {
	var failure error
	walkSources(root, func(path string, _ os.FileInfo) {
		if failure != nil {
			return
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return
		}
		program, err := parseOnly(string(source))
		if err != nil {
			failure = fmt.Errorf("%s: %w", path, err)
			return
		}
		if _, diags := embedfold.Fold(program, path, embedfold.Validate); len(diags) > 0 {
			failure = fmt.Errorf("%s:%d:%d: %s", path, diags[0].Line, diags[0].Column, diags[0].Message)
		}
	})
	return failure
}

func walkSources(root string, visit func(path string, info os.FileInfo)) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".gb" {
			return nil
		}
		if info, err := d.Info(); err == nil {
			visit(path, info)
		}
		return nil
	})
}

// devSnapshot fingerprints the .gb files under root and the files they embed, so --dev notices edits, additions and removals.
type devSnapshot struct {
	root   string
	embeds map[string]embedScan
}

type embedScan struct {
	stamp    string
	files    []string
	complete bool
}

func newDevSnapshot(root string) *devSnapshot {
	return &devSnapshot{root: root, embeds: map[string]embedScan{}}
}

func (d *devSnapshot) take() string {
	var entries []string
	seen := map[string]embedScan{}
	walkSources(d.root, func(path string, info os.FileInfo) {
		stamp := fileStamp(info)
		entries = append(entries, path+"|"+stamp)
		scan, ok := d.embeds[path]
		// An incomplete scan is retried each poll so a newly created embed target is noticed.
		if !ok || scan.stamp != stamp || !scan.complete {
			files, complete := embeddedFiles(path)
			scan = embedScan{stamp: stamp, files: files, complete: complete}
		}
		seen[path] = scan
		for _, file := range scan.files {
			if info, err := os.Stat(file); err == nil {
				entries = append(entries, file+"|"+fileStamp(info))
			}
		}
	})
	d.embeds = seen
	sort.Strings(entries)
	return strings.Join(entries, "\n")
}

func fileStamp(info os.FileInfo) string {
	return fmt.Sprintf("%d|%d", info.Size(), info.ModTime().UnixNano())
}

// embeddedFiles lists the files path embeds; complete is false when a parse or embed error may hide some.
func embeddedFiles(path string) ([]string, bool) {
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	program, err := parseOnly(string(source))
	if err != nil {
		return nil, false
	}
	records, diags := embedfold.Fold(program, path, embedfold.Validate)
	files := make([]string, 0, len(records))
	for _, record := range records {
		files = append(files, record.Abs)
	}
	return files, len(diags) == 0
}

// runBundledServe runs the generated driver against a built binary's extracted sources.
func runBundledServe(entry string, args []string, srcDir string, allowFFI []string) int {
	bundleSourceRoot = srcDir
	entryPath := filepath.Join(srcDir, filepath.FromSlash(strings.ReplaceAll(entry, ".", "/"))+".gb")
	source, err := os.ReadFile(entryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "geblang: read %s: %v\n", entryPath, err)
		return 1
	}
	entryProgram, err := parseOnly(string(source))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	exports, err := serveEntryExports(entry, entryProgram)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	driverPath := filepath.Join(srcDir, "__geblang_serve__.gb")
	driver := serveDriverSource(entry, exports)
	program, err := parseAndAnalyze(driverPath, string(driver))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	code, err := runScript(driverPath, args, driver, program, executionAuto, allowFFI, os.Stdout, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return code
}
