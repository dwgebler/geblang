package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/tmpenv"
)

const (
	packageCodec = "module auth.codec;\nexport func who(): string { return \"PACKAGE\"; }\n"
	appCodec     = "module auth.codec;\nexport func who(): string { return \"APP\"; }\n"
	totpSource   = "module auth.totp;\nimport auth.codec;\nexport func who(): string { return codec.who(); }\n"
	printsTotp   = "module main;\nimport io;\nimport auth.totp;\nexport func main(): void { io.println(totp.who()); }\n"
	pathManifest = "name: app\nsource: src\ndependencies:\n  auth:\n    path: ../auth\n"
)

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func outputIn(dir string, env []string, name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Env = dir, env
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// laneOutputs runs the app's main module every way a program can run; a build that fails yields its message for the binary lanes.
func laneOutputs(t *testing.T, bin, app string) map[string]string {
	t.Helper()
	env := tmpenv.With(os.Environ(), t.TempDir())
	out := map[string]string{
		"vm":               outputIn(app, env, bin, "-m", "main"),
		"vm cached":        outputIn(app, env, bin, "-m", "main"),
		"evaluator":        outputIn(app, env, bin, "--disable-vm", "-m", "main"),
		"evaluator cached": outputIn(app, env, bin, "--disable-vm", "-m", "main"),
	}
	built := filepath.Join(t.TempDir(), "app-bin")
	if message, err := exec.Command(bin, "build", "--entry", "main", "--out", built, app).CombinedOutput(); err != nil {
		out["binary"], out["binary cached"] = string(message), string(message)
		return out
	}
	elsewhere := t.TempDir()
	out["binary"] = outputIn(elsewhere, env, built)
	out["binary cached"] = outputIn(elsewhere, env, built)
	return out
}

func resolvedFile(t *testing.T, app, from, module string) string {
	t.Helper()
	var out, diagnostic bytes.Buffer
	if code := resolveCommand([]string{"--from", from, "--entry", filepath.Join(app, "src", "main.gb"), module}, &out, &diagnostic); code != 0 {
		return fmt.Sprintf("exit %d: %s", code, &diagnostic)
	}
	return strings.TrimSpace(out.String())
}

func TestPackageFirst_ProgramLoadsTheImportersOwnModule(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
		// from imports module, which must be the file named chosen.
		from, module, chosen string
	}{
		{"path dependency", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "auth/src/totp.gb", "auth.codec", "auth/src/codec.gb"},
		{"package folder inside the source folder", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/auth/codec.gb": packageCodec, "auth/src/auth/totp.gb": totpSource,
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "auth/src/auth/totp.gb", "auth.codec", "auth/src/auth/codec.gb"},
		{"module in the package's second root", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\npaths: [extra]\n", "auth/extra/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "auth/src/totp.gb", "auth.codec", "auth/extra/codec.gb"},
		{"git dependency", map[string]string{
			"app/vendor/auth/geblang.yaml": "name: auth\nsource: src\n", "app/vendor/auth/src/codec.gb": packageCodec, "app/vendor/auth/src/totp.gb": totpSource,
			"app/geblang.yaml": "name: app\nsource: src\ndependencies:\n  auth:\n    git: https://example.invalid/auth.git\n", "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "app/vendor/auth/src/totp.gb", "auth.codec", "app/vendor/auth/src/codec.gb"},
		{"workspace member", map[string]string{
			"geblang.yaml":      "name: whole\nworkspace:\n  members: [app, auth]\n",
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
			"app/geblang.yaml": "name: app\nsource: src\ndependencies:\n  auth:\n    workspace: true\n", "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "auth/src/totp.gb", "auth.codec", "auth/src/codec.gb"},
		{"import inside a function", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec,
			"auth/src/totp.gb": "module auth.totp;\nexport func who(): string { import auth.codec; return codec.who(); }\n",
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "PACKAGE\n", "auth/src/totp.gb", "auth.codec", "auth/src/codec.gb"},
		{"module the package lacks", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/totp.gb": totpSource,
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "APP\n", "auth/src/totp.gb", "auth.codec", "app/src/auth/codec.gb"},
		{"package whose name only starts the same", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/authx/codec.gb": "module authx.codec;\nexport func who(): string { return \"PACKAGE\"; }\n",
			"auth/src/totp.gb": "module auth.totp;\nimport authx.codec;\nexport func who(): string { return codec.who(); }\n",
			"app/geblang.yaml": pathManifest, "app/src/main.gb": printsTotp,
			// Beside totp.gb, where the ordinary search looks first.
			"auth/src/codec.gb": appCodec,
		}, "PACKAGE\n", "auth/src/totp.gb", "authx.codec", "auth/src/authx/codec.gb"},
		{"package without a name", map[string]string{
			"auth/geblang.yaml": "source: src\n", "auth/src/auth/codec.gb": packageCodec, "auth/src/auth/totp.gb": totpSource,
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
		}, "APP\n", "auth/src/auth/totp.gb", "auth.codec", "app/src/auth/codec.gb"},
		{"sibling of the importing module", map[string]string{
			"app/geblang.yaml":  "name: app\nsource: src\n",
			"app/src/main.gb":   "module main;\nimport io;\nimport sub.user;\nexport func main(): void { io.println(user.now() + user.later()); }\n",
			"app/src/codec.gb":  "module codec;\nexport func who(): string { return \"ROOT\"; }\n",
			"app/src/sub/c2.gb": "module sub.c2;\nexport func who(): string { return \"SIBLING\"; }\n",
			"app/src/sub/user.gb": "module sub.user;\nimport codec;\nexport func now(): string { return codec.who(); }\n" +
				"export func later(): string { import c2; return c2.who(); }\n",
		}, "ROOTSIBLING\n", "app/src/sub/user.gb", "c2", "app/src/sub/c2.gb"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := writeProject(t, tc.files)
			app := filepath.Join(root, "app")

			lanes := laneOutputs(t, bin, app)
			checked, checkErr := exec.Command(bin, "check", app).CombinedOutput()
			file := resolvedFile(t, app, filepath.Join(root, tc.from), tc.module)

			for lane, got := range lanes {
				if got != tc.want {
					t.Errorf("%s: got %q, want %q", lane, got, tc.want)
				}
			}
			if checkErr != nil {
				t.Errorf("check: %v\n%s", checkErr, checked)
			}
			if file != filepath.Join(root, tc.chosen) {
				t.Errorf("resolve: got %s, want %s", file, tc.chosen)
			}
		})
	}
}

func TestOneNameTwoFiles_IsAnErrorInEveryTool(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	pair := map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
		"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec,
	}
	for _, tc := range []struct {
		name, main string
		extra      map[string]string
		// ran is what the program prints before the error.
		ran                         string
		module                      string
		first, firstBy, second, by2 string
		flagged                     string
	}{
		{"package first", "import auth.totp;\nimport auth.codec;\nexport func main(): void { io.println(totp.who() + codec.who()); }\n", pair, "",
			"auth.codec", "auth/src/codec.gb", "auth.totp", "app/src/auth/codec.gb", "main", "src/main.gb:4:1"},
		{"app first", "import auth.codec;\nimport auth.totp;\nexport func main(): void { io.println(totp.who() + codec.who()); }\n", pair, "",
			"auth.codec", "app/src/auth/codec.gb", "main", "auth/src/codec.gb", "auth.totp", "auth/src/totp.gb:2:1"},
		{"import inside a function", "import auth.totp;\nfunc later(): string { import auth.codec; return codec.who(); }\nexport func main(): void { io.println(totp.who()); io.println(later()); }\n", pair, "PACKAGE\n",
			"auth.codec", "auth/src/codec.gb", "auth.totp", "app/src/auth/codec.gb", "main", "src/main.gb:4:24"},
		{"from import", "import auth.totp;\nfrom auth.codec import who;\nexport func main(): void { io.println(totp.who() + who()); }\n", pair, "",
			"auth.codec", "auth/src/codec.gb", "auth.totp", "app/src/auth/codec.gb", "main", "src/main.gb:4:1"},
		{"two folders of one app", "import sub.user;\nimport codec;\nexport func main(): void { io.println(user.who() + codec.who()); }\n", map[string]string{
			"app/geblang.yaml":     "name: app\nsource: src\n",
			"app/src/codec.gb":     "module codec;\nexport func who(): string { return \"ROOT\"; }\n",
			"app/src/sub/codec.gb": "module sub.codec;\nexport func who(): string { return \"SUB\"; }\n",
			"app/src/sub/user.gb":  "module sub.user;\nimport codec;\nexport func who(): string { return codec.who(); }\n",
		}, "", "codec", "app/src/sub/codec.gb", "sub.user", "app/src/codec.gb", "main", "src/main.gb:4:1"},
		{"package's lazy import", "import auth.totp;\nimport auth.codec;\nexport func main(): void { io.println(codec.who()); io.println(totp.who()); }\n", map[string]string{
			"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec,
			"auth/src/totp.gb": "module auth.totp;\nexport func who(): string { import auth.codec; return codec.who(); }\n",
			"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec,
		}, "APP\n", "auth.codec", "app/src/auth/codec.gb", "main", "auth/src/codec.gb", "auth.totp", "auth/src/totp.gb:2:29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{"app/src/main.gb": "module main;\nimport io;\n" + tc.main}
			for name, source := range tc.extra {
				files[name] = source
			}
			root := writeProject(t, files)
			app := filepath.Join(root, "app")
			first, second := filepath.Join(root, tc.first), filepath.Join(root, tc.second)
			width := max(len(first), len(second))
			want := fmt.Sprintf("module %q resolves to two different files:\n  %-*s   (imported by %s)\n  %-*s   (imported by %s)\nrename one of them, or import the app's module by its full package name\n",
				tc.module, width, first, tc.firstBy, width, second, tc.by2)

			lanes := laneOutputs(t, bin, app)
			checkCmd := exec.Command(bin, "check", "src/main.gb")
			checkCmd.Dir = app
			checked, checkErr := checkCmd.CombinedOutput()

			for _, lane := range []string{"vm", "vm cached", "evaluator", "evaluator cached"} {
				if !strings.HasPrefix(lanes[lane], tc.ran+"uncaught RuntimeError: "+want) {
					t.Errorf("%s:\n%s\nwant\n%s", lane, lanes[lane], want)
				}
				if lanes[lane] != lanes["vm"] {
					t.Errorf("%s differs from vm:\n%s\nvm:\n%s", lane, lanes[lane], lanes["vm"])
				}
			}
			if lanes["binary"] != "geblang build: "+want {
				t.Errorf("build:\n%s\nwant\n%s", lanes["binary"], want)
			}
			if checkErr == nil || !strings.Contains(string(checked), tc.flagged+": error[import]: "+want) || strings.Count(string(checked), "two different files") != 1 {
				t.Errorf("check:\n%s\nwant one error at %s", checked, tc.flagged)
			}
		})
	}
}

func TestOneNameTwoFiles_LinkToTheSameFileIsNoClash(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := writeProject(t, map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
		"app/geblang.yaml": pathManifest,
		"app/src/main.gb":  "module main;\nimport io;\nimport auth.totp;\nimport auth.codec;\nexport func main(): void { io.println(totp.who() + codec.who()); }\n",
	})
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(app, "src", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "auth", "src", "codec.gb"), filepath.Join(app, "src", "auth", "codec.gb")); err != nil {
		t.Skip("symbolic links are not available:", err)
	}

	lanes := laneOutputs(t, bin, app)
	checked, checkErr := exec.Command(bin, "check", app).CombinedOutput()

	for lane, got := range lanes {
		if got != "PACKAGEPACKAGE\n" {
			t.Errorf("%s: got %q", lane, got)
		}
	}
	if checkErr != nil {
		t.Errorf("check: %v\n%s", checkErr, checked)
	}
}

