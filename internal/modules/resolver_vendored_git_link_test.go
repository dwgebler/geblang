//go:build !windows

package modules_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

const hostileWithGitDependency = "name: hostile\ndependencies:\n  x: {git: 'https://example.invalid/x.git'}\n"

func TestResolver_VendoredGitDependencyThroughALinkedVendor_IsRefused(t *testing.T) {
	for _, relative := range []bool{false, true} {
		// Arrange
		app, victim := vendoredSourceLayout(t, hostileWithGitDependency)
		writeWorkspaceFile(t, victim, "x/secret.gb", "module x.secret;\n")
		target := victim
		if relative {
			target = "../../../victim"
		}
		if err := os.Symlink(target, filepath.Join(app, "vendor", "hostile", "vendor")); err != nil {
			t.Fatal(err)
		}

		// Act
		_, err := modules.NewResolver([]string{app}).Resolve("x.secret")

		// Assert
		if err == nil || !strings.Contains(err.Error(), "git dependency x") || !strings.Contains(err.Error(), "outside the package") {
			t.Fatalf("relative=%v: got %v, want the outside-the-package refusal", relative, err)
		}
	}
}

func TestResolver_VendoredGitDependencyLinkedOutside_IsRefused(t *testing.T) {
	// Arrange
	app, victim := vendoredSourceLayout(t, hostileWithGitDependency)
	writeWorkspaceFile(t, victim, "x/secret.gb", "module x.secret;\n")
	if err := os.MkdirAll(filepath.Join(app, "vendor", "hostile", "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(victim, "x"), filepath.Join(app, "vendor", "hostile", "vendor", "x")); err != nil {
		t.Fatal(err)
	}

	// Act
	_, err := modules.NewResolver([]string{app}).Resolve("x.secret")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
}

func TestResolver_VendoredGitDependencyInsideThePackage_Resolves(t *testing.T) {
	// Arrange
	app, _ := vendoredSourceLayout(t, hostileWithGitDependency)
	want := writeWorkspaceFile(t, app, "vendor/hostile/vendor/x/secret.gb", "module x.secret;\n")
	writeWorkspaceFile(t, app, "vendor/hostile/vendor/x/geblang.yaml", "name: x\n")

	// Act
	got, err := modules.NewResolver([]string{app}).Resolve("x.secret")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
