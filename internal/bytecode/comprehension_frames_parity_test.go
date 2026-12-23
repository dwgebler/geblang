package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const comprehensionFramesCaught = `import io;
import errors;
func boom(int x): int {
    throw ValueError("bad ${x}");
}
func show(Error e): void { io.println(errors.frames(e)); }
func listOf(list<int> xs): list<int> {
    return [boom(x) for x in xs];
}
class Box {
    list<int> items = [1, 2];
    func doubled(): list<int> {
        return [
            boom(x)
            for x in this.items
        ];
    }
    func nested(): dict<int, list<int>> {
        return {k: [boom(v) for v in [k]] for k in this.items};
    }
}
class SubBox extends Box {}
any v = [3];
any s = 5;
try { listOf([1]); } catch (Error e) { show(e); }
try { Box().doubled(); } catch (Error e) { show(e); }
try { SubBox().nested(); } catch (Error e) { show(e); }
try { io.println({x: boom(x) for x in [4]}); } catch (Error e) { show(e); }
try { io.println({boom(x) for x in [5]}); } catch (Error e) { show(e); }
try { io.println([[boom(y) for y in [x]] for x in [6]]); } catch (Error e) { show(e); }
try { io.println([x for x, y in v]); } catch (Error e) { show(e); }
try { any d = {"a": 1, ...s}; } catch (Error e) { show(e); }
try { any t = {1, ...s}; } catch (Error e) { show(e); }
func deferred(): void {
    defer io.println([boom(x) for x in [7]]);
}
try { deferred(); } catch (Error e) { show(e); }
`

func TestComprehensionFramesCaughtParity(t *testing.T) {
	ev, vm := parityOutputs(t, comprehensionFramesCaught)
	if ev != vm {
		t.Fatalf("frames diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if strings.Contains(vm, "<closure>") || strings.Contains(vm, "<inline>") {
		t.Fatalf("synthesized frame leaked into trace:\n%s", vm)
	}
	if !strings.Contains(vm, `{"function": "Box.doubled", "line": 14, "module": "", "file": null}`) {
		t.Fatalf("enclosing frame lost its call line:\n%s", vm)
	}
}

func TestComprehensionFramesUncaughtParity(t *testing.T) {
	cases := map[string]string{
		"top level list":   "import io;\nany v = [3];\nio.println([x for x, y in v]);\n",
		"in function dict": "import io;\nfunc boom(int x): int { throw ValueError(\"b\"); }\nfunc f(): dict<int, int> {\n    return {x: boom(x) for x in [1]};\n}\nf();\n",
		"nested set":       "import io;\nfunc boom(int x): int { throw ValueError(\"b\"); }\nio.println({[boom(y) for y in [x]] for x in [1]});\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			ev, vm := uncaughtOnBothBackends(t, source)
			if ev != vm {
				t.Fatalf("uncaught render diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
			}
		})
	}
}

func TestComprehensionFramesCrossModuleParity(t *testing.T) {
	modules := map[string]string{
		"helper": `module helper;
export func boom(int x): int {
    throw ValueError("bad ${x}");
}
export func squares(list<int> xs): list<int> {
    return [boom(x) for x in xs];
}
export class Grid {
    list<int> cells = [4];
    func keyed(): dict<int, int> {
        return {c: boom(c) for c in this.cells};
    }
}
`,
	}
	main := `import io;
import helper;
class Sub extends helper.Grid {}
helper.squares([1]);
`
	ev, vm := uncaughtOnBothBackendsModulesDir(t, modules, main)
	if ev != vm {
		t.Fatalf("cross-module function diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	main = `import io;
import helper;
class Sub extends helper.Grid {}
Sub().keyed();
`
	ev, vm = uncaughtOnBothBackendsModulesDir(t, modules, main)
	if ev != vm {
		t.Fatalf("cross-module inherited method diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	main = `import io;
import helper;
io.println([helper.boom(x) for x in [5]]);
`
	ev, vm = uncaughtOnBothBackendsModulesDir(t, modules, main)
	if ev != vm {
		t.Fatalf("comprehension calling imported function diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
}

func TestComprehensionFramesSurviveChunkRoundTrip(t *testing.T) {
	source := "import io;\nfunc boom(int x): int { throw ValueError(\"b\"); }\nfunc f(): list<int> {\n    return [boom(x) for x in [1]];\n}\nf();\n"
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
	want := "uncaught ValueError: b\n  at boom (line 2)\n  at f (line 4)\n  at <top level> (line 6)"
	if runErr.Error() != want {
		t.Fatalf("decoded chunk trace:\n%s\nwant:\n%s", runErr.Error(), want)
	}
}
