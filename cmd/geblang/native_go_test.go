package main

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"geblang/internal/gotool"
)

// setupWithoutGo asks for a Go that no computer has, so the result does not depend on the one running the test.
func setupWithoutGo(t *testing.T, answer string) (nativeGo, *bytes.Buffer, *int) {
	t.Helper()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(server.Close)
	t.Setenv(gotool.EnvPath, "")
	var out bytes.Buffer
	return nativeGo{
		required: "go1.999.0", dir: filepath.Join(t.TempDir(), "go"), url: server.URL + "/",
		in: strings.NewReader(answer), out: &out, interactive: true,
	}, &out, &requests
}

func TestNativeGo_Missing_DownloadsOnlyWithConsent(t *testing.T) {
	cases := map[string]struct {
		answer      string
		interactive bool
		flag        bool
		downloads   bool
	}{
		"accepted":              {"y\n", true, false, true},
		"accepted with Enter":   {"\n", true, false, true},
		"declined":              {"n\n", true, false, false},
		"unclear answer":        {"what\n", true, false, false},
		"input closed":          {"", true, false, false},
		"no terminal":           {"y\n", false, false, false},
		"no terminal, but flag": {"", false, true, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			setup, out, requests := setupWithoutGo(t, c.answer)
			setup.interactive, setup.allowInstall = c.interactive, c.flag

			tool, err := setup.locate()

			if tool != nil || !errors.Is(err, errGoMissing) {
				t.Fatalf("found %+v: %v", tool, err)
			}
			if (*requests > 0) != c.downloads {
				t.Fatalf("%d requests, want download %v", *requests, c.downloads)
			}
			for _, want := range []string{"Native builds need Go 1.999.0 or later.", "https://go.dev/doc/install", gotool.EnvPath} {
				if !strings.Contains(out.String(), want) {
					t.Fatalf("missing %q in:\n%s", want, out)
				}
			}
		})
	}
}

func TestNativeCheck_Missing_NeverAsksOrDownloads(t *testing.T) {
	setup, out, requests := setupWithoutGo(t, "y\n")
	var report bytes.Buffer

	code := runNativeCheck(setup, &report, true)

	if code != 1 || *requests != 0 || report.Len() != 0 {
		t.Fatalf("exit %d, %d requests, report %q", code, *requests, report.String())
	}
	if !strings.Contains(out.String(), "geblang build --native --install-go") || strings.Contains(out.String(), "[Y/n]") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestNativeGo_ChosenCommandUnusable_NamesTheSettingAndDoesNotInstall(t *testing.T) {
	setup, out, requests := setupWithoutGo(t, "y\n")
	missing := filepath.Join(t.TempDir(), "go")
	t.Setenv(gotool.EnvPath, missing)

	_, err := setup.locate()

	if !errors.Is(err, errGoMissing) || *requests != 0 {
		t.Fatalf("%d requests: %v", *requests, err)
	}
	if !strings.Contains(out.String(), missing+" does not exist") || !strings.Contains(out.String(), "GEBLANG_GO names that command") {
		t.Fatalf("output:\n%s", out)
	}
}

func TestGoInstallCommand_SuggestsOnlyAnInstalledPackageManager(t *testing.T) {
	cases := []struct {
		goos      string
		installed []string
		want      string
	}{
		{"windows", []string{"winget", "scoop"}, "winget install GoLang.Go"},
		{"windows", []string{"scoop"}, "scoop install go"},
		{"darwin", []string{"brew"}, "brew install go"},
		{"linux", []string{"snap"}, "sudo snap install go --classic"},
		{"linux", []string{"winget"}, ""},
		{"freebsd", []string{"brew"}, ""},
	}
	for _, c := range cases {
		got := goInstallCommand(c.goos, func(name string) (string, error) {
			if slices.Contains(c.installed, name) {
				return name, nil
			}
			return "", os.ErrNotExist
		})

		if got != c.want {
			t.Errorf("%s with %v: got %q, want %q", c.goos, c.installed, got, c.want)
		}
	}
}
