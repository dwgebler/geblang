package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// packageParityOutputs writes files and runs main as the entry in the app/src folder on both runtimes; an uncaught error follows the output.
func packageParityOutputs(t *testing.T, files map[string]string, main string) (evaluated, compiled string) {
	t.Helper()
	root := t.TempDir()
	for name, source := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{filepath.Join(root, "app", "src")}
	p := parser.New(lexer.New(main))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	if _, err := evaluator.NewWithArgsAndModulePaths(&evOut, nil, paths).Eval(program); err != nil {
		evOut.WriteString(err.Error())
	}
	aliases := bcloader.SourceTypeAliasLookup(program, "", paths)
	chunk, err := bytecode.CompileWithOptions(program, []byte(main), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	bytecode.ResolveClassTypeAliases(&chunk, aliases)
	var vmOut bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&vmOut, nil, paths)
	loader := newHarnessLoader(&vmOut, stateful)
	loader.SetModulePaths(paths)
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &vmOut, loader)
	loader.SetMainVM(vm)
	vm.SetModulePaths(paths)
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	if err := vm.Run(); err != nil {
		vmOut.WriteString(err.Error())
	}
	return evOut.String(), vmOut.String()
}

func clashingPackages(extra map[string]string) map[string]string {
	files := map[string]string{
		"auth/geblang.yaml":     "name: auth\nsource: src\n",
		"auth/src/codec.gb":     "module auth.codec;\nexport string label = \"package\";\nexport type Id = int;\nexport class Codec { func kind(): string { return \"package\"; } static func of(): string { return \"package\"; } }\nexport func who(): string { return \"package\"; }\n",
		"app/geblang.yaml":      "name: app\nsource: src\ndependencies:\n  auth: {path: ../auth}\n",
		"app/src/auth/codec.gb": "module auth.codec;\nexport func who(): string { return \"app\"; }\n",
	}
	for name, source := range extra {
		files[name] = source
	}
	return files
}

func TestParityPackageFirst_EveryImportFormReachesThePackagesOwnModule(t *testing.T) {
	files := clashingPackages(map[string]string{
		"auth/src/top.gb":      "module auth.top;\nimport auth.codec;\nfrom auth.codec import who, Codec as Base;\nexport class Sub extends Base { func name(): string { return this.kind() + codec.Codec.of(); } }\nexport class Held { codec.Id id = 4; Base codec = Base(); }\nexport func both(): string { return who() + codec.who() + codec.label; }\n",
		"auth/src/lazy.gb":     "module auth.lazy;\nexport func plain(): string { import auth.codec; return codec.who(); }\nexport func named(): string { from auth.codec import who; return who(); }\nexport class Maker { func make(): string { import auth.codec; return codec.Codec().kind(); } }\nexport let arrow = () => { import auth.codec; return codec.who(); };\nexport async func later(): string { import auth.codec; return codec.who(); }\n",
		"auth/src/deep/end.gb": "module auth.deep.end;\nimport auth.lazy;\nexport func through(): string { return lazy.plain(); }\n",
	})
	main := `import io;
import auth.lazy;
import auth.top;
import auth.deep.end;
import async;
io.println(lazy.plain() + " " + lazy.named() + " " + lazy.Maker().make() + " " + lazy.arrow() + " " + (await lazy.later()));
io.println(top.both() + " " + top.Sub().name() + " " + top.Held().codec.kind() + " ${top.Held().id}");
io.println(end.through());
let tasks = [1, 2, 3, 4].map((int n) => async.run(func(): string { return lazy.plain(); }));
io.println((await async.all(tasks)).join(","));
`

	evaluated, compiled := packageParityOutputs(t, files, main)

	want := "package package package package package\npackagepackagepackage packagepackage package 4\npackage\npackage,package,package,package\n"
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", evaluated, compiled, want)
	}
}

func TestParityOneNameTwoFiles_IsACatchableErrorAtTheSecondImport(t *testing.T) {
	files := clashingPackages(map[string]string{
		"auth/src/top.gb": "module auth.top;\nimport auth.codec;\nexport func who(): string { return codec.who(); }\n",
	})
	main := `import io;
import auth.top;
func own(): string { import auth.codec; return codec.who(); }
for (int i in 1..3) {
    try { io.println(own()); }
    catch (RuntimeError e) { io.println(e.message.split("\n")[0]); }
}
try { from auth.codec import who; io.println(who()); }
catch (Error e) { io.println(e.message.split("\n").length()); }
io.println(top.who());
own();
`

	evaluated, compiled := packageParityOutputs(t, files, main)

	line := "module \"auth.codec\" resolves to two different files:\n"
	if prefix := line + line + line + "4\npackage\n"; len(evaluated) < len(prefix) || evaluated[:len(prefix)] != prefix {
		t.Fatalf("evaluator %q, want it to start %q", evaluated, prefix)
	}
	if evaluated != compiled {
		t.Fatalf("evaluator %q\nvm        %q", evaluated, compiled)
	}
}
