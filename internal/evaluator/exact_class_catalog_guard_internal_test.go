package evaluator

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// check rejects unknown methods on these classes, so a catalog that lags the runtime would raise false errors.
func TestExactClassCatalogsMatchRuntimeMethods(t *testing.T) {
	e := runLeakProg(t, "import http;\nlet c = http.newClient({});\nlet b = http.request(\"http://x/\");\nlet j = http.newCookieJar();\n")
	classes := map[string]*runtime.Class{
		"http.Client": e.httpClientClass, "http.Builder": e.httpBuilderClass,
		"http.CookieJar": e.httpCookieJarClass, "http.FetchStream": e.httpFetchStreamClass,
	}
	for module, names := range map[string][]string{
		"http": {"Request", "Response"}, "db": {"Connection", "Transaction", "Statement", "Rows"},
		"net": {"IpSet"}, "re": {"Pattern", "RegexSet"}, "pcre": {"Pattern"},
	} {
		for _, name := range names {
			class, _ := e.builtinModuleValue(module, "").Exports[name].(*runtime.Class)
			classes[module+"."+name] = class
		}
	}
	for _, class := range e.processObjectClasses() {
		classes[class.Module+"."+class.Name] = class
	}
	guarded := []string{}
	for name := range classes {
		guarded = append(guarded, name)
	}
	sort.Strings(guarded)
	if listed := native.ExactClassCatalogNames(); !reflect.DeepEqual(listed, guarded) {
		t.Fatalf("exact class catalogs %v, guarded classes %v", listed, guarded)
	}

	for name, class := range classes {
		module, className, _ := native.SplitQualifiedClass(name)
		methods, ok := native.ExactClassMethods(module, className)
		if !ok || class == nil {
			t.Fatalf("%s: catalog %v, runtime class %v", name, ok, class != nil)
		}
		catalogued := map[string]bool{}
		for m := range methods {
			catalogued[strings.ToLower(m)] = true
		}
		for _, m := range native.ProtocolMethods(module, className) {
			catalogued[m] = true
		}
		implemented := map[string]bool{}
		for m := range class.Methods {
			implemented[m] = true
		}
		if !reflect.DeepEqual(catalogued, implemented) {
			t.Errorf("%s catalog drift: catalogued %v, implemented %v", name, catalogued, implemented)
		}
	}
}
