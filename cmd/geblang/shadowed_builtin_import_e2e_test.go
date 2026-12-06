package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShadowedBuiltinImportErrorsNameTheShadowedFile(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml":   "name: shadowprobe\nsource: src\n",
		"src/browser.gb": "module browser;\n\nexport func hi(): string {\n    return \"hi\";\n}\n",
		"src/main.gb":    "import browser;\nimport io;\nio.println(browser.hi());\n",
		"src/from.gb":    "from browser import hi;\nimport io;\nio.println(hi());\n",
		"src/relay.gb":   "module relay;\nimport browser;\n\nexport func greet(): string {\n    return browser.hi();\n}\n",
		"src/nested.gb":  "import relay;\nimport io;\nio.println(relay.greet());\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	note := " (" + filepath.Join("src", "browser.gb") + " is shadowed by the built-in browser module; rename it)\n"
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"run", "src/main.gb"}, "line 3:20: browser has no exported member hi" + note},
		{[]string{"run", "src/main.gb"}, "line 3:20: browser has no exported member hi" + note},
		{[]string{"--disable-vm", "src/main.gb"}, "line 3:20: browser has no exported member hi" + note},
		{[]string{"run", "src/from.gb"}, "line 1:21: browser has no exported member hi" + note},
		{[]string{"--disable-vm", "src/from.gb"}, "line 1:21: browser has no exported member hi" + note},
		{[]string{"run", "src/nested.gb"}, "src/relay.gb:5:20: browser has no exported member hi" + note},
		{[]string{"--disable-vm", "src/nested.gb"}, "src/relay.gb:5:20: browser has no exported member hi" + note},
		{[]string{"check", "src/main.gb"}, "src/main.gb:3:20: error[import]: browser has no exported member hi" + note},
	} {
		cmd := exec.Command(bin, tc.args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(output), tc.want) {
			t.Fatalf("%v: want failure containing %q, got %v\n%s", tc.args, tc.want, err, output)
		}
	}
}

func TestResolveExplainListsTheFileAReservedBuiltinShadows(t *testing.T) {
	root := t.TempDir()
	shadow := filepath.Join(root, "browser.gb")
	if err := os.WriteFile(shadow, []byte("module browser;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, diagnostic bytes.Buffer
	code := resolveCommand([]string{"--from", root, "--explain", "browser"}, &out, &diagnostic)
	if code != 0 || !strings.Contains(out.String(), "shadowed: "+shadow+" (project file hidden by the reserved built-in)") || !strings.Contains(out.String(), "builtin: browser") {
		t.Fatalf("code %d, output %s, diagnostics %s", code, &out, &diagnostic)
	}
	out.Reset()
	if code := resolveCommand([]string{"--from", root, "--explain", "json"}, &out, &diagnostic); code != 0 || strings.Contains(out.String(), "shadowed:") {
		t.Fatalf("code %d, output %s", code, &out)
	}
}
