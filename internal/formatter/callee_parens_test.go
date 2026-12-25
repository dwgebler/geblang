package formatter_test

import (
	"testing"

	"geblang/internal/formatter"
)

func TestFormatKeepsParensAroundHeldCallee(t *testing.T) {
	cases := []string{
		"(this.test)(value);\n",
		"let r = (p?.f)(4);\n",
		"let r = (P.sf)(2);\n",
		"let r = (a.b.c)(2, x: 3);\n",
		"let r = (p.f)(...xs);\n",
		"let r = (p.f)<int>(2);\n",
		"let r = (p.f)(_, 2);\n",
		"let r = (p.f)(1)(2);\n",
		"let r = (p.f)(1).g;\n",
		"let r = 5 |> (p.f)(2);\n",
		"let r = 5 |> (p.f);\n",
		"let r = [(p.f)(1), {\"k\": (p.f)(2)}];\n",
		"let r = \"${(p.f)(1)}\";\n",
		"func g(): void {\n    defer (p.f)(3);\n}\n",
		"let r = ((int v) => v * 2)(5);\n",
		"let r = (func(int v): int { return v; })(5);\n",
		"let r = ((int v) => v * 2).name;\n",
		"let r = ((int v) => (p.f)(v))(5);\n",
		"let r = (5 |> f)(2);\n",
		"let r = (5 |> f).size;\n",
		"let r = (x ?? p.f)(2);\n",
	}
	for _, src := range cases {
		for _, clean := range []bool{false, true} {
			out, err := formatter.FormatWithOptions([]byte(src), formatter.Options{Clean: clean})
			if err != nil {
				t.Fatalf("clean=%v %q: %v", clean, src, err)
			}
			if string(out) != src {
				t.Fatalf("clean=%v got %q, want %q", clean, out, src)
			}
		}
	}
}

func TestFormatCleanDropsParensAroundOtherSelectors(t *testing.T) {
	cases := map[string]string{
		"let r = (p.f);\n":         "let r = p.f;\n",
		"let r = (p.f).g(1);\n":    "let r = p.f.g(1);\n",
		"let r = (p.f)[0](1);\n":   "let r = p.f[0](1);\n",
		"let r = f((p.f), (x));\n": "let r = f(p.f, x);\n",
		"let r = (f)(1);\n":        "let r = f(1);\n",
	}
	for src, want := range cases {
		out, err := formatter.FormatWithOptions([]byte(src), formatter.Options{Clean: true})
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if string(out) != want {
			t.Fatalf("got %q, want %q", out, want)
		}
	}
}
