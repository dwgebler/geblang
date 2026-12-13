package check

import (
	"strings"
	"testing"
)

func TestUndefinedFunctionDiagnosticsRemainDistinctWithoutCompilerDuplicates(t *testing.T) {
	_, diagnostics := Source("example.gb", "firstMissing();\nsecondMissing();", Options{})
	seen := map[string]int{}
	for _, d := range diagnostics {
		if d.Severity != SeverityError {
			continue
		}
		if strings.Contains(d.Message, "unknown bytecode function") {
			t.Errorf("compiler duplicate: %+v", d)
		}
		if strings.Contains(d.Message, "firstMissing") {
			seen["first"]++
			if d.Line != 1 || d.Column != 1 {
				t.Errorf("missing first location: %+v", d)
			}
		}
		if strings.Contains(d.Message, "secondMissing") {
			seen["second"]++
			if d.Line != 2 || d.Column != 1 {
				t.Errorf("missing second location: %+v", d)
			}
		}
	}
	if seen["first"] != 1 || seen["second"] != 1 {
		t.Fatalf("want each independent error once: %+v", diagnostics)
	}
}

func TestNestedArgumentMismatchNamesRejectingFunction(t *testing.T) {
	source := "func f(int value): void {}\nfunc h(): string { return \"x\"; }\nf(h());"
	_, diagnostics := Source("example.gb", source, Options{})
	found := false
	for _, d := range diagnostics {
		if strings.Contains(d.Message, "no matching overload for h") {
			t.Fatalf("wrong callee: %+v", d)
		}
		if strings.Contains(d.Message, "f expects int") && strings.Contains(d.Message, "got string") && d.Line == 3 && d.Column == 3 {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing outer mismatch and argument position: %+v", diagnostics)
	}
}

func TestPrimitiveCallbackArgumentsAreCheckedWhenKnown(t *testing.T) {
	cases := []struct {
		name, source string
		bad          bool
	}{
		{"reversed reduce", `[1,2].reduce(0,func(int a,int b): int {return a+b;});`, true},
		{"callback arity", `[1,2].map(func(int a,int b): int {return a+b;});`, true},
		{"callback parameter", `[1,2].map(func(string value): string {return value;});`, true},
		{"predicate return", `[1,2].filter(func(int value): int {return value;});`, true},
		{"index predicate return", `[1,2].indexBy(func(int value): int {return value;});`, true},
		{"search predicate return", `[1,2].search(func(int value): int {return value;});`, true},
		{"search value", `[1,2].search(1);`, false},
		{"search predicate", `[1,2].search(func(int value): bool {return value==1;});`, false},
		{"valid reduce", `[1,2].reduce(func(int a,int b): int {return a+b;},0);`, false},
		{"named then positional invalid callback", `[1,2].reduce(initial:0,func(string a,string b): string {return a+b;});`, true},
		{"named then positional valid callback", `[1,2].reduce(initial:0,func(int a,int b): int {return a+b;});`, false},
		{"named then positional invalid accumulator", `[1,2].reduce(initial:"x",func(int a,int b): int {return a+b;});`, true},
		{"dynamic callback", `func apply(any callback): any {return [1,2].map(callback);}`, false},
		{"dynamic parameter", `[1,2].map(func(any value): any {return value as string;});`, false},
		{"valid comparator", `[1,2].sorted(func(int a,int b): int {return a-b;});`, false},
		{"invalid comparator", `[1,2].sort(func(int a,int b): string {return "x";});`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ds := Source("example.gb", tc.source, Options{CrossModule: true})
			bad := false
			for _, d := range ds {
				if d.Severity == SeverityError {
					bad = true
				}
			}
			if bad != tc.bad {
				t.Fatalf("bad=%v, want %v: %+v", bad, tc.bad, ds)
			}
		})
	}
}

func TestNestedUndefinedFunctionHasOneLocatedDiagnostic(t *testing.T) {
	_, ds := Source("example.gb", "func outer(any value): void {}\nouter(\n    notAThing()\n);", Options{})
	errors := 0
	for _, d := range ds {
		if d.Severity != SeverityError {
			continue
		}
		errors++
		if d.Line != 3 || d.Column != 5 || d.Message != `unknown function "notAThing"` {
			t.Errorf("diagnostic=%+v", d)
		}
	}
	if errors != 1 {
		t.Fatalf("want one source-located error: %+v", ds)
	}
}

func TestUnionLiteralContextRejectsAmbiguityAndFloatOverflow(t *testing.T) {
	cases := []struct{ name, source, message string }{
		{"ambiguous", `func f(float|decimal value): void {} f(1);`, "f"},
		{"ambiguous integer variable", `func f(float|decimal value): void {} let n=1; f(n);`, "f"},
		{"float overflow", `func f(float|string value): void {} f(1` + strings.Repeat("0", 400) + `);`, "too large for float"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ds := Source("example.gb", tc.source, Options{})
			for _, d := range ds {
				if d.Severity == SeverityError && strings.Contains(d.Message, tc.message) {
					return
				}
			}
			t.Fatalf("missing rejection %q: %+v", tc.message, ds)
		})
	}
}

func TestAsyncCallCanInitializeTypedTaskWithoutLosingArgumentChecks(t *testing.T) {
	for _, bad := range []bool{false, true} {
		arg := "1"
		if bad {
			arg = `"wrong"`
		}
		source := `async func work(int value): int {return value;} Task<int> task = work(` + arg + `);`
		_, ds := Source("example.gb", source, Options{})
		found := false
		for _, d := range ds {
			if d.Severity == SeverityError {
				found = true
			}
		}
		if found != bad {
			t.Errorf("argument invalid=%v: diagnostics=%+v", bad, ds)
		}
	}
	for _, tc := range []struct {
		source string
		bad    bool
	}{
		{`async func work(): dict<string,any> {return {"status":200};} Task<dict<string,any>> task=work();`, false},
		{`async func work(): generator<int> {yield 1;} Task<int> task=work();`, true},
		{`async func work(int v): int {return v;} int value = work(1);`, true},
		{`async func work(int v): int {return v;} async func work(string v): string {return v;} Task<string> task = work(1);`, true},
		{`async func work(int v): int {return v;} async func work(string v): string {return v;} Task<string> task = work("x");`, false},
		{`async func work(int v): int {return v;} Task task = work(1); any other = work(2);`, false},
	} {
		_, ds := Source("example.gb", tc.source, Options{})
		bad := false
		for _, d := range ds {
			bad = bad || d.Severity == SeverityError
		}
		if bad != tc.bad {
			t.Errorf("source=%q, want bad=%v: %+v", tc.source, tc.bad, ds)
		}
	}
}

func TestNativeArgumentsTypedByTypeParametersAreAccepted(t *testing.T) {
	for _, tc := range []struct {
		source string
		bad    bool
	}{
		{`import math; func gen<T>(T x): any { return math.abs(x); } gen<int>(-4);`, false},
		{`import math; class Box<T> { T v; func Box(T v) { this.v = v; } func mag(): any { return math.abs(this.v); } }`, false},
		{`import math; func gen<T>(T x): any { return math.abs("s"); }`, true},
		{`import math; let a = math.max("a", "b"); let b = math.clamp("m", "a", "k");`, false},
	} {
		_, ds := Source("example.gb", tc.source, Options{})
		bad := false
		for _, d := range ds {
			bad = bad || d.Severity == SeverityError
		}
		if bad != tc.bad {
			t.Errorf("source=%q, want bad=%v: %+v", tc.source, tc.bad, ds)
		}
	}
}
