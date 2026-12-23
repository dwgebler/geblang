//go:build !windows

package modules_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func gitPackageWithLinks(t *testing.T, files map[string]string, links map[string]string) string {
	t.Helper()
	remote := t.TempDir()
	for name, body := range files {
		writeWorkspaceFile(t, remote, name, body)
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(remote, name)); err != nil {
			t.Fatal(err)
		}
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

func installHostile(t *testing.T, remote string) error {
	t.Helper()
	root := t.TempDir()
	writeWorkspaceFile(t, root, "geblang.yaml", "workspace:\n  members: [app]\n")
	writeWorkspaceFile(t, root, "app/geblang.yaml", "name: app\ndependencies:\n  hostile: {git: 'file://"+filepath.ToSlash(remote)+"'}\n")
	return modules.InstallWorkspace(root)
}

func TestWorkspace_VendoredPathDependencyThroughALink_IsRefused(t *testing.T) {
	victim := t.TempDir()
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: victim\n")
	remote := gitPackageWithLinks(t,
		map[string]string{"geblang.yaml": "name: hostile\ndependencies:\n  inner: {path: ./inner}\n"},
		map[string]string{"inner": victim})

	err := installHostile(t, remote)

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(victim, "geblang.lock")); statErr == nil {
		t.Fatal("install wrote a lockfile through the link")
	}
}

func TestWorkspace_VendoredPackageWithLinkedVendorOrLock_IsRefusedBeforeWriting(t *testing.T) {
	inner := gitPackage(t, map[string]string{"geblang.yaml": "name: inner\n"})
	victim := t.TempDir()
	writeWorkspaceFile(t, victim, "x/precious.txt", "keep")
	cases := map[string]map[string]string{
		"vendor":       {"vendor": victim},
		"geblang.lock": {"geblang.lock": filepath.Join(victim, "created.lock")},
	}
	for name, links := range cases {
		t.Run(name, func(t *testing.T) {
			remote := gitPackageWithLinks(t,
				map[string]string{"geblang.yaml": "name: hostile\ndependencies:\n  x: {git: 'file://" + filepath.ToSlash(inner) + "'}\n"},
				links)

			err := installHostile(t, remote)

			if err == nil || !strings.Contains(err.Error(), "is a link") {
				t.Fatalf("got %v, want the link refusal", err)
			}
			if data, readErr := os.ReadFile(filepath.Join(victim, "x", "precious.txt")); readErr != nil || string(data) != "keep" {
				t.Fatalf("file outside the package changed: %q %v", data, readErr)
			}
			if _, statErr := os.Stat(filepath.Join(victim, "created.lock")); statErr == nil {
				t.Fatal("install created a file through the lock link")
			}
		})
	}
}

func TestWorkspace_VendoredWorkspaceMemberThroughALink_IsRefused(t *testing.T) {
	victim := t.TempDir()
	writeWorkspaceFile(t, victim, "geblang.yaml", "name: inner\n")
	remote := gitPackageWithLinks(t,
		map[string]string{"geblang.yaml": "name: hostile\nworkspace:\n  members: [m]\ndependencies:\n  inner: {workspace: true}\n"},
		map[string]string{"m": victim})

	err := installHostile(t, remote)

	if err == nil || !strings.Contains(err.Error(), "outside the package") {
		t.Fatalf("got %v, want the outside-the-package refusal", err)
	}
	if _, statErr := os.Stat(filepath.Join(victim, "geblang.lock")); statErr == nil {
		t.Fatal("install wrote a lockfile through the link")
	}
}
