package native

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func TestBuiltInObjectKinds_AreReservedCanonicalNames(t *testing.T) {
	literal := regexp.MustCompile(`NativeObject\{[^}]*Kind: *"([^".]+)"`)
	constant := regexp.MustCompile(`(?m)\b\w*Kind\s*=\s*"([^".]+)"`)
	seen := 0

	err := filepath.WalkDir("..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		matches := literal.FindAllSubmatch(source, -1)
		if strings.Contains(string(source), "NativeObject{") {
			matches = append(matches, constant.FindAllSubmatch(source, -1)...)
		}
		for _, match := range matches {
			seen++
			if name := string(match[1]); !runtime.IsLanguageTypeName(name) {
				t.Errorf("%s: built-in object kind %q is not in runtime.languageTypeNames", path, name)
			}
		}
		return nil
	})

	if err != nil {
		t.Fatal(err)
	}
	if seen < 25 {
		t.Fatalf("found only %d built-in object kinds; the scan no longer matches the source", seen)
	}
	for _, kind := range HandleKinds {
		if !runtime.IsLanguageTypeName(kind.Name) {
			t.Errorf("handle kind %q is not reserved", kind.Name)
		}
	}
}
