package native

import "testing"

func TestTestMethodSelected_AppliesGlobsCaseInsensitively(t *testing.T) {
	cases := []struct {
		methods, filters []string
		class, method    string
		want             bool
	}{
		{nil, nil, "UserTest", "login", true},
		{[]string{"LOG*"}, nil, "UserTest", "login", true},
		{[]string{"log"}, nil, "UserTest", "login", false},
		{nil, []string{"user*.login"}, "UserTest", "login", true},
		{nil, []string{"user*.logout"}, "UserTest", "login", false},
		{nil, []string{"usertest"}, "UserTest", "login", true},
		{nil, []string{"?ogin"}, "UserTest", "login", true},
		{[]string{"login"}, []string{"other*"}, "UserTest", "login", false},
	}
	for _, tc := range cases {
		// Act
		got := TestMethodSelected(tc.methods, tc.filters, tc.class, tc.method)

		// Assert
		if got != tc.want {
			t.Fatalf("methods %v filters %v on %s.%s: got %v, want %v", tc.methods, tc.filters, tc.class, tc.method, got, tc.want)
		}
	}
}

func TestTestClassMayMatch_OnlyRulesOutDottedFiltersForOtherClasses(t *testing.T) {
	// Act
	other := TestClassMayMatch([]string{"user*.login"}, "OrderTest")
	undotted := TestClassMayMatch([]string{"login"}, "OrderTest")

	// Assert
	if other || !undotted {
		t.Fatalf("dotted filter for another class: %v, undotted filter: %v", other, undotted)
	}
}

func TestValidateTestPattern_RejectsMalformedGlob(t *testing.T) {
	// Act
	err := ValidateTestPattern("[")

	// Assert
	if err == nil {
		t.Fatal("expected an error for an unterminated character class")
	}
}
