package formatter_test

import (
	"testing"

	"geblang/internal/formatter"
)

func TestFormatIsIdempotentForPostfixArgumentsAroundClosures(t *testing.T) {
	cases := []string{
		"f(\"x\", g(func(): void { h(); })[0]);\n",
		"f(\"x\", g(func(): void { h(); }).name);\n",
		"f(\"x\", g(func(): void { h(); }).first().name);\n",
		"f(\"x\", g(func(): void { h(); }) + 1);\n",
	}
	for _, src := range cases {
		once, err := formatter.Format([]byte(src))
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		twice, err := formatter.Format(once)
		if err != nil {
			t.Fatalf("%q second pass: %v", src, err)
		}
		if string(once) != string(twice) {
			t.Errorf("not idempotent for %q\n--- first\n%s--- second\n%s", src, once, twice)
		}
	}
}
