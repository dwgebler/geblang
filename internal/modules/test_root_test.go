package modules_test

import (
	"path/filepath"
	"testing"

	"geblang/internal/modules"
)

func testRootPackage(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeWorkspaceFile(t, root, "geblang.yaml", "name: tally\nversion: 0.1.0\nsource: src\n")
	writeWorkspaceFile(t, root, "src/counter.gb", "module tally.counter;")
	writeWorkspaceFile(t, root, "tests/fixtures.gb", "module tally.tests.fixtures;")
	writeWorkspaceFile(t, root, "tests/support/db/init.gb", "module tally.tests.support.db;")
	writeWorkspaceFile(t, root, "tests/unit/counter_test.gb", "")
	return root
}

func TestResolve_TestRootFromInsideTests(t *testing.T) {
	root := testRootPackage(t)
	for _, start := range []string{"tests", "tests/unit"} {
		resolver := modules.NewResolver([]string{filepath.Join(root, start)})

		fixtures, fixturesErr := resolver.Resolve("tally.tests.fixtures")
		db, dbErr := resolver.Resolve("tally.tests.support.db")
		counter, counterErr := resolver.Resolve("tally.counter")

		if fixturesErr != nil || fixtures != filepath.Join(root, "tests", "fixtures.gb") {
			t.Errorf("from %s: fixtures = %q, %v", start, fixtures, fixturesErr)
		}
		if dbErr != nil || db != filepath.Join(root, "tests", "support", "db", "init.gb") {
			t.Errorf("from %s: support.db = %q, %v", start, db, dbErr)
		}
		if counterErr != nil || counter != filepath.Join(root, "src", "counter.gb") {
			t.Errorf("from %s: counter = %q, %v", start, counter, counterErr)
		}
	}
}

func TestResolve_TestRootHiddenOutsideTests(t *testing.T) {
	root := testRootPackage(t)
	for _, start := range []string{"", "src"} {
		resolver := modules.NewResolver([]string{filepath.Join(root, start)})

		path, err := resolver.Resolve("tally.tests.fixtures")

		if err == nil {
			t.Errorf("from %q: resolved %s, want no test root", start, path)
		}
	}
}

func TestResolve_TestRootNeedsTheTestsSegment(t *testing.T) {
	root := testRootPackage(t)
	resolver := modules.NewResolver([]string{filepath.Join(root, "tests")})

	path, err := resolver.Resolve("tally.fixtures")

	if err == nil {
		t.Fatalf("tally.fixtures resolved to %s; only tally.tests.* reaches tests/", path)
	}
}

func TestResolve_TestRootExcludesDependencies(t *testing.T) {
	root := t.TempDir()
	writeWorkspaceFile(t, root, "app/geblang.yaml", "name: app\nsource: src\ndependencies:\n  lib:\n    path: ../lib\n")
	writeWorkspaceFile(t, root, "app/tests/a_test.gb", "")
	writeWorkspaceFile(t, root, "lib/geblang.yaml", "name: lib\nsource: src\n")
	writeWorkspaceFile(t, root, "lib/tests/secret.gb", "module lib.tests.secret;")
	resolver := modules.NewResolver([]string{filepath.Join(root, "app", "tests")})

	path, err := resolver.Resolve("lib.tests.secret")

	if err == nil {
		t.Fatalf("a dependency's test helper resolved to %s", path)
	}
}

func TestExplain_ReportsTheTestRootOrigin(t *testing.T) {
	root := testRootPackage(t)
	resolver := modules.NewResolver([]string{filepath.Join(root, "tests")})

	report, err := resolver.Explain("tally.tests.fixtures")

	if err != nil || report.Path != filepath.Join(root, "tests", "fixtures.gb") {
		t.Fatalf("report %+v, error %v", report, err)
	}
	for _, candidate := range report.Candidates {
		if candidate.Path == report.Path && candidate.Origin != "tests of package tally" {
			t.Fatalf("selected candidate origin %q", candidate.Origin)
		}
	}
}
