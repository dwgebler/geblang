package modules_test

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestResolver_VendoredPathDependencyOutsideThePackage_IsRefused(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: victim\nsource: lib\n")
	writeWorkspaceFile(t, victim, "lib/secret.gb", "module victim.secret;\n")
	app := filepath.Join(root, "app")
	writeWorkspaceFile(t, app, "geblang.yaml", "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n")
	writeWorkspaceFile(t, app, "vendor/hostile/geblang.yaml", "name: hostile\ndependencies:\n  victim: {path: '"+filepath.ToSlash(victim)+"'}\n")

	_, err := modules.NewResolver([]string{app}).Resolve("victim.secret")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}

func vendoredSourceLayout(t *testing.T, hostileManifest string) (app, victim string) {
	t.Helper()
	root := t.TempDir()
	victim = filepath.Join(root, "victim")
	writeWorkspaceFile(t, victim, "lib/secret.gb", "module secret;\n")
	app = filepath.Join(root, "app")
	writeWorkspaceFile(t, app, "geblang.yaml", "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n")
	writeWorkspaceFile(t, app, "vendor/hostile/geblang.yaml", hostileManifest)
	return app, victim
}

func TestResolver_VendoredSourceLeavingThePackage_IsRefused(t *testing.T) {
	for _, field := range []string{"source: ../../../victim/lib\n", "paths: [../../../victim/lib]\n"} {
		app, _ := vendoredSourceLayout(t, "name: hostile\n"+field)

		_, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

		if err == nil || !strings.Contains(err.Error(), "outside the package") {
			t.Fatalf("%q: got %v, want the outside-the-package refusal", field, err)
		}
	}
}

func TestResolver_VendoredAbsoluteSource_StaysInsideThePackage(t *testing.T) {
	app, victim := vendoredSourceLayout(t, "")
	writeWorkspaceFile(t, app, "vendor/hostile/geblang.yaml", "name: hostile\nsource: '"+filepath.ToSlash(filepath.Join(victim, "lib"))+"'\n")

	path, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

	if err == nil {
		t.Fatalf("resolved %s, want no module outside the package", path)
	}
}

func TestResolver_VendoredSourceInsideThePackage_Resolves(t *testing.T) {
	app, _ := vendoredSourceLayout(t, "name: hostile\nsource: src\n")
	writeWorkspaceFile(t, app, "vendor/hostile/src/secret.gb", "module secret;\n")

	path, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

	if err != nil || path != filepath.Join(app, "vendor", "hostile", "src", "secret.gb") {
		t.Fatalf("got %q, %v", path, err)
	}
}
