package lexer_test

import (
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/token"
)

func TestStringEscapes_DecodeEveryDocumentedEscape(t *testing.T) {
	cases := map[string]string{
		`"\n"`:        "\n",
		`"\t"`:        "\t",
		`"\r"`:        "\r",
		`"\0"`:        "\x00",
		`"\a"`:        "\a",
		`"\b"`:        "\b",
		`"\f"`:        "\f",
		`"\v"`:        "\v",
		`"\e"`:        "\x1b",
		`"\\"`:        "\\",
		`"\""`:        `"`,
		`"\'"`:        "'",
		`"\$"`:        "$",
		`"a \${x} b"`: "a ${x} b",
	}
	for source, want := range cases {
		t.Run(source, func(t *testing.T) {
			tok := lexer.New(source).NextToken()

			if tok.Type != token.String || tok.Literal != want || tok.Interpolated {
				t.Fatalf("got %s %q interpolated=%v, want string %q", tok.Type, tok.Literal, tok.Interpolated, want)
			}
		})
	}
}

func TestStringEscapes_RejectUnknownEscapes(t *testing.T) {
	cases := map[string]string{
		`"a\x1b"`:      `unknown escape "\x"; write a code point as \u{HEX}, for example \u{1B} at 1:3`,
		`"\u0000"`:     `unknown escape "\u"; write a code point as \u{HEX}, for example \u{1B} at 1:2`,
		`"\d+"`:        `unknown escape "\d"; write a literal backslash as \\ or use a single-quoted string at 1:2`,
		`"ok ${1} \q"`: `unknown escape "\q"; write a literal backslash as \\ or use a single-quoted string at 1:10`,
		`"""\q"""`:     `unknown escape "\q"; write a literal backslash as \\ or use a single-quoted string at 1:4`,
	}
	for source, want := range cases {
		t.Run(source, func(t *testing.T) {
			l := lexer.New(source + ";")

			tok := l.NextToken()
			next := l.NextToken()

			if tok.Type != token.Illegal || tok.Literal != want {
				t.Fatalf("got %s %q, want illegal %q", tok.Type, tok.Literal, want)
			}
			if next.Type != token.Semicolon {
				t.Fatalf("lexing resumed at %s %q, want the token after the string", next.Type, next.Literal)
			}
		})
	}
}

func TestStringEscapes_SingleQuotedStringsStayRaw(t *testing.T) {
	tok := lexer.New(`'\d \x \$'`).NextToken()

	if tok.Type != token.String || tok.Literal != `\d \x \$` {
		t.Fatalf("got %s %q", tok.Type, tok.Literal)
	}
}

func TestIndexInterpolation_SkipsEscapedDollar(t *testing.T) {
	cases := map[string]int{
		`a ${x}`:     2,
		`\${x} ${y}`: 6,
		`\\${x}`:     2,
		`none \${x}`: -1,
	}
	for raw, want := range cases {
		if got := lexer.IndexInterpolation(raw); got != want {
			t.Errorf("IndexInterpolation(%q) = %d, want %d", raw, got, want)
		}
	}
}
