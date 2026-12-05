package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"geblang/internal/filelock"
	"geblang/internal/tmpenv"
)

const tempMakingTest = `import io;
import path;
import sys;
import test;

class TempMakingTest extends test.Test {
    @test
    func makesTempFiles(): void {
        let dir = io.tempDir("leak-*");
        io.writeText(path.join(dir, "x.txt"), "x");
        io.tempFile("leakf-*");
        io.println("tmp=" + sys.tmpdir());
        this.assertTrue(io.exists(dir));
    }
}
`

func writeTestFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func assertEmptyDir(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		names := []string{}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Fatalf("temp dir not cleaned: %v", names)
	}
}

func TestGeblangTestUsesAndRemovesPerRunTempRoot(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"a_test.gb": tempMakingTest,
		"b_test.gb": strings.Replace(tempMakingTest, "TempMakingTest", "OtherTempTest", 1),
	})
	lanes := map[string][]string{
		"vm":                 {"test", fixture},
		"evaluator":          {"test", "--runtime=evaluator", fixture},
		"parallel":           {"test", "--jobs", "2", fixture},
		"parallel evaluator": {"test", "--jobs", "2", "--runtime=evaluator", fixture},
	}
	for name, args := range lanes {
		t.Run(name, func(t *testing.T) {
			outer := t.TempDir()
			cmd := exec.Command(bin, args...)
			cmd.Env = tmpenv.With(os.Environ(), outer)
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "tests: total=2 failed=0") {
				t.Fatalf("%v\n%s", err, out)
			}
			for _, line := range strings.Split(string(out), "\n") {
				if tmp, ok := strings.CutPrefix(line, "tmp="); ok && !strings.HasPrefix(filepath.Base(tmp), testRootPrefix) {
					t.Fatalf("test saw temp dir %q, want a per-run root", tmp)
				}
			}
			assertEmptyDir(t, outer)
		})
	}
}

func TestGeblangTestRemovesTempRootOnFailureOrExit(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	failing := strings.Replace(tempMakingTest, "this.assertTrue(io.exists(dir));", "this.assertTrue(false);", 1)
	exiting := strings.Replace(tempMakingTest, "this.assertTrue(io.exists(dir));", "sys.exit(3);", 1)
	broken := tempMakingTest + "\nlet = ;\n"
	for name, source := range map[string]string{"failing": failing, "exiting": exiting, "broken": broken} {
		for _, runtime := range []string{"vm", "evaluator"} {
			t.Run(name+" "+runtime, func(t *testing.T) {
				fixture := writeTestFixture(t, map[string]string{"a_test.gb": source})
				outer := t.TempDir()
				cmd := exec.Command(bin, "test", "--runtime="+runtime, fixture)
				cmd.Env = tmpenv.With(os.Environ(), outer)
				if out, err := cmd.CombinedOutput(); err == nil {
					t.Fatalf("run passed:\n%s", out)
				}
				assertEmptyDir(t, outer)
			})
		}
	}
}

func makeTestRoot(t *testing.T, parent string, age time.Duration) string {
	t.Helper()
	root, err := os.MkdirTemp(parent, testRootPrefix)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(root, testRootLockName)
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Now().Add(-age)
	if err := os.Chtimes(lock, when, when); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestSweepAbandonedTestRoots(t *testing.T) {
	parent := t.TempDir()
	abandoned := makeTestRoot(t, parent, time.Hour)
	young := makeTestRoot(t, parent, time.Minute)
	running := makeTestRoot(t, parent, time.Hour)
	unlocked, err := os.MkdirTemp(parent, testRootPrefix)
	if err != nil {
		t.Fatal(err)
	}
	holder, err := os.Open(filepath.Join(running, testRootLockName))
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if ok, err := filelock.Lock(holder, true, false); !ok || err != nil {
		t.Fatalf("lock: %v %v", ok, err)
	}
	sweepAbandonedTestRoots(parent, time.Now())
	if exists(abandoned) {
		t.Fatal("abandoned root survived")
	}
	for _, kept := range []string{young, running, unlocked} {
		if !exists(kept) {
			t.Fatalf("%s was removed", filepath.Base(kept))
		}
	}
}
