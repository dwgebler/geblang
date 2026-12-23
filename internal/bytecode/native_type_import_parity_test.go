package bytecode_test

import (
	"fmt"
	"testing"

	"geblang/internal/check"
	"geblang/internal/evaluator"
	"geblang/internal/native"
)

func TestNativeTypes_AllUsableQualifiedAndImported(t *testing.T) {
	const program = `import io;
import %[1]s as m;
from %[1]s import %[2]s;
from %[1]s import %[2]s as Renamed;
?m.%[2]s a = null;
?%[2]s b = a;
?Renamed c = b;
list<m.%[2]s> l = [];
list<Renamed> k = l;
any one = 1;
io.println("${c == null} ${k.length()} ${one instanceof m.%[2]s} ${one instanceof Renamed}");
`
	symbols := evaluator.NativeModuleSymbols()
	tested := 0
	for module, members := range symbols {
		for name := range members {
			if !native.IsNativeType(module, name) {
				continue
			}
			tested++
			source := fmt.Sprintf(program, module, name)
			if _, diags := check.Source("main.gb", source, check.Options{CrossModule: true, Resolver: check.NewDefaultResolver("main.gb"), NativeSymbols: symbols}); len(diags) != 0 {
				t.Errorf("%s.%s: check reports %v", module, name, diags)
				continue
			}
			ev, vm := parityOutputsStdlib(t, source)
			if want := "true 0 false false\n"; ev != want || vm != want {
				t.Errorf("%s.%s: evaluator %q, VM %q, want %q", module, name, ev, vm, want)
			}
		}
	}
	if tested < 40 {
		t.Fatalf("only %d native types found", tested)
	}
}
