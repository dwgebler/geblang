package check

import "testing"

func TestSource_TypeParameterNamedLikeAnAlias_ChecksTheParameter(t *testing.T) {
	const generic = "type Item = int;\nfunc wrap<Item>(Item v): list<Item> { return [v]; }\n"
	cases := []struct{ name, use, want string }{
		{"accepts any type argument", `list<string> l = wrap("a");`, ""},
		{"still checks the alias outside", `Item n = "s";`, "cannot assign string to Item n"},
		{"still checks the binding", `list<int> l = wrap("a");`, "no matching overload for wrap returning list<int>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diags := Source("main.gb", generic+tc.use, Options{})
			got := ""
			for _, d := range diags {
				got += d.Message
			}
			if got != tc.want {
				t.Errorf("diagnostics = %q, want %q", got, tc.want)
			}
		})
	}
}
