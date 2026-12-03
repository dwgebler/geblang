package bytecode_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
)

func TestCallingNativeInterfaceExportParity(t *testing.T) {
	var modules []string
	for module := range native.NativeModuleNames {
		if len(native.ModuleInterfaces(module)) > 0 {
			modules = append(modules, module)
		}
	}
	sort.Strings(modules)
	if len(modules) == 0 {
		t.Fatal("no native module exports an interface")
	}
	var src, want strings.Builder
	src.WriteString("import io;\n")
	for _, module := range modules {
		fmt.Fprintf(&src, "import %s;\n", module)
	}
	src.WriteString(`func side(): int {
    io.println("argument evaluated");
    return 1;
}
interface Local {}
`)
	for _, module := range modules {
		names := make([]string, 0)
		for name := range native.ModuleInterfaces(module) {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fmt.Fprintf(&src, `try {
    %[1]s.%[2]s(side());
} catch (RuntimeError e) {
    io.println(e.message);
}
let held%[2]s = %[1]s.%[2]s;
try {
    held%[2]s();
} catch (RuntimeError e) {
    io.println(e.message);
}
`, module, name)
			fmt.Fprintf(&want, "%[1]s.%[2]s is not callable\nheld%[2]s is not callable\n", module, name)
		}
	}
	src.WriteString(`let local = Local;
try {
    local();
} catch (RuntimeError e) {
    io.println(e.message);
}
`)
	want.WriteString("local is not callable\n")
	ev, vm := parityOutputs(t, src.String())
	if ev != want.String() {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want.String())
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
