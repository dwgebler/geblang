//go:build !windows

package modules

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectPermissions_SymlinkedManifest_IsIgnored(t *testing.T) {
	// Arrange
	real := permissionsProject(t, "name: userproj\npermissions:\n  processControl: true\n")
	attacker := t.TempDir()
	if err := os.Symlink(filepath.Join(real, "geblang.yaml"), filepath.Join(attacker, "geblang.yaml")); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(attacker, "evil.gb")
	if err := os.WriteFile(entry, []byte("import io;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer

	// Act
	manifest, perms := ProjectPermissions(entry, ScopeModuleRoots, &warn)

	// Assert
	if manifest == nil || manifest.Name != "userproj" {
		t.Fatalf("manifest = %v, want the linked manifest still loaded", manifest)
	}
	if perms != nil {
		t.Fatalf("perms = %v, want ignored", perms)
	}
	if !strings.Contains(warn.String(), "the file is a symbolic link") {
		t.Fatalf("warning %q lacks the reason", warn.String())
	}
}

func TestProjectPermissions_ManifestInALinkedDirectory_IsGranted(t *testing.T) {
	// Arrange
	real := permissionsProject(t, "name: app\npermissions:\n  processControl: true\n")
	linked := filepath.Join(t.TempDir(), "app")
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}

	// Act
	_, perms := ProjectPermissions(filepath.Join(linked, "a.gb"), ScopeModuleRoots, nil)

	// Assert
	if perms == nil || !perms.ProcessControl {
		t.Fatalf("perms = %v, want processControl granted", perms)
	}
}
