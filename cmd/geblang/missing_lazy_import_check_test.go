package main

import (
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

func missingImportsUnder(t *testing.T, path string) []string {
	t.Helper()
	var got []string
	for _, d := range checkErrors(t, path) {
		got = append(got, filepath.Base(d.File)+":"+strconv.Itoa(d.Line)+" "+d.Message)
	}
	return got
}

func missingImportFiles(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"main.gb":   "import io;\nimport helper;\nimport other;\nfunc own(): void { import gone; }\nio.println(helper.ok() + other.ok());\n",
		"other.gb":  "module other;\nimport helper;\nexport func ok(): string { return helper.ok(); }\n",
		"helper.gb": "module helper;\nexport func ok(): string { return \"ok\"; }\nexport func f(): void { import missing.plain; }\nexport class Base {\n    func m(): void { from missing.base import x; }\n}\nexport class Sub extends Base {\n    func n(): void { let c = func(): void { import missing.closure as c; }; }\n}\nfunc late(): void { import deep; deep.g(); }\n",
		"deep.gb":   "module deep;\nexport func g(): void {\n    try { import optional; } catch (Error e) {\n        import missing.fallback;\n    }\n    try { import missing.unhandled; } finally { }\n}\n",
	})
	return dir
}

func TestCheck_MissingImportInsideABody_IsReportedOnceWhereItIsWritten(t *testing.T) {
	dir := missingImportFiles(t)

	for _, path := range []string{filepath.Join(dir, "main.gb"), dir} {
		got := missingImportsUnder(t, path)

		want := map[string]int{}
		for at, module := range map[string]string{
			"main.gb:4": "gone", "helper.gb:3": "missing.plain", "helper.gb:5": "missing.base", "helper.gb:8": "missing.closure",
			"deep.gb:4": "missing.fallback", "deep.gb:6": "missing.unhandled",
		} {
			want[at+" cannot resolve import "+module+": cannot resolve module \""+module+"\""]++
		}
		counts := map[string]int{}
		for _, message := range got {
			counts[message]++
		}
		if !reflect.DeepEqual(counts, want) {
			t.Fatalf("%s: got %v, want %v", path, counts, want)
		}
	}
}

func TestRun_MissingImportInsideABodyThatIsNotCalled_StillRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	isolatedBytecodeCache(t)
	dir := missingImportFiles(t)

	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}, {"--disable-vm", "main.gb"}} {
		if out, code := runIn(dir, bin, args...); code != 0 || out != "okok\n" {
			t.Fatalf("%v: exit %d, output %q", args, code, out)
		}
	}
}
