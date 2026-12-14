package modules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, repo, content string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, "lib.gb"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "add", "lib.gb")
	git(t, repo, "commit", "-q", "-m", content)
	return git(t, repo, "rev-parse", "HEAD")
}

type installFixture struct {
	repo, project, manifest, lock string
}

func newInstallFixture(t *testing.T, depName, gitURL string) installFixture {
	t.Helper()
	root := t.TempDir()
	f := installFixture{repo: filepath.Join(root, "repo"), project: filepath.Join(root, "project")}
	f.manifest = filepath.Join(f.project, "geblang.yaml")
	f.lock = filepath.Join(f.project, "geblang.lock")
	for _, dir := range []string{f.repo, f.project} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(t, f.repo, "init", "-q")
	if gitURL == "" {
		gitURL = "file://" + f.repo
	}
	manifest := "name: app\nversion: 0.0.0\ndependencies:\n  " + depName + ":\n    git: '" + gitURL + "'\n"
	if err := os.WriteFile(f.manifest, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func vendorHead(t *testing.T, f installFixture, name string) string {
	t.Helper()
	return git(t, filepath.Join(f.project, "vendor", name), "rev-parse", "HEAD")
}

func TestInstall_LockedDependency_ChecksOutLockedCommitUntilUpdate(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	first := commitFile(t, f.repo, "first")
	if err := Install(f.manifest, f.lock, false); err != nil {
		t.Fatal(err)
	}
	second := commitFile(t, f.repo, "second")

	// Act
	if err := os.RemoveAll(filepath.Join(f.project, "vendor")); err != nil {
		t.Fatal(err)
	}
	reinstallErr := Install(f.manifest, f.lock, false)
	reinstalled := vendorHead(t, f, "lib")
	updateErr := Install(f.manifest, f.lock, true)
	updated := vendorHead(t, f, "lib")
	lock, lockErr := readLockFile(f.lock)

	// Assert
	if reinstallErr != nil || updateErr != nil || lockErr != nil {
		t.Fatalf("errors: %v %v %v", reinstallErr, updateErr, lockErr)
	}
	if reinstalled != first {
		t.Fatalf("reinstall checked out %s, want locked %s", reinstalled, first)
	}
	if updated != second || lock.Dependencies["lib"].Commit != second {
		t.Fatalf("--update: vendor %s lock %s, want %s", updated, lock.Dependencies["lib"].Commit, second)
	}
}

func TestInstall_VendorAtOtherCommit_IsResetToLockedCommit(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	first := commitFile(t, f.repo, "first")
	if err := Install(f.manifest, f.lock, false); err != nil {
		t.Fatal(err)
	}
	commitFile(t, f.repo, "second")
	vendor := filepath.Join(f.project, "vendor", "lib")
	git(t, vendor, "fetch", "-q", "--unshallow")
	git(t, vendor, "checkout", "-q", "--detach", "origin/HEAD")

	// Act
	err := Install(f.manifest, f.lock, false)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if head := vendorHead(t, f, "lib"); head != first {
		t.Fatalf("vendor at %s, want locked %s", head, first)
	}
}

func TestInstall_UnparsableLock_FailsWithoutTouchingVendor(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	commitFile(t, f.repo, "first")
	if err := os.WriteFile(f.lock, []byte("dependencies: [unterminated\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	err := Install(f.manifest, f.lock, false)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "not a valid lock file") {
		t.Fatalf("error = %v, want invalid lock file", err)
	}
	if _, statErr := os.Stat(filepath.Join(f.project, "vendor")); !os.IsNotExist(statErr) {
		t.Fatalf("vendor created despite invalid lock: %v", statErr)
	}
}

func TestInstall_LockCommitNotACommitID_Fails(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	commitFile(t, f.repo, "first")
	lock := "dependencies:\n  lib:\n    url: file://" + f.repo + "\n    commit: --upload-pack=x\n"
	if err := os.WriteFile(f.lock, []byte(lock), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	err := Install(f.manifest, f.lock, false)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "is not a commit id") {
		t.Fatalf("error = %v, want commit id rejection", err)
	}
}

func TestInstall_DependencyNameEscapingVendor_IsRejected(t *testing.T) {
	for _, name := range []string{"../outside", "..", ".hidden", "-x", "a/b"} {
		// Arrange
		f := newInstallFixture(t, "'"+name+"'", "")
		commitFile(t, f.repo, "first")
		outside := filepath.Join(f.project, "outside")
		if err := os.MkdirAll(outside, 0o755); err != nil {
			t.Fatal(err)
		}

		// Act
		err := Install(f.manifest, f.lock, false)

		// Assert
		if err == nil || !strings.Contains(err.Error(), "dependency name") {
			t.Fatalf("%q: error = %v, want name rejection", name, err)
		}
		if _, statErr := os.Stat(outside); statErr != nil {
			t.Fatalf("%q: directory outside vendor removed: %v", name, statErr)
		}
	}
}

func TestInstall_GitURLStartingWithDash_IsRejectedBeforeGitRuns(t *testing.T) {
	// Arrange
	marker := filepath.Join(t.TempDir(), "ran")
	f := newInstallFixture(t, "lib", "-oProxyCommand=sh:x")

	// Act
	err := Install(f.manifest, f.lock, false)
	oneErr := InstallOne(f.manifest, f.lock, "-oProxyCommand=touch "+marker+"/x", "", "other")

	// Assert
	if err == nil || !strings.Contains(err.Error(), "must not start with '-'") {
		t.Fatalf("Install error = %v", err)
	}
	if oneErr == nil || !strings.Contains(oneErr.Error(), "must not start with '-'") {
		t.Fatalf("InstallOne error = %v", oneErr)
	}
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Fatalf("git ran the URL as an option: %v", statErr)
	}
}
