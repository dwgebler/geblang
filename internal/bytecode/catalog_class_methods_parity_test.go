package bytecode_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
)

// Constructors that block or start external processes when called bare.
var classMethodProbeSkips = map[string]bool{"browser.launch": true, "streams.stdin": true}

// Every catalogued method of a class returned by a zero-argument native constructor must exist on that value.
func TestCatalogClassMethodsExistOnConstructedValues(t *testing.T) {
	var lines []string
	modules := []string{}
	for module := range native.StdlibCatalog() {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	probed := 0
	for _, module := range modules {
		doc := native.StdlibCatalog()[module]
		names := []string{}
		for name := range doc.Functions {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fn := doc.Functions[name]
			methods, isClass := doc.ClassMethods[fn.Result]
			if !isClass || classMethodProbeSkips[module+"."+name] || !allParamsOptional(fn.Params) {
				continue
			}
			probed++
			alias := strings.ReplaceAll(module, ".", "_")
			lines = append(lines, fmt.Sprintf("import %s as %s;", module, alias))
			methodNames := []string{}
			for method := range methods {
				methodNames = append(methodNames, method)
			}
			sort.Strings(methodNames)
			for _, method := range methodNames {
				label := module + "." + name + "() -> " + fn.Result + "." + method
				lines = append(lines, fmt.Sprintf("probe(%q, func(): void { any obj = %s.%s(); obj.%s(); });", label, alias, name, method))
			}
		}
	}
	if probed == 0 {
		t.Fatal("no zero-argument constructors found; the probe is not exercising the catalog")
	}
	source := "import io;\n" + strings.Join(dedupeImports(lines), "\n") + "\n"
	source = strings.Replace(source, "import io;\n", "import io;\nfunc probe(string label, callable f): void { try { f(); } catch (Error e) { if (e.message.contains(\"no method\") || e.message.contains(\"unknown method\")) { io.println(label + \": \" + e.message); } } }\n", 1)
	ev, vm := parityOutputsStdlib(t, source)
	if ev != "" || vm != "" {
		t.Fatalf("catalogued class methods missing at run time:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
}

func allParamsOptional(params []string) bool {
	for _, p := range params {
		if !strings.Contains(p, "=") && !strings.HasPrefix(strings.TrimSpace(p), "...") {
			return false
		}
	}
	return true
}

func dedupeImports(lines []string) []string {
	imports, rest := []string{}, []string{}
	seen := map[string]bool{}
	for _, line := range lines {
		if strings.HasPrefix(line, "import ") {
			if !seen[line] {
				seen[line] = true
				imports = append(imports, line)
			}
			continue
		}
		rest = append(rest, line)
	}
	return append(imports, rest...)
}
