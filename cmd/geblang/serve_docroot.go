package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/privdir"
)

const (
	docRootEntryModule = "__geblang_serve__"
	docRootBundleDir   = "docroot"
)

type docPage struct {
	route  string
	module string
}

type docRoot struct {
	pages     []docPage
	indexes   []docPage
	serve     *serveExports
	notFound  *docPage
	errorPage *docPage
}

var docRootSpecial = map[string]bool{"_serve.gb": true, "_404.gb": true, "_error.gb": true}

// docRootSources lists the .gb files under root as slash paths, skipping dot folders.
func docRootSources(root string) []string {
	var rels []string
	walkSources(root, func(path string, _ os.FileInfo) {
		if rel, err := filepath.Rel(root, path); err == nil {
			rels = append(rels, filepath.ToSlash(rel))
		}
	})
	sort.Strings(rels)
	return rels
}

// scanDocRoot validates the pages under root and returns their routes; every problem is reported at once.
func scanDocRoot(root string, rels []string) (*docRoot, error) {
	out := &docRoot{}
	var problems []string
	resolver := modules.NewImportResolver(root, []string{root})
	seen := map[string]string{}
	for _, rel := range rels {
		segments := strings.Split(strings.TrimSuffix(rel, ".gb"), "/")
		private, hidden := false, false
		for _, s := range segments {
			hidden = hidden || strings.HasPrefix(s, ".")
			private = private || strings.HasPrefix(s, "_")
		}
		if hidden || (private && !docRootSpecial[rel]) {
			continue
		}
		module := strings.Join(segments, ".")
		if problem := docModuleProblem(root, rel, segments, module, resolver); problem != "" {
			problems = append(problems, problem)
			continue
		}
		if other, dup := seen[strings.ToLower(module)]; dup {
			problems = append(problems, fmt.Sprintf("%s and %s map to the same module name", other, rel))
			continue
		}
		seen[strings.ToLower(module)] = rel
		file := filepath.Join(root, filepath.FromSlash(rel))
		program, err := docProgram(file, resolver)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", rel, err))
			continue
		}
		exported := exportedNames(program)
		has := func(name string) bool { return exported[name] }
		if has("main") {
			problems = append(problems, rel+" exports main; a page exports handle only")
			continue
		}
		if rel == "_serve.gb" {
			if has("handle") {
				problems = append(problems, "_serve.gb exports handle; it may export only serverOptions and shutdown")
				continue
			}
			out.serve = &serveExports{serverOptions: has("serverOptions"), shutdown: has("shutdown")}
			continue
		}
		if !has("handle") {
			problems = append(problems, rel+" does not export handle (add `export func handle(http.Request req): http.Response`)")
			continue
		}
		page := docPage{module: module}
		switch {
		case rel == "_404.gb":
			out.notFound = &page
		case rel == "_error.gb":
			out.errorPage = &page
		case segments[len(segments)-1] == "index":
			page.route = "/" + strings.Join(segments[:len(segments)-1], "/")
			if page.route != "/" {
				page.route += "/"
			}
			out.indexes = append(out.indexes, page)
		default:
			page.route = "/" + strings.Join(segments, "/")
			out.pages = append(out.pages, page)
		}
	}
	if len(problems) > 0 {
		return nil, usageErr("%s", strings.Join(problems, "\n"))
	}
	return out, nil
}

func docModuleProblem(root, rel string, segments []string, module string, resolver *modules.Resolver) string {
	for _, s := range segments {
		if !serveModuleNamePattern.MatchString(s) {
			return rel + " cannot form a module name; use letters, digits and underscores"
		}
	}
	if native.IsNativeModule(module) {
		return fmt.Sprintf("%s shares its name with the %s module; rename it", rel, module)
	}
	resolved, err := resolver.Resolve(module)
	if err != nil || !sameFile(resolved, filepath.Join(root, filepath.FromSlash(rel))) {
		return fmt.Sprintf("%s shares its module name %s with another module; rename it", rel, module)
	}
	return ""
}

