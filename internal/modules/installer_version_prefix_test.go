package modules

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func setVersion(t *testing.T, f installFixture, version string) {
	t.Helper()
	manifest := "name: app\nversion: 0.0.0\ndependencies:\n  lib:\n    git: 'file://" + f.repo + "'\n    version: " + version + "\n"
	if err := os.WriteFile(f.manifest, []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestInstall_ExactVersion_LeadingVIsOptional(t *testing.T) {
	cases := []struct {
		name, tag, asked string
	}{
		{"asked with v, tagged without", "1.4.0", "v1.4.0"},
		{"asked without v, tagged with", "v1.4.0", "1.4.0"},
		{"asked as tagged", "v1.4.0", "v1.4.0"},
		{"pre-release", "1.4.0-rc.1", "v1.4.0-rc.1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Arrange
			f := newInstallFixture(t, "lib", "")
			tagged := commitFile(t, f.repo, "tagged")
			git(t, f.repo, "tag", "-a", c.tag, "-m", c.tag)
			commitFile(t, f.repo, "later")
			setVersion(t, f, c.asked)

			// Act
			first := Install(f.manifest, f.lock, false)
			lock, err := os.ReadFile(f.lock)
			again := Install(f.manifest, f.lock, false)

			// Assert
			if first != nil || err != nil || again != nil {
				t.Fatalf("install: %v, lock: %v, second install: %v", first, err, again)
			}
			if head := vendorHead(t, f, "lib"); head != tagged {
				t.Fatalf("vendored %s, want %s", head, tagged)
			}
			if !strings.Contains(string(lock), "version: "+c.asked+"\n") {
				t.Fatalf("lock does not keep the version as written:\n%s", lock)
			}
		})
	}
}

func TestInstall_BothSpellingsExist_UsesTheOneWritten(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	plain := commitFile(t, f.repo, "plain")
	git(t, f.repo, "tag", "1.4.0")
	prefixed := commitFile(t, f.repo, "prefixed")
	git(t, f.repo, "tag", "v1.4.0")
	want := map[string]string{"1.4.0": plain, "v1.4.0": prefixed}

	for version, commit := range want {
		// Act
		setVersion(t, f, version)
		err := Install(f.manifest, f.lock, false)

		// Assert
		if head := vendorHead(t, f, "lib"); err != nil || head != commit {
			t.Fatalf("%s: vendored %s, %v, want %s", version, head, err, commit)
		}
	}
}

func TestInstall_BranchNamedLikeAVersion_BeatsTheOtherTag(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	commitFile(t, f.repo, "tagged")
	git(t, f.repo, "tag", "v1.4")
	git(t, f.repo, "checkout", "-q", "-b", "1.4")
	branch := commitFile(t, f.repo, "branch")
	setVersion(t, f, `"1.4"`)

	// Act
	err := Install(f.manifest, f.lock, false)

	// Assert
	if head := vendorHead(t, f, "lib"); err != nil || head != branch {
		t.Fatalf("vendored %s, %v, want %s", head, err, branch)
	}
}

func TestInstallOne_VersionWithTheOtherSpelling_IsInstalled(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	tagged := commitFile(t, f.repo, "tagged")
	git(t, f.repo, "tag", "1.4.0")
	commitFile(t, f.repo, "later")

	// Act
	err := InstallOne(f.manifest, f.lock, "file://"+f.repo, "v1.4.0", "lib")

	// Assert
	if head := vendorHead(t, f, "lib"); err != nil || head != tagged {
		t.Fatalf("vendored %s, %v, want %s", head, err, tagged)
	}
}

func TestInstall_VersionWithNoTag_Fails(t *testing.T) {
	for _, version := range []string{"v9.9.9", "9.9.9", "vnext"} {
		// Arrange
		f := newInstallFixture(t, "lib", "")
		commitFile(t, f.repo, "tagged")
		git(t, f.repo, "tag", "1.4.0")
		git(t, f.repo, "tag", "next")
		setVersion(t, f, version)

		// Act
		err := Install(f.manifest, f.lock, false)

		// Assert
		if err == nil {
			t.Errorf("%s was installed", version)
		}
		if out, statErr := exec.Command("git", "-C", filepath.Join(f.project, "vendor", "lib"), "rev-parse", "HEAD").Output(); statErr == nil && len(out) > 0 {
			t.Errorf("%s left a checkout behind", version)
		}
	}
}

func TestInstall_OtherSpellingIsAlsoABranch_FailsInsteadOfInstallingTheBranch(t *testing.T) {
	// Arrange
	f := newInstallFixture(t, "lib", "")
	commitFile(t, f.repo, "tagged")
	git(t, f.repo, "tag", "v1.4.0")
	git(t, f.repo, "checkout", "-q", "-b", "v1.4.0")
	commitFile(t, f.repo, "branch moved on")
	setVersion(t, f, "1.4.0")

	// Act
	err := Install(f.manifest, f.lock, false)

	// Assert
	if err == nil {
		t.Fatalf("installed %s from an ambiguous name", vendorHead(t, f, "lib"))
	}
}
