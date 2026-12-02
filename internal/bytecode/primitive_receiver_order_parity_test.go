package bytecode_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
)

// A method name the receiver type lacks reports "unknown method" whatever the argument count.
func TestPrimitiveUnknownMethodBeforeArityOnBothBackends(t *testing.T) {
	nameSet := map[string]bool{}
	for _, methods := range native.PrimitiveMethods {
		for _, m := range methods {
			nameSet[m] = true
		}
	}
	names := make([]string, 0, len(nameSet))
	for m := range nameSet {
		names = append(names, m)
	}
	sort.Strings(names)
	types := make([]string, 0, len(primitiveLiterals))
	for typeName := range primitiveLiterals {
		types = append(types, typeName)
	}
	sort.Strings(types)
	argLists := []string{"", "1", "1, 2", "1, 2, 3"}
	for _, typeName := range types {
		var src strings.Builder
		src.WriteString("import io;\n")
		var expectUnknown []string
		for _, m := range names {
			if native.IsPrimitiveMethod(typeName, m) {
				continue
			}
			for _, args := range argLists {
				label := fmt.Sprintf("%s.%s(%s)", typeName, m, args)
				fmt.Fprintf(&src, "try { any v = %s; v.%s(%s); io.println(\"%s ok\"); } catch (Error e) { io.println(\"%s \" + e.message); }\n",
					primitiveLiterals[typeName], m, args, label, label)
				expectUnknown = append(expectUnknown, fmt.Sprintf("%s unknown method %s.%s", label, typeName, m))
			}
		}
		ev, vm := parityOutputs(t, src.String())
		if ev != vm {
			evLines, vmLines := strings.Split(ev, "\n"), strings.Split(vm, "\n")
			for i := range evLines {
				if i < len(vmLines) && evLines[i] != vmLines[i] {
					t.Errorf("%s: evaluator %q, vm %q", typeName, evLines[i], vmLines[i])
				}
			}
			continue
		}
		for _, want := range expectUnknown {
			if !strings.Contains(ev, want+"\n") {
				t.Errorf("%s: missing %q", typeName, want)
			}
		}
	}
}
