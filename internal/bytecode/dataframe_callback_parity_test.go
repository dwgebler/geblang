package bytecode_test

import "testing"

func TestDataFrameFilterFn_CallbackChangesAVariable_KeepsTheChange(t *testing.T) {
	lib := "module lib;\nimport dataframe;\nexport func rows(): any { return dataframe.fromDict({\"a\": [1, 2, 3]}); }\nexport func filter(any f): void { rows().filterFn(f); }\n"
	source := `import async; import io; import lib;
int n = 0;
func count(any row): bool { n = n + 1; return true; }
func nested(any row): bool { lib.rows().filterFn(count); n = n + 10; return true; }
func bad(any row): bool { n = n + 100; throw ValueError("no"); }
func run(any f): int { n = 0; try { lib.rows().filterFn(f); } catch (ValueError e) { n = n + 1000; } return n; }
io.println("${run(count)} ${run(nested)} ${run(bad)}");
io.println(await async.run(func(): int { return run(count); }));
n = 0; lib.filter(count); io.println(n);
`

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if want := "3 39 1100\n3\n3\n"; ev != want || vm != want {
		t.Fatalf("got evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
