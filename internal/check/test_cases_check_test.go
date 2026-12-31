package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckTestCases_UnusableTables_AreWarnings(t *testing.T) {
	src := `import test;
import helpers;

func withUser(callable f): callable { return f; }

class Base extends test.Test {
    func inherited(): list<any> { return [[1]]; }
}

class Rows extends Base {
    func rows(): list<any> { return [[1]]; }
    @test
    @cases("rows")
    func fine(int a): void { this.assertEquals(1, a); }
    @test
    @cases("Inherited")
    func fromParent(int a): void { this.assertEquals(1, a); }
    @test
    @tag("fast")
    func defaults(int a = 1): void { this.assertEquals(1, a); }
    @test
    @withUser
    func wrapped(int a): void { this.assertEquals(1, a); }
    @cases("rows")
    func neverRuns(int a): void { this.assertEquals(1, a); }
    @test
    @cases("row")
    func misspelled(int a): void { this.assertEquals(1, a); }
    @test
    @cases
    func unnamed(int a): void { this.assertEquals(1, a); }
    @test
    @cases("rows")
    @cases("inherited")
    func twice(int a): void { this.assertEquals(1, a); }
    @test
    func noRows(int a): void { this.assertEquals(1, a); }
}

class Elsewhere extends helpers.Shared {
    @test
    @cases("sharedRows")
    func unseen(int a): void { this.assertEquals(1, a); }
}
`
	want := []string{
		"@cases does nothing without @test",
		"class Rows has no method row",
		`@cases takes the name of one method, such as @cases("rows")`,
		`@cases takes the name of one method, such as @cases("rows")`,
		"test noRows takes parameters, so it needs rows from @cases",
	}
	dir := t.TempDir()

	opts := classCheckOpts(dir)
	opts.Lint = true

	_, diags := Source(filepath.Join(dir, "rows_test.gb"), src, opts)

	var got []string
	for _, d := range diags {
		if d.Rule == "test-cases" {
			if d.Severity != SeverityWarning {
				t.Errorf("want a warning: %+v", d)
			}
			got = append(got, d.Message)
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
