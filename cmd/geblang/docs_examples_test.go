package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"geblang/internal/doctest"
)

type docRunner struct {
	bin      string
	contexts string
	root     string
}

func (r docRunner) project(t *testing.T, entry, code string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, entry), []byte(code+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func (r docRunner) exec(dir string, args ...string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, r.bin, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func exampleFlags(arg string) []string {
	flags, ok := doctest.MarkerArg(arg, "flags")
	if !ok {
		return nil
	}
	return strings.Split(flags, ",")
}

func (r docRunner) check(t *testing.T, entry, code string, files map[string]string) error {
	dir := r.project(t, entry, code, files)
	out, errOut, err := r.exec(dir, "check", "--strict", entry)
	if err != nil {
		return fmt.Errorf("geblang check --strict failed:\n%s%s", out, errOut)
	}
	return nil
}

func exampleEntry(ex doctest.Example) string {
	if entry, ok := doctest.MarkerArg(ex.Arg, "file"); ok {
		return entry
	}
	return "example.gb"
}

func (r docRunner) verifyRun(t *testing.T, ex doctest.Example) error {
	entry := exampleEntry(ex)
	if err := r.check(t, entry, ex.Code, ex.Files); err != nil {
		return err
	}
	want := strings.TrimRight(ex.Output, "\n")
	flags := exampleFlags(ex.Arg)
	for _, backend := range []struct {
		name string
		args []string
	}{{"VM", nil}, {"evaluator", []string{"--disable-vm"}}} {
		dir := r.project(t, entry, ex.Code, ex.Files)
		args := append(append(append([]string{"run"}, backend.args...), flags...), entry)
		out, errOut, err := r.exec(dir, args...)
		if err != nil {
			return fmt.Errorf("%s run failed: %v\n%s%s", backend.name, err, out, errOut)
		}
		if got := strings.TrimRight(out, "\n"); got != want {
			return fmt.Errorf("%s output differs from the output block at line %d\n--- want\n%s\n--- got\n%s", backend.name, ex.OutputLine, want, got)
		}
	}
	return nil
}

func (r docRunner) verifyFragment(t *testing.T, ex doctest.Example) error {
	name, _ := doctest.MarkerArg(ex.Arg, "context")
	raw, err := os.ReadFile(filepath.Join(r.contexts, name+".gb"))
	if err != nil {
		return fmt.Errorf("fragment context %q: %v", name, err)
	}
	program, ok := doctest.InsertFragment(string(raw), ex.Code)
	if !ok {
		return fmt.Errorf("fragment context %q has no /* doctest:fragment */ line", name)
	}
	return r.check(t, "example.gb", program, ex.Files)
}

func (r docRunner) verifyExcerpt(ex doctest.Example) error {
	src, _ := doctest.MarkerArg(ex.Arg, "src")
	path, region, _ := strings.Cut(src, "#")
	raw, err := os.ReadFile(filepath.Join(r.root, filepath.FromSlash(path)))
	if err != nil {
		return fmt.Errorf("excerpt source: %v", err)
	}
	want, ok := doctest.SourceRegion(string(raw), region)
	if !ok {
		return fmt.Errorf("%s has no doctest:region %s ... doctest:endregion", path, region)
	}
	if strings.TrimRight(ex.Code, "\n") != want {
		return fmt.Errorf("excerpt differs from %s#%s\n--- source\n%s", path, region, want)
	}
	return nil
}

func (r docRunner) verify(t *testing.T, ex doctest.Example) error {
	switch ex.Kind {
	case doctest.KindRun:
		return r.verifyRun(t, ex)
	case doctest.KindCheck:
		return r.check(t, exampleEntry(ex), ex.Code, ex.Files)
	case doctest.KindFile:
		if !ex.Geblang {
			return nil
		}
		return r.check(t, ex.Arg, ex.Code, ex.Files)
	case doctest.KindFragment:
		return r.verifyFragment(t, ex)
	case doctest.KindExcerpt:
		return r.verifyExcerpt(ex)
	}
	return nil
}

func (r docRunner) verifyChapter(t *testing.T, root, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(root, path)
	examples, problems := doctest.Examples(string(raw))
	for _, p := range problems {
		t.Errorf("%s:%d: %s", rel, p.Line, p.Msg)
	}
	for _, ex := range examples {
		if ex.Kind == "" || ex.Kind == doctest.KindSkip {
			continue
		}
		t.Run(fmt.Sprintf("%s:%d", rel, ex.Line), func(t *testing.T) {
			t.Parallel()
			if err := r.verify(t, ex); err != nil {
				t.Errorf("%s:%d: %v", rel, ex.Line, err)
			}
		})
	}
}

func TestUserDocExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("doc examples run the toolchain; skipped in -short mode")
	}
	root, err := filepath.Abs("../../docs/user")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	r := docRunner{bin: buildGeblangBinary(t, false), contexts: filepath.Join(root, "doctest"), root: repo}
	var chapters []string
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".md") {
			chapters = append(chapters, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range chapters {
		r.verifyChapter(t, root, path)
	}
}

func TestSkillExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("skill examples run the toolchain; skipped in -short mode")
	}
	root, err := filepath.Abs("../../.claude/skills/geblang")
	if err != nil {
		t.Fatal(err)
	}
	r := docRunner{bin: buildGeblangBinary(t, false), root: root}
	files, err := filepath.Glob(filepath.Join(root, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := filepath.Glob(filepath.Join(root, "references", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, refs...)
	if len(files) == 0 {
		t.Fatalf("no skill files under %s", root)
	}
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), doctest.StrictMarker) {
			rel, _ := filepath.Rel(root, path)
			t.Errorf("%s: skill files must carry %s", rel, doctest.StrictMarker)
		}
		r.verifyChapter(t, root, path)
	}
}

