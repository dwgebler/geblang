//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCollectResources_FollowsJunctionsAndRefusesOnesLeadingOut(t *testing.T) {
	project := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(project, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "assets", "a.txt"), []byte("in"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("out"), 0o644); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"static": filepath.Join(project, "assets"), "leak": outside} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(project, link), target).CombinedOutput(); err != nil {
			t.Fatalf("mklink /J: %v\n%s", err, out)
		}
	}

	inside, insideErr := collectResources(project, []resourceSpec{parseResourceSpec("static/a.txt")})
	_, leakErr := collectResources(project, []resourceSpec{parseResourceSpec("leak/secret.txt")})

	if insideErr != nil || string(inside["static/a.txt"]) != "in" {
		t.Errorf("in-project junction: %v, %v", keys(inside), insideErr)
	}
	if leakErr == nil || !strings.Contains(leakErr.Error(), "escapes the project directory") {
		t.Errorf("junction leading out: %v", leakErr)
	}
}
