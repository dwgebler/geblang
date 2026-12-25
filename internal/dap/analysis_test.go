package dap

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func debugModules(t *testing.T, main string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{
		"src.gb":    "module src;\nexport interface Mail { func subject(): string; }\nexport func twice(int v): int { return v * 2; }\n",
		"facade.gb": "module facade;\nimport src;\nexport type Mail = src.Mail;\n",
		"impls.gb":  "module impls;\nimport facade;\nexport class Welcome implements facade.Mail { func subject(): string { return \"welcome\"; } }\nexport func mk(): facade.Mail { return Welcome(); }\n",
		"main.gb":   main,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	s := &Server{
		w:            &out,
		breakpoints:  map[string]map[int]breakpointInfo{},
		sourcePaths:  map[string]string{},
		terminatedCh: make(chan error, 1),
		threads:      map[int]*threadInfo{},
		scriptPath:   filepath.Join(dir, "main.gb"),
		cwd:          dir,
	}
	s.runScript()
	err := <-s.terminatedCh
	return out.String(), err
}

func TestRunScriptAcceptsTypesOfImportedModules(t *testing.T) {
	out, err := debugModules(t, `import io;
import impls;
import facade;
import src;
class Own implements facade.Mail { func subject(): string { return "own"; } }
src.Mail own = Own();
io.println(impls.mk().subject() + " " + own.subject());
`)
	if err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, out)
	}
	if !strings.Contains(out, "welcome own") {
		t.Fatalf("program did not run:\n%s", out)
	}
}

func TestRunScriptRefusesWrongCallsOfImportedModules(t *testing.T) {
	out, err := debugModules(t, "import io;\nimport src;\nio.println(\"started\");\nio.println(src.twice(\"x\"));\n")
	if err == nil || !strings.Contains(out, "src.twice expects int for parameter 'v', got string") {
		t.Fatalf("wrong call not reported: %v\n%s", err, out)
	}
	if strings.Contains(out, "started") {
		t.Fatalf("program ran despite the error:\n%s", out)
	}
}
