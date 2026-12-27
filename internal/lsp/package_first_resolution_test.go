package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditor_ResolvesAnImportAsTheRuntimesDo(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{
		"auth/geblang.yaml":     "name: auth\nsource: src\n",
		"auth/src/codec.gb":     "module auth.codec;\nexport func who(): string { return \"package\"; }\n",
		"app/geblang.yaml":      "name: app\nsource: src\ndependencies:\n  auth: {path: ../auth}\n",
		"app/src/auth/codec.gb": "module auth.codec;\nexport func other(): string { return \"app\"; }\n",
		"app/src/sub/near.gb":   "module sub.near;\nexport func who(): string { return \"beside\"; }\n",
		"near.gb":               "module near;\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := newTestServer()
	s.workspaceRoots = []string{root, filepath.Join(root, "app", "src")}
	for _, tc := range []struct{ file, source, want string }{
		{"auth/src/totp.gb", "import auth.codec;\nfunc f(): string { return codec.who(); }\n", "auth/src/codec.gb"},
		{"app/src/sub/user.gb", "import near;\nfunc f(): string { return near.who(); }\n", "app/src/sub/near.gb"},
	} {
		uri := pathToURI(filepath.Join(root, tc.file))
		s.docs[uri] = tc.source

		result := s.definition(TextDocumentPositionParams{TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 1, Character: strings.Index(strings.Split(tc.source, "\n")[1], "who") + 1}})
		diags := s.analyze(uri, tc.source)

		if location, ok := result.(Location); !ok || location.URI != pathToURI(filepath.Join(root, tc.want)) {
			t.Errorf("%s: definition %#v, want %s", tc.file, result, tc.want)
		}
		for _, d := range diags {
			if d.Severity == 1 {
				t.Errorf("%s: unexpected error %s", tc.file, d.Message)
			}
		}
	}
}

func TestEditor_ReportsAModuleNameWithTwoFiles(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, source := range map[string]string{"codec.gb": "module codec;\n", "sub/codec.gb": "module sub.codec;\n", "sub/user.gb": "module sub.user;\nimport codec;\n"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := newTestServer()
	s.workspaceRoots = []string{root}

	diags := s.analyze(pathToURI(filepath.Join(root, "main.gb")), "import sub.user;\nimport codec;\n")

	var clashes []Diagnostic
	for _, d := range diags {
		if strings.Contains(d.Message, "two different files") {
			clashes = append(clashes, d)
		}
	}
	if len(clashes) != 1 || clashes[0].Range.Start.Line != 1 || clashes[0].Severity != 1 {
		t.Fatalf("got %+v, want one error on the second import", diags)
	}
}