func docProgram(file string, resolver *modules.Resolver) (*ast.Program, error) {
	source, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	program, err := parseOnly(string(source))
	if err != nil {
		return nil, err
	}
	if err := foldEmbeds(program, file); err != nil {
		return nil, err
	}
	if err := analyzeCrossModule(file, program, resolver.Nested(file)); err != nil {
		return nil, err
	}
	return program, nil
}

func exportedNames(program *ast.Program) map[string]bool {
	out := map[string]bool{}
	for _, st := range program.Statements {
		export, ok := st.(*ast.ExportStatement)
		if !ok {
			continue
		}
		switch decl := export.Statement.(type) {
		case *ast.FunctionStatement:
			if decl.Name != nil {
				out[decl.Name.Value] = true
			}
		case *ast.DeclarationStatement:
			if decl.Name != nil {
				out[decl.Name.Value] = true
			}
		}
	}
	return out
}

const docRootDriverBody = `@@HANDLERS@@
servenative.routes([@@ROUTES@@], [@@HANDLES@@]);

func __geb_text(int status, string body): dict<string, any> {
    return {"status": status, "headers": {"Content-Type": "text/plain; charset=utf-8"}, "body": body};
}

func __geb_arg(bool wantsRequest, http.Request req): any {
    return wantsRequest ? req : req.toDict();
}

func __geb_notFound(http.Request req): any {
    @@NOTFOUND@@
}

func __geb_run(callable page, bool wantsRequest, http.Request req): any {
    @@RUN@@
}

func __geb_page(int n, bool wantsRequest, http.Request req): any {
@@PAGECALLS@@
    return __geb_notFound(req);
}

func __geb_dispatch(http.Request req): any {
    dict<string, any> found = servenative.route(req.path, req.query) as dict<string, any>;
    string kind = found["kind"] as string;
    if (kind == "file") {
        return __geb_wh.serveFile(found["file"] as string);
    }
    if (kind == "redirect") {
        return {"status": 308, "headers": {"Location": found["location"] as string}, "body": ""};
    }
    if (kind == "notFound") {
        return __geb_notFound(req);
    }
    req.routePath = found["route"] as string;
    req.pathInfo = found["pathInfo"] as string;
    return __geb_page(found["page"] as int, found["request"] as bool, req);
}
`

// specialHandler calls a special page's handle with the argument shape it declares, checked once at startup.
func specialHandler(alias string) (string, string) {
	w := "__geb_w" + alias
	decl := fmt.Sprintf("bool %s = servenative.wantsRequest(%s.handle);", w, alias)
	call := fmt.Sprintf("callable handler = %s.handle;\n        return await handler(__geb_arg(%s, req));", alias, w)
	return decl, call
}

func docRootDriverSource(d *docRoot) []byte {
	imports := []string{"import web.http as __geb_wh;"}
	var routes, handles, calls []string
	for i, p := range append(append([]docPage{}, d.pages...), d.indexes...) {
		alias := fmt.Sprintf("__geb_p%d", i)
		imports = append(imports, fmt.Sprintf("import %s as %s;", p.module, alias))
		routes = append(routes, fmt.Sprintf("%q", p.route))
		handles = append(handles, alias+".handle")
		calls = append(calls, fmt.Sprintf("    if (n == %d) {\n        return __geb_run(%s.handle, wantsRequest, req);\n    }", i, alias))
	}
	var handlers []string
	notFound := `return __geb_text(404, "not found\n");`
	if d.notFound != nil {
		imports = append(imports, "import _404 as __geb_nf;")
		decl, call := specialHandler("__geb_nf")
		handlers = append(handlers, decl)
		notFound = call
	}
	run := "return __geb_async.call(page, __geb_arg(wantsRequest, req));"
	if d.errorPage != nil {
		imports = append(imports, "import _error as __geb_err;")
		call := "callable handler = __geb_err.handle;\n        return await handler(__geb_arg(servenative.wantsRequest(__geb_err.handle, e), req), e);"
		run = "try {\n        return __geb_async.call(page, __geb_arg(wantsRequest, req));\n    } catch (Error e) {\n        " + call + "\n    }"
	}
	exports := serveExports{}
	if d.serve != nil {
		imports = append(imports, "import _serve as __geb_app;")
		exports = *d.serve
	}
	body := strings.NewReplacer(
		"@@HANDLERS@@", strings.Join(handlers, "\n"),
		"@@ROUTES@@", strings.Join(routes, ", "),
		"@@HANDLES@@", strings.Join(handles, ", "),
		"@@PAGECALLS@@", strings.Join(calls, "\n"),
		"@@NOTFOUND@@", notFound,
		"@@RUN@@", run,
	).Replace(docRootDriverBody)
	return serveDriver(strings.Join(imports, "\n"), body, "__geb_dispatch", exports)
}

