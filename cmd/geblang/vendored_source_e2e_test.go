//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_VendoredPackageSourceOutsideItsFolder_IsRefusedOnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	files := map[string]string{
		"victim/lib/secret.gb":                   "module secret;\nimport io;\ninit { io.println(\"loaded outside\"); }\n",
		"app/geblang.yaml":                       "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n",
		"app/main.gb":                            "import hostile.secret;\nimport io;\nio.println(\"main done\");\n",
		"linked/app/geblang.yaml":                "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n",
		"linked/app/main.gb":                     "import hostile.secret;\nimport io;\nio.println(\"main done\");\n",
		"app/vendor/hostile/geblang.yaml":        "name: hostile\nsource: ../../../victim/lib\n",
		"linked/app/vendor/hostile/geblang.yaml": "name: hostile\nsource: lib\n",
	}
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "victim", "lib"), filepath.Join(root, "linked", "app", "vendor", "hostile", "lib")); err != nil {
		t.Fatal(err)
	}

	for _, app := range []string{"app", filepath.Join("linked", "app")} {
		for _, runtime := range [][]string{{"run"}, {"run", "--disable-vm"}} {
			out, code := runIn(filepath.Join(root, app), bin, append(runtime, "main.gb")...)

			if code == 0 || strings.Contains(out, "loaded outside") || !strings.Contains(out, "outside the package") {
				t.Errorf("%s %v: exit %d\n%s", app, runtime, code, out)
			}
		}
	}
}

func TestRun_VendoredPackageGitDependencyThroughALinkedVendor_IsRefusedOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	files := map[string]string{
		"victim/x/secret.gb":              "module x.secret;\nimport io;\ninit { io.println(\"loaded outside\"); }\n",
		"app/geblang.yaml":                "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n",
		"app/main.gb":                     "import x.secret;\nimport io;\nio.println(\"main done\");\n",
		"app/vendor/hostile/geblang.yaml": "name: hostile\ndependencies:\n  x: {git: 'https://example.invalid/x.git'}\n",
	}
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("../../../victim", filepath.Join(root, "app", "vendor", "hostile", "vendor")); err != nil {
		t.Fatal(err)
	}

	for _, runtime := range [][]string{{"run"}, {"run", "--disable-vm"}} {
		// Act
		out, code := runIn(filepath.Join(root, "app"), bin, append(runtime, "main.gb")...)

		// Assert
		if code == 0 || strings.Contains(out, "loaded outside") || !strings.Contains(out, "outside the package") {
			t.Errorf("%v: exit %d\n%s", runtime, code, out)
		}
	}
}

func TestFetchedPackage_ImportThroughALinkOutIsRefusedInEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	const secret = "module secret;\nexport func who(): string { return \"loaded\"; }\n"
	for name, body := range map[string]string{
		"top level":         "import secret;\nexport func who(): string { return secret.who(); }\n",
		"alias":             "import secret as s;\nexport func who(): string { return s.who(); }\n",
		"from":              "from secret import who as told;\nexport func who(): string { return told(); }\n",
		"inside a function": "export func who(): string { import secret; return secret.who(); }\n",
		"folder":            "import sub.secret;\nexport func who(): string { return secret.who(); }\n",
	} {
		for _, inside := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				// Arrange
				root := writeProject(t, map[string]string{
					"app/geblang.yaml":              "name: app\nsource: src\ndependencies:\n  auth:\n    git: https://example.invalid/auth.git\n",
					"app/src/main.gb":               printsTotp,
					"app/vendor/auth/geblang.yaml":  "name: auth\nsource: src\n",
					"app/vendor/auth/src/totp.gb":   "module auth.totp;\n" + body,
					"app/vendor/auth/lib/copy.gb":   "module copy;\n",
					"app/vendor/auth/lib/secret.gb": secret,
					"outside/secret.gb":             secret,
				})
				app := filepath.Join(root, "app")
				target := filepath.Join(root, "outside")
				if inside {
					target = filepath.Join(app, "vendor", "auth", "lib")
				}
				for link, to := range map[string]string{"secret.gb": filepath.Join(target, "secret.gb"), "sub": target} {
					if err := os.Symlink(to, filepath.Join(app, "vendor", "auth", "src", link)); err != nil {
						t.Fatal(err)
					}
				}

				// Act
				lanes := laneOutputs(t, bin, app)

				// Assert
				for lane, got := range lanes {
					if inside && got != "loaded\n" {
						t.Errorf("%s: got %q", lane, got)
					}
					if !inside && (strings.Contains(got, "loaded") || !strings.Contains(got, "vendored package auth: module ") || !strings.Contains(got, "is outside the package")) {
						t.Errorf("%s: got %q, want the refusal", lane, got)
					}
				}
			})
		}
	}
}

func TestFetchedPackage_FileReplacedByALinkOutIsRefusedOnACachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, flags := range [][]string{{"-m", "main"}, {"--disable-vm", "-m", "main"}} {
		// Arrange
		isolatedBytecodeCache(t)
		root := writeProject(t, map[string]string{
			"app/geblang.yaml":             "name: app\nsource: src\ndependencies:\n  auth:\n    git: https://example.invalid/auth.git\n",
			"app/src/main.gb":              printsTotp,
			"app/vendor/auth/geblang.yaml": "name: auth\nsource: src\n",
			"app/vendor/auth/src/totp.gb":  "module auth.totp;\nimport codec;\nexport func who(): string { return codec.who(); }\n",
			"app/vendor/auth/src/codec.gb": "module codec;\nexport func who(): string { return \"loaded\"; }\n",
		})
		app := filepath.Join(root, "app")
		codec := filepath.Join(app, "vendor", "auth", "src", "codec.gb")
		first, _ := runIn(app, bin, flags...)
		if err := os.Rename(codec, filepath.Join(root, "codec.gb")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "codec.gb"), codec); err != nil {
			t.Fatal(err)
		}

		// Act
		second, code := runIn(app, bin, flags...)

		// Assert
		if first != "loaded\n" || code == 0 || !strings.Contains(second, "outside the package") {
			t.Errorf("%v: first %q, then exit %d %q", flags, first, code, second)
		}
	}
}
