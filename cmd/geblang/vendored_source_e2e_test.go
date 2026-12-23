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
