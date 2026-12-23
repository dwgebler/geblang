package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const importedClassValueDonor = `module lib;

export class Base {
    static int count = 3;
    static func make(): Base { return Base(); }
}

export class Kid extends Base {}
`

func importedClassValueErrors(t *testing.T, src string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lib.gb"), []byte(importedClassValueDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.Message)
		}
	}
	return errs
}

func TestCheck_ImportedClassValueForInstance_IsRejected(t *testing.T) {
	// Arrange
	src := `import lib;
from lib import Base, Kid;

func takeBase(lib.Base b): string { return "b"; }
func takeErr(RuntimeError e): string { return "e"; }
func build(): Base { return Base; }

takeBase(lib.Base);
takeBase(Kid);
takeErr(RuntimeError);
lib.Base held = lib.Base;
`
	want := []string{
		"cannot return class from build returning Base",
		"takeBase expects lib.Base for parameter 'b', got class",
		"takeBase expects lib.Base for parameter 'b', got class",
		"takeErr expects RuntimeError for parameter 'e', got class",
		"cannot assign class to lib.Base held",
	}

	// Act
	errs := importedClassValueErrors(t, src)

	// Assert
	if strings.Join(errs, "\n") != strings.Join(want, "\n") {
		t.Fatalf("errors %q, want %q", errs, want)
	}
}

func TestCheck_ImportedClassValueUses_StayClean(t *testing.T) {
	// Arrange
	src := `import lib;
from lib import Base, Kid;

func takeAny(any v): string { return "a"; }
func takeErr(Error e): string { return e.message; }

takeAny(lib.Base);
takeAny(RuntimeError);
let cls = Base;
lib.Base made = cls();
lib.Base viaStatic = lib.Base.make();
let k = Kid;
k.count = 4;
Base.count = 5;
lib.Base.count = 6;
takeErr(RuntimeError("m"));
list<any> classes = [Base, lib.Kid, ValueError];
`

	// Act
	errs := importedClassValueErrors(t, src)

	// Assert
	if len(errs) != 0 {
		t.Fatalf("unexpected errors %q", errs)
	}
}
