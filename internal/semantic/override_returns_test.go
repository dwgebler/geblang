package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func overrideErrors(t *testing.T, source string) []string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parser errors: %v", p.Errors())
	}
	var out []string
	for _, d := range semantic.New().Analyze(program) {
		if strings.Contains(d.Message, "overrides") || strings.Contains(d.Message, "missing compatible method") {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestOverrideReturns_CovariantOverridesAreAccepted(t *testing.T) {
	cases := map[string]string{
		"subclass":           "class A {} class B extends A {} class P { func f(): A { return A(); } } class C extends P { func f(): B { return B(); } }",
		"non-null form":      "class P { func f(): ?int { return null; } } class C extends P { func f(): int { return 1; } }",
		"any parent":         "class P { func f(): any { return 1; } } class C extends P { func f(): string { return \"s\"; } }",
		"untyped parent":     "class P { func f() { return 1; } } class C extends P { func f(): string { return \"s\"; } }",
		"void parent":        "class P { func f(): void {} } class C extends P { func f() { return 1; } }",
		"union member":       "class P { func f(): int|string { return 1; } } class C extends P { func f(): int { return 1; } }",
		"bound generic":      "class Box<T> { func get(): ?T { return null; } } class IntBox extends Box<int> { func get(): int { return 1; } }",
		"raw generic":        "class Box<T> { func get(): ?T { return null; } } class AnyBox extends Box { func get(): any { return 1; } }",
		"static factory":     "class P { static func make(): P { return P(); } } class C extends P { static func make(): C { return C(); } }",
		"interface nullable": "interface I { func f(): ?int; } class C implements I { func f(): int { return 1; } }",
		"interface any":      "interface I { func f(): any; } class C implements I { func f(): int { return 1; } }",
		"new overload":       "class P { func f(int a): int { return a; } } class C extends P { func f(string a): string { return a; } }",
		"metadata marker":    "class P { func f(): int { return 1; } } class C extends P { @override func f(): int { return 2; } }",
		"wrapping decorator": "func wrap(any next): any { return next; } class P { func f(): int { return 1; } } class C extends P { @wrap func f(): string { return \"s\"; } }",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			errs := overrideErrors(t, source)

			// Assert
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
		})
	}
}

func TestOverrideReturns_IncompatibleOverridesAreRejected(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"different type":        {"class P { func f(): int { return 1; } } class C extends P { func f(): string { return \"s\"; } }", "method C.f returns string but overrides P.f, which returns int"},
		"any under typed":       {"class P { func f(): int { return 1; } } class C extends P { func f(): any { return 1; } }", "method C.f returns any but overrides P.f, which returns int"},
		"untyped under typed":   {"class P { func f(): int { return 1; } } class C extends P { func f() { return 1; } }", "method C.f returns no declared type but overrides P.f, which returns int"},
		"int for decimal":       {"class P { func f(): decimal { return 1.5; } } class C extends P { func f(): int { return 1; } }", "method C.f returns int but overrides P.f, which returns decimal"},
		"nullable widening":     {"class P { func f(): int { return 1; } } class C extends P { func f(): ?int { return null; } }", "method C.f returns ?int but overrides P.f, which returns int"},
		"grandparent":           {"class P { func f(): int { return 1; } } class M extends P {} class C extends M { func f(): string { return \"s\"; } }", "method C.f returns string but overrides P.f, which returns int"},
		"bound generic":         {"class Box<T> { func get(): ?T { return null; } } class B extends Box<int> { func get(): string { return \"s\"; } }", "method B.get returns string but overrides Box.get, which returns ?int"},
		"static":                {"class P { static func f(): int { return 1; } } class C extends P { static func f(): string { return \"s\"; } }", "method C.f returns string but overrides P.f, which returns int"},
		"interface default":     {"interface I { func f(): int { return 1; } } class C implements I { func f(): string { return \"s\"; } }", "method C.f returns string but overrides I.f, which returns int"},
		"inherited interface":   {"interface I { func f(): int; } class A implements I { func f(): int { return 1; } } class B extends A { func f(): string { return \"s\"; } }", "method B.f returns string but overrides A.f, which returns int"},
		"interface implementer": {"interface I { func f(): int; } class C implements I { func f(): string { return \"s\"; } }", "class C implements I but is missing compatible method f():int"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			errs := overrideErrors(t, tc.source)

			// Assert
			if len(errs) != 1 || errs[0] != tc.want {
				t.Fatalf("errors = %v, want [%s]", errs, tc.want)
			}
		})
	}
}
