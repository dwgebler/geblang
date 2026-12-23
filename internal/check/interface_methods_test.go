package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/modules"
	"geblang/internal/parser"
)

const contractsModule = `import log;
export interface Task { func run(int times): void; }
export interface Named extends Task { func name(): string; func label(): string { return this.name(); } }
export interface Sink extends log.LogInterface { }
export type Alias = Named;
export class Runner { func run(int times): void {} }
export class Half extends Runner { func name(): string { return "half"; } }
`

func missingMethodDiagnostics(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "contracts.gb"), []byte(contractsModule), 0o644); err != nil {
		t.Fatal(err)
	}
	program := parser.New(lexer.New(src)).ParseProgram()
	var out []string
	for _, d := range CrossModuleAnalysis(filepath.Join(dir, "main.gb"), program, Options{Resolver: modules.NewResolver([]string{dir}), CrossModule: true}) {
		if strings.Contains(d.Message, "missing compatible method") {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestInterfaceMethods_ReportsWhatAnotherModulesInterfaceRequires(t *testing.T) {
	const handle = " implements LogInterface but is missing compatible method handle(level,message,fields)"
	for name, tc := range map[string]struct{ src, want string }{
		"native":                {"import log;\nclass A implements log.LogInterface { }\n", "class A" + handle},
		"native aliased import": {"import log as l;\nclass A implements l.LogInterface { }\n", "class A" + handle},
		"native from-import":    {"from log import LogInterface as Li;\nclass A implements Li { }\n", "class A" + handle},
		"native wrong arity":    {"import log;\nclass A implements log.LogInterface { func handle(string s): void {} }\n", "class A" + handle},
		"native static method":  {"import log;\nclass A implements log.LogInterface { static func handle(any a, any b, any c): void {} }\n", "class A" + handle},
		"native enum":           {"import log;\nenum E implements log.LogInterface { A; }\n", "enum E" + handle},
		"native abstract class": {"import log;\n@abstract\nclass A implements log.LogInterface { }\n", "class A" + handle},
		"native via local":      {"import log;\ninterface J extends log.LogInterface { }\nclass A implements J { }\n", "class A" + handle},
		"native via module":     {"import contracts as c;\nclass A implements c.Sink { }\n", "class A" + handle},
		"native under test":     {"import log;\nimport test;\nclass A extends test.Test implements log.LogInterface { }\n", "class A" + handle},
		"imported":              {"import contracts;\nclass A implements contracts.Task { }\n", "class A implements Task but is missing compatible method run(int):void"},
		"built-in error":        {"import contracts;\nclass A extends RuntimeError implements contracts.Task { }\n", "class A implements Task but is missing compatible method run(int):void"},
		"built-in error base":   {"import log;\nclass B extends IOError { }\nclass A extends B implements log.LogInterface { }\n", "class A" + handle},
		"imported inherited":    {"import contracts;\nclass A extends contracts.Runner implements contracts.Named { }\n", "class A implements Named but is missing compatible method name():string"},
		"imported grandparent":  {"from contracts import Alias;\nclass A implements Alias { func name(): string { return \"a\"; } }\n", "class A implements Task but is missing compatible method run(int):void"},
	} {
		t.Run(name, func(t *testing.T) {
			got := missingMethodDiagnostics(t, tc.src)

			if len(got) != 1 || got[0] != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestInterfaceMethods_AcceptsMethodsFromEverySource(t *testing.T) {
	for name, src := range map[string]string{
		"own":                 "import log;\nclass A implements log.LogInterface { func handle(any a, any b, any c = 1): void {} }\n",
		"local base":          "import log;\nclass B { func handle(any a, any b, any c): void {} }\nclass A extends B implements log.LogInterface { }\n",
		"imported base chain": "import contracts;\nclass A extends contracts.Half implements contracts.Named { }\n",
		"local default":       "import log;\ninterface J extends log.LogInterface { func handle(any a, any b, any c): void {} }\nclass A implements J { }\n",
		"enum":                "import contracts;\nenum E implements contracts.Task { A; func run(int times): void {} }\n",
		"built-in error":      "import contracts;\nclass A extends RuntimeError implements contracts.Task { func run(int times): void {} }\n",
		"unseen base":         "import log;\nimport nowhere;\nclass A extends nowhere.Base implements log.LogInterface { }\n",
	} {
		t.Run(name, func(t *testing.T) {
			if got := missingMethodDiagnostics(t, src); len(got) != 0 {
				t.Fatalf("unexpected diagnostics: %q", got)
			}
		})
	}
}