// manualPagePath mirrors cmd/docsite's naming: each path part drops its "NN-" prefix.
func manualPagePath(rel string) string {
	parts := strings.Split(filepath.ToSlash(strings.TrimSuffix(rel, ".md")), "/")
	for i, part := range parts {
		if idx := strings.Index(part, "-"); idx >= 0 && idx+1 < len(part) {
			parts[i] = part[idx+1:]
		}
	}
	return strings.Join(parts, "/") + ".html"
}

func TestSkillManualLinksResolve(t *testing.T) {
	manual, err := filepath.Abs("../../docs/user")
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]bool{}
	err = filepath.WalkDir(manual, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		rel, _ := filepath.Rel(manual, path)
		pages[manualPagePath(rel)] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	skill, err := filepath.Abs("../../.claude/skills/geblang")
	if err != nil {
		t.Fatal(err)
	}
	link := regexp.MustCompile(`https://geblang\.com/docs/([A-Za-z0-9_/.-]+\.html)`)
	err = filepath.WalkDir(skill, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".md") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(skill, path)
		for _, m := range link.FindAllStringSubmatch(string(raw), -1) {
			if !pages[m[1]] {
				t.Errorf("%s links %s, which no docs/user page produces", rel, m[0])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDocRunnerRejectsBrokenExamples(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the toolchain")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "src.gb"), []byte("/* doctest:region demo */\nlet x = 1;\n/* doctest:endregion */\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := docRunner{bin: buildGeblangBinary(t, false), root: repo}
	chapter := strings.Join([]string{
		"<!-- doctest:file shapes.gb -->", "```gb", "module shapes;", "export func area(int w, int h): int { return w * h; }", "```",
		"<!-- doctest:run -->", "```gb", "import io;", "import shapes;", "io.println(shapes.area(2, 3));", "```", "```text", "6", "```",
		"<!-- doctest:run -->", "```gb", "import io;", "io.println(2);", "```", "```text", "3", "```",
		"<!-- doctest:check -->", "```gb", "int x = \"text\";", "```",
		"<!-- doctest:excerpt src=src.gb#demo -->", "```gb", "let x = 2;", "```",
	}, "\n")
	examples, problems := doctest.Examples(chapter)
	if len(problems) != 0 || len(examples) != 5 {
		t.Fatalf("examples %d problems %v", len(examples), problems)
	}
	wantFailure := []bool{false, false, true, true, true}
	for i, ex := range examples {
		err := r.verify(t, ex)
		if (err != nil) != wantFailure[i] {
			t.Errorf("example at line %d: error %v, want failure %v", ex.Line, err, wantFailure[i])
		}
	}
}
