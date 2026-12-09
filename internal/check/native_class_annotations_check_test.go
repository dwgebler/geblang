package check

import (
	"fmt"
	"path/filepath"
	"sort"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
)

// A class the catalog declares for a native module that is not exported as a type cannot be written in an annotation.
func TestCheckAcceptsEveryCataloguedNativeClassAsAType(t *testing.T) {
	var failures []string
	symbols := evaluator.NativeModuleSymbols()
	for module, doc := range native.StdlibCatalog() {
		if !native.IsNativeModule(module) {
			continue
		}
		for class := range doc.Classes {
			dir := t.TempDir()
			src := fmt.Sprintf("import %s as m;\n?m.%s x = null;\n", module, class)
			opts := classCheckOpts(dir)
			opts.NativeSymbols = symbols
			_, diags := Source(filepath.Join(dir, "main.gb"), src, opts)
			for _, d := range diags {
				if d.Severity == SeverityError {
					failures = append(failures, module+"."+class+": "+d.Message)
				}
			}
		}
	}
	sort.Strings(failures)
	if len(failures) > 0 {
		t.Fatalf("catalogued classes rejected as types:\n%v", failures)
	}
}
