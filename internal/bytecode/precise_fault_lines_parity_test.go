package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const preciseFaultLines = `import io;
import errors;
func show(string label, Error e): void { io.println("${label} ${errors.frames(e)[0]}"); }
func g(int a, int b): int { return a + b; }
func divide(): int { any z = 0;
 return 1 +
 10 / z; }
func callArgs(): int {
  any z = 0;
  return g(
    1,
    10 // z
  );
}
func comp(): any {
  any z = 0;
  return [
    x / z
    for x in [1]
  ];
}
func compIter(): any {
  any v = 5;
  return [
    x
    for x in
      v
  ];
}
func compCond(): any {
  any z = 0;
  return [
    x
    for x in [1]
    if x / z > 0
  ];
}
func idx(): any {
  any l = [1];
  return 1 +
    l[5];
}
func member(): any {
  any n = null;
  return 1 +
    n.foo;
}
func castFault(): any {
  any v = [1];
  any r = 1 +
    (v
    as list<string>);
  return r;
}
func unary(): any {
  any s = "abc";
  return 1 +
    -s;
}
func ternary(): any {
  any c = 5;
  return c
    ? 1
    : 2;
}
func matchFault(): any {
  any v = 7;
  return 1 +
    match (v) {
      case 1 => 2;
    };
}
class Ch {
  func a(): Ch { return this; }
  func boom(): Ch { throw ValueError("x"); }
}
func chain(): any {
  return Ch()
    .a()
    .boom();
}
func dictSpread(): any {
  any v = 5;
  return {
    "a": 1,
    ...v
  };
}
func setSpread(): any {
  any v = 5;
  return {
    1,
    ...v
  };
}
func listSpread(): any {
  any v = 5;
  return [
    1,
    ...v
  ];
}
try { divide(); } catch (Error e) { show("divide", e); }
try { callArgs(); } catch (Error e) { show("callArgs", e); }
try { comp(); } catch (Error e) { show("comp", e); }
try { compIter(); } catch (Error e) { show("compIter", e); }
try { compCond(); } catch (Error e) { show("compCond", e); }
try { idx(); } catch (Error e) { show("idx", e); }
try { member(); } catch (Error e) { show("member", e); }
try { castFault(); } catch (Error e) { show("castFault", e); }
try { unary(); } catch (Error e) { show("unary", e); }
try { ternary(); } catch (Error e) { show("ternary", e); }
try { matchFault(); } catch (Error e) { show("matchFault", e); }
try { chain(); } catch (Error e) { io.println("chain ${errors.frames(e)[1]}"); }
try { dictSpread(); } catch (Error e) { show("dictSpread", e); }
try { setSpread(); } catch (Error e) { show("setSpread", e); }
try { listSpread(); } catch (Error e) { show("listSpread", e); }
`

func TestPreciseFaultLinesParity(t *testing.T) {
	ev, vm := parityOutputs(t, preciseFaultLines)
	if ev != vm {
		t.Fatalf("fault lines diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		`divide {"function": "divide", "line": 7, "module": "", "file": null}`,
		`callArgs {"function": "callArgs", "line": 12, "module": "", "file": null}`,
		`comp {"function": "comp", "line": 18, "module": "", "file": null}`,
		`compIter {"function": "compIter", "line": 26, "module": "", "file": null}`,
		`compCond {"function": "compCond", "line": 35, "module": "", "file": null}`,
		`idx {"function": "idx", "line": 41, "module": "", "file": null}`,
		`member {"function": "member", "line": 46, "module": "", "file": null}`,
		`castFault {"function": "castFault", "line": 52, "module": "", "file": null}`,
		`unary {"function": "unary", "line": 58, "module": "", "file": null}`,
		`ternary {"function": "ternary", "line": 63, "module": "", "file": null}`,
		`matchFault {"function": "matchFault", "line": 69, "module": "", "file": null}`,
		`chain {"function": "chain", "line": 80, "module": "", "file": null}`,
		`dictSpread {"function": "dictSpread", "line": 86, "module": "", "file": null}`,
		`setSpread {"function": "setSpread", "line": 93, "module": "", "file": null}`,
		`listSpread {"function": "listSpread", "line": 100, "module": "", "file": null}`,
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

func TestPreciseFaultLinesUncaughtParity(t *testing.T) {
	cases := map[string]string{
		"function":  "func f(): int { any z = 0;\n return 1 +\n 10 / z; }\nf();\n",
		"top level": "any z = 0;\nany r = 1 +\n  10 / z;\n",
		"call args": "func g(int a): int { return a; }\nany z = 0;\ng(\n  1 //\n  z\n);\n",
		"method":    "class K {\n  func m(): any {\n    any l = [1];\n    return 1 +\n      l[3];\n  }\n}\nclass S extends K {}\nS().m();\n",
	}
	wants := map[string]string{
		"function":  "  at f (line 3)\n  at <top level> (line 4)",
		"top level": "  at <top level> (line 3)",
		"call args": "  at <top level> (line 4)",
		"method":    "  at K.m (line 5)\n  at <top level> (line 9)",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			ev, vm := uncaughtOnBothBackends(t, source)
			if ev != vm {
				t.Fatalf("uncaught render diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
			}
			if !strings.HasSuffix(vm, wants[name]) {
				t.Fatalf("render:\n%s\nwant suffix:\n%s", vm, wants[name])
			}
		})
	}
}

func TestPreciseFaultLinesCrossModuleParity(t *testing.T) {
	modules := map[string]string{
		"helper": `module helper;
export func ratio(any z): any {
    return 1 +
        10 / z;
}
export class Base {
    any items = [1];
    func pick(): any {
        return 1 +
            this.items[4];
    }
}
`,
	}
	main := `import helper;
class Sub extends helper.Base {}
helper.ratio(0);
`
	ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, main)
	if ev != vm {
		t.Fatalf("cross-module function diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if !strings.Contains(vm, "at ratio (helper.gb:4)") {
		t.Fatalf("imprecise cross-module line:\n%s", vm)
	}
	main = `import helper;
class Sub extends helper.Base {}
Sub().pick();
`
	ev, vm = uncaughtOnBothBackendsModulesDir(t, modules, main)
	if ev != vm {
		t.Fatalf("cross-module inherited method diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if !strings.Contains(vm, "at Base.pick (helper.gb:10)") {
		t.Fatalf("imprecise inherited method line:\n%s", vm)
	}
}

func TestListSpreadFaultLineSurvivesChunkRoundTrip(t *testing.T) {
	source := "any v = 5;\nany r = [\n  1,\n  ...v\n];\n"
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "roundtrip")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	data, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(data)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	var out bytes.Buffer
	runErr := bytecode.NewVM(decoded, &out).Run()
	if runErr == nil {
		t.Fatalf("expected an uncaught error")
	}
	want := "uncaught RuntimeError: spread element must be a list\n  at <top level> (line 4)"
	if runErr.Error() != want {
		t.Fatalf("decoded chunk trace:\n%s\nwant:\n%s", runErr.Error(), want)
	}
}
