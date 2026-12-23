//go:build windows

package modules_test

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestResolver_VendoredPathDependencyThroughAJunction_IsRefused(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: victim\nsource: lib\n")
	writeWorkspaceFile(t, victim, "lib/secret.gb", "module victim.secret;\n")
	app := filepath.Join(root, "app")
	writeWorkspaceFile(t, app, "geblang.yaml", "name: app\ndependencies:\n  hostile: {git: 'https://example.invalid/hostile.git'}\n")
	writeWorkspaceFile(t, app, "vendor/hostile/geblang.yaml", "name: hostile\ndependencies:\n  victim: {path: ./inner}\n")
	junction := filepath.Join(app, "vendor", "hostile", "inner")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, victim).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}

	_, err := modules.NewResolver([]string{app}).Resolve("victim.secret")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}
