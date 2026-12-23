package modules

import (
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
)

func permissionsProject(t *testing.T, manifest string) string {
	t.Helper()
	root := t.TempDir()
	for _, dir := range []string{"src", "lib", "tests"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "geblang.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"src/a.gb", "lib/a.gb", "tests/a.gb", "a.gb"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte("import io;\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestProjectPermissions_EntryInsideModuleRoot_IsGranted(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npaths: [lib]\npermissions:\n  onnx: true\n")
	var warn bytes.Buffer

	// Act
	_, src := ProjectPermissions(filepath.Join(root, "src", "a.gb"), ScopeModuleRoots, &warn)
	_, lib := ProjectPermissions(filepath.Join(root, "lib", "a.gb"), ScopeModuleRoots, &warn)

	// Assert
	if src == nil || !src.Onnx || lib == nil || !lib.Onnx {
		t.Fatalf("src=%v lib=%v, want onnx granted to both", src, lib)
	}
	if warn.Len() != 0 {
		t.Fatalf("unexpected warning %q", warn.String())
	}
}

func TestProjectPermissions_EntryOutsideModuleRoots_WarnsOnceAndIgnores(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  processControl: true\n")
	var warn bytes.Buffer

	// Act
	manifest, first := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeModuleRoots, &warn)
	_, second := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeModuleRoots, &warn)

	// Assert
	if manifest == nil || first != nil || second != nil {
		t.Fatalf("manifest=%v first=%v second=%v, want manifest found and no grants", manifest, first, second)
	}
	if got := strings.Count(warn.String(), "warning: ignoring the permissions block of "+manifest.Path); got != 1 {
		t.Fatalf("warnings = %q, want exactly one naming the manifest", warn.String())
	}
	if !strings.Contains(warn.String(), "outside the project's module roots") {
		t.Fatalf("warning %q lacks the reason", warn.String())
	}
}

func TestProjectPermissions_ManifestDirIsTheRootWithoutSource(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\npermissions:\n  browser: true\n")

	// Act
	_, top := ProjectPermissions(filepath.Join(root, "a.gb"), ScopeModuleRoots, nil)
	_, nested := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeModuleRoots, nil)

	// Assert
	if top == nil || !top.Browser || nested == nil || !nested.Browser {
		t.Fatalf("top=%v nested=%v, want browser granted", top, nested)
	}
}

func TestProjectPermissions_SymlinkedEntryLeavingTheRoot_IsIgnored(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  onnx: true\n")
	link := filepath.Join(root, "src", "link.gb")
	if err := os.Symlink(filepath.Join(root, "tests", "a.gb"), link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	var warn bytes.Buffer

	// Act
	_, perms := ProjectPermissions(link, ScopeModuleRoots, &warn)

	// Assert
	if perms != nil {
		t.Fatalf("perms = %v, want ignored for an entry resolving outside the roots", perms)
	}
}

func TestProjectPermissions_ManifestWritableByOthers_IsIgnored(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("ownership and mode bits are not checked on Windows")
	}
	for _, mode := range []os.FileMode{0o666, 0o664, 0o646} {
		// Arrange
		root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  onnx: true\n")
		manifest := filepath.Join(root, "geblang.yaml")
		if err := os.Chmod(manifest, mode); err != nil {
			t.Fatal(err)
		}
		var warn bytes.Buffer

		// Act
		_, perms := ProjectPermissions(filepath.Join(root, "src", "a.gb"), ScopeModuleRoots, &warn)

		// Assert
		if perms != nil {
			t.Fatalf("mode %o: perms = %v, want ignored", mode, perms)
		}
		if !strings.Contains(warn.String(), "writable by other users") {
			t.Fatalf("mode %o: warning %q lacks the reason", mode, warn.String())
		}
	}
}

func TestProjectPermissions_NoPermissionsBlock_DoesNotWarn(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\n")
	var warn bytes.Buffer

	// Act
	manifest, perms := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeModuleRoots, &warn)

	// Assert
	if manifest == nil || perms != nil || warn.Len() != 0 {
		t.Fatalf("manifest=%v perms=%v warn=%q", manifest, perms, warn.String())
	}
}

func TestProjectPermissions_ManifestDirScope_GrantsEntriesOutsideModuleRoots(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  onnx: true\n")
	var warn bytes.Buffer

	// Act
	_, tests := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeManifestDir, &warn)
	_, top := ProjectPermissions(filepath.Join(root, "a.gb"), ScopeManifestDir, &warn)

	// Assert
	if tests == nil || !tests.Onnx || top == nil || !top.Onnx {
		t.Fatalf("tests=%v top=%v, want onnx granted under the manifest directory", tests, top)
	}
	if warn.Len() != 0 {
		t.Fatalf("unexpected warning %q", warn.String())
	}
}

func TestProjectPermissions_ManifestDirScope_StillChecksTheFileMode(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("ownership and mode bits are not checked on Windows")
	}
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  onnx: true\n")
	if err := os.Chmod(filepath.Join(root, "geblang.yaml"), 0o664); err != nil {
		t.Fatal(err)
	}

	// Act
	_, perms := ProjectPermissions(filepath.Join(root, "tests", "a.gb"), ScopeManifestDir, nil)

	// Assert
	if perms != nil {
		t.Fatalf("perms = %v, want ignored for a group-writable manifest", perms)
	}
}

func TestPermissionsDecision_ReportsTheReasonWithoutWarning(t *testing.T) {
	// Arrange
	root := permissionsProject(t, "name: app\nsource: src\npermissions:\n  onnx: true\n")
	manifest, err := NewResolver([]string{root}).FindManifest(root)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	perms, reason := PermissionsDecision(manifest, filepath.Join(root, "tests", "a.gb"), ScopeModuleRoots)
	granted, none := PermissionsDecision(manifest, filepath.Join(root, "src", "a.gb"), ScopeModuleRoots)

	// Assert
	if perms != nil || !strings.Contains(reason, "outside the project's module roots") {
		t.Fatalf("perms=%v reason=%q", perms, reason)
	}
	if granted == nil || !granted.Onnx || none != "" {
		t.Fatalf("granted=%v reason=%q", granted, none)
	}
}
