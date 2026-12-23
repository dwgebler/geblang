//go:build !windows

package modules_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestResolver_VendoredSourceThroughALink_IsRefused(t *testing.T) {
	app, victim := vendoredSourceLayout(t, "name: hostile\nsource: lib\n")
	if err := os.Symlink(filepath.Join(victim, "lib"), filepath.Join(app, "vendor", "hostile", "lib")); err != nil {
		t.Fatal(err)
	}

	_, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}

func TestResolver_VendoredModuleFileLinkedOutside_IsRefused(t *testing.T) {
	app, victim := vendoredSourceLayout(t, "name: hostile\nsource: src\n")
	writeWorkspaceFile(t, app, "vendor/hostile/src/other.gb", "module other;\n")
	if err := os.Symlink(filepath.Join(victim, "lib", "secret.gb"), filepath.Join(app, "vendor", "hostile", "src", "secret.gb")); err != nil {
		t.Fatal(err)
	}

	_, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}

func TestResolver_VendoredModuleFileLinkedInside_Resolves(t *testing.T) {
	app, _ := vendoredSourceLayout(t, "name: hostile\nsource: src\n")
	writeWorkspaceFile(t, app, "vendor/hostile/src/real.gb", "module real;\n")
	if err := os.Symlink("real.gb", filepath.Join(app, "vendor", "hostile", "src", "secret.gb")); err != nil {
		t.Fatal(err)
	}

	_, err := modules.NewResolver([]string{app}).Resolve("hostile.secret")

	if err != nil {
		t.Fatal(err)
	}
}

func TestResolver_VendoredWorkspaceMemberThroughALink_IsRefused(t *testing.T) {
	app, victim := vendoredSourceLayout(t, "name: hostile\nworkspace:\n  members: [m]\ndependencies:\n  inner: {workspace: true}\n")
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: inner\nsource: lib\n")
	if err := os.Symlink(victim, filepath.Join(app, "vendor", "hostile", "m")); err != nil {
		t.Fatal(err)
	}

	_, err := modules.NewResolver([]string{app}).Resolve("inner.secret")

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}
