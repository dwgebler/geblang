package modules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func gitPackage(t *testing.T, files map[string]string) string {
	t.Helper()
	remote := t.TempDir()
	for name, body := range files {
		writeWorkspaceFile(t, remote, name, body)
	}
	for _, args := range [][]string{
		{"init", "--initial-branch=main"},
		{"add", "."},
		{"-c", "user.name=Workspace Test", "-c", "user.email=workspace@example.invalid", "-c", "commit.gpgsign=false", "commit", "-m", "Add package"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = remote
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	return remote
}

func TestWorkspace_VendoredPathDependencyOutsideThePackage_IsRefused(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "victim")
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: victim\n")
	remote := gitPackage(t, map[string]string{
		"geblang.yaml": "name: hostile\ndependencies:\n  victim: {path: '" + filepath.ToSlash(victim) + "'}\n",
	})
	writeWorkspaceFile(t, root, "geblang.yaml", "workspace:\n  members: [app]\n")
	writeWorkspaceFile(t, root, "app/geblang.yaml", "name: app\ndependencies:\n  hostile: {git: 'file://"+filepath.ToSlash(remote)+"'}\n")

	err := modules.InstallWorkspace(root)

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(victim, "geblang.lock")); statErr == nil {
		t.Fatal("install wrote a lockfile outside the vendored package")
	}
}

func TestWorkspace_VendoredPathDependencyInsideThePackage_Installs(t *testing.T) {
	root := t.TempDir()
	remote := gitPackage(t, map[string]string{
		"geblang.yaml":       "name: outer\ndependencies:\n  inner: {path: ./inner}\n",
		"inner/geblang.yaml": "name: inner\n",
	})
	writeWorkspaceFile(t, root, "geblang.yaml", "workspace:\n  members: [app]\n")
	writeWorkspaceFile(t, root, "app/geblang.yaml", "name: app\ndependencies:\n  outer: {git: 'file://"+filepath.ToSlash(remote)+"'}\n")

	err := modules.InstallWorkspace(root)

	if err != nil {
		t.Fatal(err)
	}
}