func TestOneNameTwoFiles_RelativeLinkFromARelativeEntryIsNoClash(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := writeProject(t, map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
		"app/geblang.yaml": pathManifest,
		"app/src/main.gb":  "import io;\nimport auth.totp;\nimport auth.codec;\nio.println(totp.who() + codec.who());\n",
	})
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(filepath.Join(app, "src", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "..", "auth", "src", "codec.gb"), filepath.Join(app, "src", "auth", "codec.gb")); err != nil {
		t.Skip("symbolic links are not available:", err)
	}

	for _, args := range [][]string{{"src/main.gb"}, {"--disable-vm", "src/main.gb"}, {"check", "src/main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = app
		out, err := cmd.CombinedOutput()

		if err != nil {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
		if args[0] != "check" && string(out) != "PACKAGEPACKAGE\n" {
			t.Errorf("%v: got %q", args, out)
		}
	}
}

func TestOneNameTwoFiles_AddingAndRemovingTheClashTakesEffectAtOnce(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := writeProject(t, map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
		"app/geblang.yaml": pathManifest,
		"app/src/main.gb":  "module main;\nimport io;\nimport auth.totp;\nimport auth.codec;\nexport func main(): void { io.println(totp.who() + codec.who()); }\n",
	})
	app := filepath.Join(root, "app")
	clash := filepath.Join(app, "src", "auth", "codec.gb")
	if err := os.MkdirAll(filepath.Dir(clash), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, runtime := range [][]string{{"-m", "main"}, {"--disable-vm", "-m", "main"}} {
		run := func() string {
			cmd := exec.Command(bin, runtime...)
			cmd.Dir = app
			out, _ := cmd.CombinedOutput()
			return string(out)
		}

		before := []string{run(), run()}
		if err := os.WriteFile(clash, []byte(appCodec), 0o644); err != nil {
			t.Fatal(err)
		}
		during := []string{run(), run()}
		if err := os.Remove(clash); err != nil {
			t.Fatal(err)
		}
		after := run()

		if before[0] != "PACKAGEPACKAGE\n" || before[1] != before[0] || after != before[0] {
			t.Errorf("%v without the clash: %q, then %q", runtime, before, after)
		}
		for _, out := range during {
			if !strings.Contains(out, `module "auth.codec" resolves to two different files`) {
				t.Errorf("%v with the clash: %q", runtime, out)
			}
		}
	}
}

func TestPackageFirst_TypesComeFromTheFileTheImporterChose(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	root := writeProject(t, map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n",
		"auth/src/codec.gb": "module auth.codec;\nexport type Id = int;\nexport class Key { string kind = \"package\"; }\n",
		"auth/src/keys.gb": "module auth.keys;\nimport auth.codec;\nexport type Ident = codec.Id;\nexport type Same = codec.Key;\n" +
			"export class Strong extends codec.Key { func describe(): string { return this.kind; } }\nexport func make(): codec.Key { return codec.Key(); }\n",
		"app/geblang.yaml":      pathManifest,
		"app/src/auth/codec.gb": "module auth.codec;\nexport type Id = string;\nexport class Key { int size = 1; }\n",
		"app/src/main.gb": "module main;\nimport io;\nimport auth.keys;\nfunc next(keys.Ident id): keys.Ident { return id + 1; }\n" +
			"export func main(): void { io.println(\"${next(3)} ${keys.make().kind} ${keys.Strong().kind} ${keys.Strong().describe()} ${keys.Same().kind}\"); }\n",
	})
	app := filepath.Join(root, "app")

	lanes := laneOutputs(t, bin, app)
	checked, checkErr := exec.Command(bin, "check", app).CombinedOutput()

	for lane, got := range lanes {
		if got != "4 package package package package\n" {
			t.Errorf("%s: got %q", lane, got)
		}
	}
	if checkErr != nil {
		t.Errorf("check: %v\n%s", checkErr, checked)
	}
}

func TestResolveCommand_LabelsAMatchInTheImportersOwnPackage(t *testing.T) {
	root := writeProject(t, map[string]string{
		"auth/geblang.yaml": "name: auth\nsource: src\n", "auth/src/codec.gb": packageCodec, "auth/src/totp.gb": totpSource,
		"app/geblang.yaml": pathManifest, "app/src/auth/codec.gb": appCodec, "app/src/main.gb": printsTotp,
	})
	from, entry := filepath.Join(root, "auth", "src", "totp.gb"), filepath.Join(root, "app", "src", "main.gb")
	var out, diagnostic bytes.Buffer

	code := resolveCommand([]string{"--explain", "--strict", "--from", from, "--entry", entry, "auth.codec"}, &out, &diagnostic)

	own := filepath.Join(root, "auth", "src", "codec.gb")
	if code != 1 || !strings.Contains(out.String(), "selected: "+own+" (own package)\n") || !strings.Contains(out.String(), "shadowed: "+filepath.Join(root, "app", "src", "auth", "codec.gb")+" (search path)\n") || !strings.HasSuffix(out.String(), "\n"+own+"\n") {
		t.Fatalf("code %d, output:\n%s\ndiagnostics: %s", code, &out, &diagnostic)
	}
}