// prepareDocRootDriver validates the document root and returns the driver's virtual path, source and parsed program.
func prepareDocRootDriver(root string) (string, []byte, *ast.Program, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", nil, nil, err
	}
	d, err := scanDocRoot(abs, docRootSources(abs))
	if err != nil {
		return "", nil, nil, err
	}
	driverPath := filepath.Join(abs, "__geblang_serve__.gb")
	driver := docRootDriverSource(d)
	program, err := parseAndAnalyze(driverPath, string(driver))
	if err != nil {
		return "", nil, nil, err
	}
	return driverPath, driver, program, nil
}

// prepareDocRootBuild writes the driver for a built server and collects the static files to bundle.
func prepareDocRootBuild(root string) (string, map[string][]byte, error) {
	d, err := scanDocRoot(root, docRootSources(root))
	if err != nil {
		return "", nil, err
	}
	dir, err := privdir.TempDir("geblang-serve-build-")
	if err != nil {
		return "", nil, err
	}
	driverPath := filepath.Join(dir, docRootEntryModule+".gb")
	if err := os.WriteFile(driverPath, docRootDriverSource(d), 0o644); err != nil {
		return "", nil, err
	}
	static, err := docRootStatic(root)
	return driverPath, static, err
}

// servableUnder reports whether real is inside root with no "_" or "." component.
func servableUnder(root, real string) bool {
	realRoot, err := native.RealPath(root)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realRoot, real)
	if err != nil || rel == "." {
		return false
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// docRootStatic reads the servable files under root, keyed by their bundle path; a folder's key ends in /.
func docRootStatic(root string) (map[string][]byte, error) {
	out := map[string][]byte{}
	return out, walkDocRootStatic(root, root, "", nil, out)
}

// walkDocRootStatic adds the files under dir, following in-root linked folders as serve does.
func walkDocRootStatic(root, dir, prefix string, expanding []string, out map[string][]byte) error {
	return filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if path != dir && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.Join(prefix, rel)
		if d.IsDir() {
			// A folder holding only pages still redirects to its slash form, so the bundle keeps it.
			if rel != "." {
				out[docRootBundleDir+"/"+filepath.ToSlash(rel)+"/"] = nil
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(name), ".gb") {
			return nil
		}
		real, err := native.RealPath(path)
		if err != nil || !servableUnder(root, real) {
			return nil
		}
		info, err := os.Stat(real)
		if err != nil {
			return nil
		}
		if info.IsDir() {
			if native.LinkCycles(real, filepath.Dir(path), expanding) {
				return nil
			}
			return walkDocRootStatic(root, real, rel, append(expanding, real), out)
		}
		if !info.Mode().IsRegular() || native.NeverServed(real) {
			return nil
		}
		data, err := os.ReadFile(real)
		if err != nil {
			return err
		}
		out[docRootBundleDir+"/"+filepath.ToSlash(rel)] = data
		return nil
	})
}

func setServeRoot(root string) error {
	cfg := map[string]any{}
	current, _ := native.ServeConfig()
	if err := json.Unmarshal([]byte(current), &cfg); err != nil {
		return err
	}
	cfg["root"] = root
	out, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	native.SetServeConfig(string(out))
	return nil
}
