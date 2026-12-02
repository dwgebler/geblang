package formatter_test

import "testing"

func TestFormatKeepsConstDestructuring(t *testing.T) {
	cases := []string{
		"const [a, b] = [1, 2];\n",
		"const {x, y} = d;\n",
		"const p, q = 1, 2;\n",
		"let [c, d] = [3, 4];\n",
	}
	for _, src := range cases {
		got := roundtrip(t, src)
		parseOK(t, got)
		if got != src {
			t.Fatalf("got %q, want %q", got, src)
		}
	}
}
