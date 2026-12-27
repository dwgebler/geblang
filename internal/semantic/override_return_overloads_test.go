package semantic_test

import "testing"

func TestOverrideReturns_ReturnOnlyOverloadsNeedOneMatchingParent(t *testing.T) {
	const parent = "class A {} class B {} class SubB extends B {} class P { func f(): A { return A(); } func f(): B { return B(); } } "
	for name, source := range map[string]string{
		"first overload":   parent + "class C extends P { func f(): A { return A(); } }",
		"second overload":  parent + "class C extends P { func f(): B { return B(); } }",
		"covariant second": parent + "class C extends P { func f(): SubB { return SubB(); } }",
		"both":             parent + "class C extends P { func f(): B { return B(); } func f(): A { return A(); } }",
		"interface":        "class A {} class B {} interface I { func f(): A; func f(): B; } class C implements I { func f(): A { return A(); } func f(): B { return B(); } }",
		"inherited both":   parent + "interface I { func f(): A; func f(): B; } class C extends P implements I { func g(): A { return A(); } }",
	} {
		errs := overrideErrors(t, source)

		if len(errs) != 0 {
			t.Fatalf("%s: unexpected errors %v", name, errs)
		}
	}
}

func TestOverrideReturns_ReturnOnlyOverloadsStillRejectAnUnrelatedReturn(t *testing.T) {
	for source, want := range map[string]string{
		"class A {} class B {} class P { func f(): A { return A(); } func f(): B { return B(); } } class C extends P { func f(): int { return 1; } }":                                                        "method C.f returns int but overrides P.f, which returns A",
		"class A {} class B {} interface I { func f(): A; func f(): B; } class C implements I { func f(): A { return A(); } }":                                                                               "class C implements I but is missing compatible method f():B",
		"class A {} class B {} class P { func f(): A { return A(); } func f(): B { return B(); } } interface I { func f(): A; func f(): B; } class C extends P implements I { func f(): A { return A(); } }": "class C implements I but is missing compatible method f():B",
	} {
		errs := overrideErrors(t, source)

		if len(errs) != 1 || errs[0] != want {
			t.Fatalf("errors %v, want [%s]", errs, want)
		}
	}
}
