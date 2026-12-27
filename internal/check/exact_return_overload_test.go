package check

import "testing"

func TestSource_TiedFunctionOverloads_ExpectedTypeDecides(t *testing.T) {
	const declared = "class Base {}\nclass Left extends Base {}\nclass Right extends Base {}\n" +
		"func one(int a): Base { return Base(); }\nfunc one(int a): Left { return Left(); }\n" +
		"func two(int a): ?int { return 1; }\nfunc two(int a): int { return 1; }\n" +
		"func three(int a): Left { return Left(); }\nfunc three(int a): Right { return Right(); }\n"
	cases := []struct{ name, use, want string }{
		{"exact class", "Base x = one(1);", ""},
		{"exact class for a nullable type", "?Base x = one(1);", ""},
		{"exact nullable scalar", "?int x = two(1);", ""},
		{"exact scalar", "int x = two(1);", ""},
		{"equally close", "Base x = three(1);", "ambiguous overload for three returning Base"},
		{"any", "any x = one(1);", "ambiguous overload for one returning any"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, diags := Source("main.gb", declared+tc.use, Options{})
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
