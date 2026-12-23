package formatter_test

import "testing"

func TestFormat_CommentInEmptyBody_StaysInside(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			"function body, inline block comment",
			"func ack(any id): void { /* no-op */ }\n",
			"func ack(any id): void { /* no-op */ }\n",
		},
		{
			"function body, two inline block comments",
			"func f(): void { /* a */   /* b */ }\n",
			"func f(): void { /* a */ /* b */ }\n",
		},
		{
			"function body, comment on its own line",
			"func f(): void {\n    /* own line */\n}\n",
			"func f(): void {\n    /* own line */\n}\n",
		},
		{
			"function body, line comment",
			"func f(): void {\n# todo\n}\n",
			"func f(): void {\n    # todo\n}\n",
		},
		{
			"function body, comment on the closing brace line",
			"func f(): void {\n    /* closing */ }\n",
			"func f(): void {\n    /* closing */\n}\n",
		},
		{
			"function body, multi-line block comment",
			"func f(): void { /* one\n   two */ }\n",
			"func f(): void { /* one\n   two */\n}\n",
		},
		{
			"closure passed as a call argument",
			"let r = stream(func(any h): void { /* never run */ }, {\"a\": 1});\n",
			"let r = stream(func(any h): void { /* never run */ }, {\"a\": 1});\n",
		},
		{
			"closure assigned to a variable",
			"let f = func(any h): void { /* never run */ };\n",
			"let f = func(any h): void { /* never run */ };\n",
		},
		{
			"arrow function block body",
			"let g = () => { /* nothing */ };\n",
			"let g = () => { /* nothing */ };\n",
		},
		{
			"method body",
			"class C {\n    func m(): void { /* hook */ }\n}\n",
			"class C {\n    func m(): void { /* hook */ }\n}\n",
		},
		{
			"class body",
			"class A { /* empty */ }\n",
			"class A { /* empty */ }\n",
		},
		{
			"subclass body",
			"class B extends A { /* empty */ }\n",
			"class B extends A { /* empty */ }\n",
		},
		{
			"interface body",
			"interface I { /* empty */ }\n",
			"interface I { /* empty */ }\n",
		},
		{
			"if and else bodies",
			"if (true) { /* a */ } else { /* b */ }\n",
			"if (true) { /* a */ } else { /* b */ }\n",
		},
		{
			"else-if chain",
			"if (true) { /* a */ } else if (false) { /* c */ } else {\n    # d\n}\n",
			"if (true) { /* a */ } else if (false) { /* c */ } else {\n    # d\n}\n",
		},
		{
			"while body",
			"while (false) { /* w */ }\n",
			"while (false) { /* w */ }\n",
		},
		{
			"c-style for body",
			"for (int i = 0; i < 1; i++) { /* f */ }\n",
			"for (int i = 0; i < 1; i++) { /* f */ }\n",
		},
		{
			"for-in body",
			"for (x in [1]) { /* fi */ }\n",
			"for (x in [1]) { /* fi */ }\n",
		},
		{
			"try, catch and finally bodies",
			"try { /* t */ } catch (Error e) { /* c */ } finally { /* fin */ }\n",
			"try { /* t */ } catch (Error e) { /* c */ } finally { /* fin */ }\n",
		},
		{
			"finally holding only a comment on its own line",
			"try {\n    let x = 1;\n} finally {\n    # cleanup later\n}\n",
			"try {\n    let x = 1;\n} finally {\n    # cleanup later\n}\n",
		},
		{
			"match statement block arm",
			"match (1) {\n    case 1: { /* m */ }\n    default: {\n        # d\n    }\n}\n",
			"match (1) {\n    case 1: { /* m */ }\n    default: {\n        # d\n    }\n}\n",
		},
		{
			"closure in a match expression arm",
			"let m = match (1) {\n    case 1 => func(): void { /* arm */ };\n    default => () => { /* arrow */ };\n};\n",
			"let m = match (1) {\n    case 1 => func(): void { /* arm */ };\n    default => () => { /* arrow */ };\n};\n",
		},
		{
			"empty dict literal",
			"let d = { /* d */ };\n",
			"let d = { /* d */ };\n",
		},
		{
			"empty list literal",
			"let l = [ /* l */ ];\n",
			"let l = [ /* l */ ];\n",
		},
		{
			"empty list literal, comment on its own line",
			"let l = [\n# only\n];\n",
			"let l = [\n    # only\n];\n",
		},
		{
			"empty dict literal, comment on the closing line",
			"let d = {\n    /* only */ };\n",
			"let d = {\n    /* only */\n};\n",
		},
		{
			"comment after an empty body stays after it",
			"if (true) {} # after\n",
			"if (true) {} # after\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := roundtrip(t, tc.src)

			parseOK(t, got)
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			assertSameAST(t, tc.src, got)
		})
	}
}

func TestFormat_CommentOnOneLineBody_KeepsItsSideOfEachBrace(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{
			"comment after the only statement",
			"func a(): void { foo(); /* x */ }\n",
			"func a(): void {\n    foo(); /* x */\n}\n",
		},
		{
			"comment after the closing brace of an if",
			"if (true) { foo(); } # after\n",
			"if (true) {\n    foo();\n} # after\n",
		},
		{
			"comments inside and after a while body",
			"while (false) { foo(); /* in */ } # out\n",
			"while (false) {\n    foo(); /* in */\n} # out\n",
		},
		{
			"comment after a closure assigned to a variable",
			"let f = func(): void { foo(); }; # tail\n",
			"let f = func(): void {\n    foo();\n}; # tail\n",
		},
		{
			"comment after a class field",
			"class C { int x; /* c */ }\n",
			"class C {\n    int x; /* c */\n}\n",
		},
		{
			"comment after an interface method",
			"interface I { func f(): void; /* c */ }\n",
			"interface I {\n    func f(): void; /* c */\n}\n",
		},
		{
			"comment after an enum variant",
			"enum Color { Red /* only */ }\n",
			"enum Color {\n    Red /* only */\n}\n",
		},
		{
			"comment between the brace and the first statement",
			"func b(): void { /* lead */ foo(); }\n",
			"func b(): void { /* lead */\n    foo();\n}\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := roundtrip(t, tc.src)

			parseOK(t, got)
			if got != tc.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, tc.want)
			}
			assertSameAST(t, tc.src, got)
		})
	}
}

func assertSameAST(t *testing.T, src, formatted string) {
	t.Helper()
	before, ok := astFingerprint(src)
	if !ok {
		t.Fatalf("source does not parse: %s", before)
	}
	after, _ := astFingerprint(formatted)
	if before != after {
		t.Fatalf("formatting changed the program:\nbefore: %s\nafter:  %s", before, after)
	}
}
