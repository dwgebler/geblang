# Text, Regex, Markdown, And Templates

<!-- docsite:nav-after 08a-collection-modules.md -->

Strings have methods for everyday work, and need no import. The modules on this
page cover the rest: regular expressions, templates, Markdown and Unicode.

| You want to | Use |
|---|---|
| Search, cut, change or check a string | [String methods](#string-methods) |
| Build a long string piece by piece | [`strings.StringBuilder`](#builder-stringsstringbuilder) |
| Match, find or replace by pattern | [`re`](#regex-re) |
| Use lookahead, lookbehind or back-references | [`pcre`](#pcre-compatible-regex-pcre) |
| Turn Markdown into HTML | [`markdown`](#markdown-markdown) |
| Fill values into a text or HTML template | [`template`](#templates-template) |
| Compare text that can be written in more than one way, such as accented letters | [`unicode`](#unicode-normalisation-unicode-160) |
| Know what "length" counts | [Character and byte lengths](#character-and-byte-lengths) |

## String Methods

Strings are immutable values. Every method returns a new string or a derived
value - the original is unchanged.

### Inspection

| Method | Returns | Description |
|--------|---------|-------------|
| `length()` | `int` | Number of Unicode code points |
| `isEmpty()` | `bool` | `true` when the string has no characters |
| `isBlank()` | `bool` | `true` when empty or only whitespace |
| `get(index)` | `?string` | Single character at `index` (negative = from end), or `null` when out of range |
| `chars()` | `list<string>` | All characters as a list |
| `codePointAt(index)` | `?int` | Unicode code point at `index`, or `null` if out of range (the "ord" of one character) |
| `codePoints()` | `list<int>` | All Unicode code points as a list |
| `graphemes()` | `list<string>` | Grapheme clusters (user-perceived characters) |
| `graphemeLength()` | `int` | Number of grapheme clusters |
| `truncateGraphemes(count)` | `string` | First `count` grapheme clusters |

```gb
import io;

let s = "hello";
io.println(s.length());     # 5
io.println(s.isEmpty());    # false
io.println(s.get(0));       # h
io.println(s.get(-1));      # o
io.println(s.chars());      # ["h", "e", "l", "l", "o"]
io.println(s.codePointAt(0)); # 104
```

### Graphemes vs code points

`length()`, `chars()`, and `codePoints()` work in Unicode **code points**.
A user-perceived character (a "grapheme cluster") can be several code points:
a base letter plus combining marks, or an emoji built from a ZWJ sequence.
Use the `graphemes` methods (UAX #29 segmentation) when you mean
what the reader sees, for example display width, truncation, or cursor steps.

```gb
import io;

let family = "\u{1F468}\u{200D}\u{1F469}\u{200D}\u{1F467}";  # man+ZWJ+woman+ZWJ+girl
io.println(family.length());          # 5  (code points)
io.println(family.graphemeLength());  # 1  (one perceived character)

let accented = "e\u{301}llo";          # e + combining acute accent, then "llo"
io.println(accented.length());         # 5
io.println(accented.graphemes().length()); # 4 (e + accent is one grapheme)

io.println("h\u{E9}llo w\u{F6}rld".truncateGraphemes(5));  # first five graphemes: hello with an accented e
io.println("geblang".graphemes().reverse().join("")); # reverse by grapheme
```

### Searching

| Method | Returns | Description |
|--------|---------|-------------|
| `contains(needle)` | `bool` | `true` when `needle` appears anywhere in the string |
| `startsWith(prefix)` | `bool` | `true` when the string begins with `prefix` |
| `endsWith(suffix)` | `bool` | `true` when the string ends with `suffix` |
| `indexOf(needle)` | `int` | First index of `needle`, or `-1` if not found |
| `lastIndexOf(needle)` | `int` | Last index of `needle`, or `-1` if not found |
| `search(value)` | `list<int>` | Every (rune) start position of `value`, or every character index where the callable `value` returns true |
| `searchPattern(pattern)` | `list<int>` | Every match start position (rune index) for `pattern` |
| `count(needle)` | `int` | Number of non-overlapping occurrences of `needle` |
| `equalsIgnoreCase(other)` | `bool` | Case-insensitive equality |
| `containsIgnoreCase(needle)` | `bool` | Case-insensitive substring test |

```gb
import io;

let s = "hello world";
io.println(s.contains("world"));   # true
io.println(s.startsWith("hello")); # true
io.println(s.endsWith("world"));   # true
io.println(s.indexOf("l"));        # 2
io.println(s.lastIndexOf("l"));    # 9
io.println(s.count("l"));          # 3
io.println(s.equalsIgnoreCase("HELLO WORLD"));   # true
io.println(s.containsIgnoreCase("WORLD"));       # true
```

### Slicing And Substrings

`substring` and `slice` are aliases - both extract a
sub-sequence by code-point index.  Negative indices count from the end.

| Method | Returns | Description |
|--------|---------|-------------|
| `substring(int start)` | `string` | Characters from `start` to the end |
| `substring(int start, int end)` | `string` | Characters from `start` up to (not including) `end` |
| `slice(int start)` | `string` | Same as `substring(start)` |
| `slice(int start, int end)` | `string` | Same as `substring(start, end)` |

```gb
import io;

let s = "hello world";
io.println(s.substring(6));      # world
io.println(s.substring(0, 5));   # hello
io.println(s.slice(-5));         # world
io.println(s.slice(0, -6));      # hello
```

### Transformation

| Method | Returns | Description |
|--------|---------|-------------|
| `lower()` | `string` | All characters lower-cased |
| `lower(int n)` | `string` | Only the first `n` characters lower-cased (the last `-n` when negative) |
| `upper()` | `string` | All characters upper-cased |
| `upper(int n)` | `string` | Only the first `n` characters upper-cased (the last `-n` when negative) |
| `capitalize()` | `string` | First character upper-cased, the rest lower-cased |
| `title()` | `string` | Each whitespace-separated word title-cased |
| `trim()` | `string` | Leading and trailing whitespace removed |
| `trim(string chars)` | `string` | Leading and trailing characters that appear in `chars` removed |
| `trimStart()` | `string` | Leading whitespace removed |
| `trimStart(string chars)` | `string` | Leading characters that appear in `chars` removed |
| `trimEnd()` | `string` | Trailing whitespace removed |
| `trimEnd(string chars)` | `string` | Trailing characters that appear in `chars` removed |
| `replace(string from, string to)` | `string` | Replace every occurrence of `from` with `to` |
| `replace(string from, string to, int count)` | `string` | Replace at most `count` occurrences |
| `reverse()` | `string` | Characters in reversed order |
| `repeat(count)` | `string` | String repeated `count` times |
| `padStart(int width)` | `string` | Pad with spaces to at least `width` characters on the left; a longer string is returned unchanged |
| `padStart(int width, string pad)` | `string` | Same, padding with `pad` instead of spaces; `pad` repeats from its first character |
| `padEnd(int width)` | `string` | Pad with spaces to at least `width` characters on the right; a longer string is returned unchanged |
| `padEnd(int width, string pad)` | `string` | Same, padding with `pad` instead of spaces |
| `removePrefix(prefix)` | `string` | Strip `prefix` if present, else unchanged |
| `removeSuffix(suffix)` | `string` | Strip `suffix` if present, else unchanged |

`repeat`, `padStart`, `padEnd` and `center` raise `ValueError` when the
result would exceed 1 GiB.

```gb
import io;

let s = "  Hello, World!  ";
io.println(s.trim());                       # Hello, World!
io.println("/docs/api/".trim("/"));         # docs/api
io.println("-_id_-".trimStart("-_"));       # id_-
io.println("geblang".upper(1));             # Geblang
io.println("geblang".upper(-4));            # gebLANG
io.println(s.lower());                      # "  hello, world!  "
io.println(s.upper());                      # "  HELLO, WORLD!  "
io.println("abc".repeat(3));               # abcabcabc
io.println("hello".reverse());             # olleh
io.println("7".padStart(4, "0"));          # 0007
io.println("hi".padEnd(5, "."));           # hi...
io.println("hello world".replace("o", "0")); # hell0 w0rld
io.println("hello world".replace("o", "0", 1)); # hell0 world
io.println("hELLO wORLD".capitalize());     # Hello world
io.println("hELLO wORLD".title());          # Hello World
io.println("/usr/bin".removePrefix("/"));   # usr/bin
io.println("report.txt".removeSuffix(".txt")); # report
```

### Splitting And Joining

| Method | Returns | Description |
|--------|---------|-------------|
| `split(separator)` | `list<string>` | Split on `separator`; returns list of parts |
| `lines()` | `list<string>` | Split on line boundaries (LF and CRLF); no trailing empty line |
| `format(...)` | `string` | `printf`-style formatting with `%` placeholders (`%s`, `%d`, `%x`, `%.2f`). An `int` of any size works with `%s`, `%d`, `%x`, `%o` and `%b` |

```gb
import io;

let line = "a,b,c,d";
let parts = line.split(",");
io.println(parts);          # ["a", "b", "c", "d"]
io.println(parts.length()); # 4

io.println("line1\nline2\nline3".lines()); # ["line1", "line2", "line3"]

let msg = "Hello, %s! You have %d messages.".format("Ada", 3);
io.println(msg);  # Hello, Ada! You have 3 messages.
```

### Conversion

| Method | Returns | Description |
|--------|---------|-------------|
| `toString()` | `string` | Returns the string itself (identity) |
| `isInt()` | `bool` | `true` exactly when `toInt()` would succeed (same parse: signs, `0b`/`0o`/`0x` bases, `_` separators) |
| `isDecimal()` | `bool` | `true` exactly when `toDecimal()` would succeed |
| `isNumeric()` | `bool` | `true` when the string parses as an int or a decimal |

These predicates never throw, so you can test a string before converting
instead of wrapping the cast in try/catch. They reuse the exact `toInt` /
`toDecimal` parse, so `s.isInt()` is `true` if and only if `s.toInt()`
does not raise.

### Case, Slugs And Layout

| Method | Returns | Description |
|--------|---------|-------------|
| `words()` | `list<string>` | Words split at any non-letter/digit character and at case changes |
| `snakeCase()` | `string` | Words lowercased and joined with `_` |
| `camelCase()` | `string` | First word lowercased, the rest capitalized, no separator |
| `kebabCase()` | `string` | Words lowercased and joined with `-` |
| `slugify()` | `string` | URL slug: accents stripped, lowercase ASCII letters and digits joined by `-` |
| `center(int width)` | `string` | Centered within `width` characters; the extra character goes on the right |
| `center(int width, string pad)` | `string` | Same, padding with `pad` instead of spaces |
| `wrap(width)` | `list<string>` | Lines of at most `width` characters, breaking between words |

`words()` keeps an acronym together and attaches digits to the word before
them: `"parseHTTPResponse2xx".words()` is `["parse", "HTTP", "Response2xx"]`.
Letters are Unicode-aware here, so `"caf\u{e9}Bar".words()` is `["caf\u{e9}",
"Bar"]`. `slugify()` removes accents (`"Cr\u{e8}me Br\u{fb}l\u{e9}e"` becomes
`"creme-brulee"`) and drops characters with no ASCII form. `slugify()` is not
available in `--native` builds.

`center` repeats `pad` like `padStart` and returns a longer string unchanged.
`wrap` wraps each existing line separately, keeps blank lines as `""`, and
puts a word longer than `width` (such as a URL) on its own line rather than
splitting it.

```gb
io.println("userAccountID".snakeCase());   # user_account_id
io.println("user account id".camelCase()); # userAccountId
io.println("Hello, World!".slugify());     # hello-world
io.println("ab".center(6, "*"));           # **ab**
io.println("the quick brown fox".wrap(10)); # ["the quick", "brown fox"]
```

### Validation

| Method | Returns | Description |
|--------|---------|-------------|
| `isDigits()` | `bool` | Every character is an ASCII digit `0-9` (no sign, point or separator) |
| `isAlpha()` | `bool` | Every character is an ASCII letter |
| `isAlphanumeric()` | `bool` | Every character is an ASCII letter or digit |
| `isLower()` | `bool` | Has at least one ASCII letter and no ASCII uppercase letter |
| `isUpper()` | `bool` | Has at least one ASCII letter and no ASCII lowercase letter |
| `isAscii()` | `bool` | Every character is 7-bit ASCII |
| `isHex()` | `bool` | Every character is a hex digit; a `0x` prefix is not accepted |
| `isUuid()` | `bool` | 8-4-4-4-12 hyphenated hex digits, any version, either case |
| `isEmail()` | `bool` | One `@`, a non-empty local part, a dotted domain with no empty labels, no whitespace |
| `isUrl()` | `bool` | An absolute URL with a scheme and a host (`https://x.io`, `postgres://h/db`) |
| `isUtf8()` | `bool` | The string holds valid UTF-8 |

The character classes are ASCII-only: `"\u{e9}".isAlpha()` and
`"\u{0663}".isDigits()` are `false`, so `isDigits()` agrees with what
`toInt()` accepts as plain digits. Every predicate except `isUtf8()` is
`false` for the empty string. `isEmail()` is a practical syntax check,
not full RFC 5322 validation. `isUrl()` rejects relative references and
host-less URIs such as `mailto:a@b.io`.

Strings decoded from bytes are always valid UTF-8; `isUtf8()` is `false`
only for a string built with `bytes.rawString()` from invalid bytes. Use
`b.isUtf8()` on a `bytes` value to check before calling `toString()`.

```gb
io.println("2026".isDigits());          # true
io.println("ab_1".isAlphanumeric());    # false
io.println("a@example.org".isEmail());  # true
io.println("example.org".isUrl());      # false (no scheme)
```

Cast with `as int`, `as decimal`, `as float`, `as bool` where needed. Also new in 1.0.2: `as bytes` encodes the string as UTF-8, and a `bytes` value cast back `as string` decodes UTF-8 (the cast raises a catchable `RuntimeError` if the byte sequence is not valid UTF-8).

```gb
let b = "r\u{E9}sum\u{E9}" as bytes;
io.println(b.length);     # 8 (two two-byte runes plus four ASCII)
io.println(b as string);  # resume, with both accents
```

---

## String Factories: `string`

The `string` module needs no import, because its functions are statics of the
`string` type; `import string;` is accepted too. The module is a small namespace for static / factory functions that don't belong on a string instance (you can't ask a non-existent string for its codepoint). Everything else string-related is an instance method - see [String Methods](#string-methods) above.

| Function | Returns | Description |
|----------|---------|-------------|
| `fromCodePoint(n)` | `string` | Single-character string for the Unicode codepoint `n` (this is "chr"). Rejects negative values, values above U+10FFFF, and the UTF-16 surrogate range U+D800..U+DFFF. |
| `fromCodePoints(list<int>)` | `string` | Multi-character string built from a list of codepoints. Same validation per element. |
| `compare(a, b)` | `int` | Three-way comparison returning -1 / 0 / +1. Pass it straight to `xs.sort(string.compare)` (sort accepts a three-way comparator). Compares the underlying UTF-8 bytes, which agrees with codepoint order. |
| `equalsFold(a, b)` | `bool` | Case-insensitive equality respecting Unicode case folding. `string.equalsFold("Caf\u{C9}", "caf\u{E9}")` is `true`. |

```gb
import string;
import io;

io.println(string.fromCodePoint(65));               # A
io.println(string.fromCodePoint(8364));             # the euro sign
io.println(string.fromCodePoints([72, 105, 33]));   # Hi!
io.println(string.compare("apple", "banana"));      # -1
io.println(string.equalsFold("Hello", "HELLO"));    # true
```

Geblang has no separate `chr` / `ord`: `string.fromCodePoint(n)` is
`chr` (codepoint to character) and `s.codePointAt(i)` is `ord`
(character to codepoint). `s.codePoints()` and `string.fromCodePoints`
convert a whole string to and from a `list<int>` of codepoints.

For *timing-attack-safe* string equality (HMAC verification, token comparison, etc.) use `secrets.constantTimeEqual(a, b)` from the `secrets` module - see [Security modules: crypt, secrets and secureRandom](12a-secrets-random.md#constant-time-comparison). `string.equalsFold` and `string.compare` are **not** constant-time.

---

### Regex string-method variants

Three convenience methods route through the `re` module without
requiring the `import re`:

| Method | Returns | Description |
|--------|---------|-------------|
| `splitRegex(pattern)` | `list<string>` | Split by a regex pattern. |
| `replaceRegex(pattern, replacement)` | `string` | Replace every regex match. `$1` / `$2` capture-group references work in the replacement. |
| `matchesRegex(pattern)` | `bool` | True when the string contains a match. |

```gb
let parts = "foo, bar; baz".splitRegex("[,;] *");          # ["foo","bar","baz"]
let normalised = "John Smith".replaceRegex("(\\w+) (\\w+)", "$2, $1"); # "Smith, John"
let ok = "foo123".matchesRegex("[a-z]+[0-9]+");            # true
```

Repeated calls with the same pattern reuse the compiled pattern.

## Builder: `strings.StringBuilder`

Import `strings`. `StringBuilder` is a builder-backed accumulator. Use it when appending many fragments in a loop, instead of repeated `acc = acc + fragment`.

```gb
import strings;
import io;

let sb = strings.StringBuilder();
for (int i = 0; i < 10; i++) {
    sb.append("part-");
    sb.append(i as string);
    sb.appendLine("");
}
io.println(sb.build());
sb.dispose();
```

| Method | Returns | Description |
|--------|---------|-------------|
| `StringBuilder(initial = "")` | `StringBuilder` | Construct a new builder, optionally pre-seeded with `initial`. |
| `append(s)` | `StringBuilder` | Append a fragment. Returns `this` for chaining. |
| `appendLine(s)` | `StringBuilder` | Append a fragment followed by `\n`. Returns `this`. |
| `build()` | `string` | Materialise the accumulated content. |
| `length()` | `int` | Current byte length. |
| `clear()` | `StringBuilder` | Reset the buffer to empty. Returns `this`. |
| `dispose()` | `void` | Release the underlying handle. Safe to call multiple times. Call in long-running processes to free the builder. |

For the common `acc = acc + "literal"` idiom inside a loop, the bytecode compiler **automatically** swaps the local to a builder-backed representation behind the scenes, then materialises it back to a string on the next read. No source change required:

```gb
string acc = "";
for (int i = 0; i < 10000; i++) {
    acc = acc + "x";          # compiler emits builder-backed append
}
io.println(acc.length());     # 10000 - acc materialises here
```

Reach for the explicit `StringBuilder` when the auto-rewrite doesn't apply: dynamic (non-literal) RHS, accumulator written through a class field, or when you want chained writes (`sb.append("a").append("b")`).

### Low-level primitives: `strbuilder`

`StringBuilder` is implemented in `stdlib/strings.gb` on top of the `strbuilder` native module. The handle-based primitives are available directly for advanced uses:

| Function | Returns | Description |
|----------|---------|-------------|
| `strbuilder.new(initial = "")` | handle | Create a new builder; returns an opaque handle. |
| `strbuilder.append(h, s)` | handle | Append `s` to the builder; returns `h`. |
| `strbuilder.appendLine(h, s)` | handle | Append `s` followed by `\n`. |
| `strbuilder.build(h)` | `string` | Materialise the current content. |
| `strbuilder.length(h)` | `int` | Current byte length. |
| `strbuilder.clear(h)` | handle | Reset the buffer. |
| `strbuilder.dispose(h)` | `null` | Release the handle. |

---

## Regex: `re`

Import `re`. The module is a thin wrapper over Go's [`regexp/syntax`](https://pkg.go.dev/regexp/syntax) (RE2 dialect, no backreferences but full Unicode, anchors, and lookahead-free alternation).

- `test(pattern, text)` - returns `bool`.
- `find(pattern, text)` - returns the first match as a `string`, or `null`.
- `findAll(pattern, text)` - returns every non-overlapping match as `list<string>`.
- `match(pattern, text)` - returns a dict with the first match plus capture groups (see below), or `null`.
- `matchAll(pattern, text)` - returns `list<dict>` with one entry per non-overlapping match.
- `replace(pattern, replacement, text)` - returns a `string`. Use `$1`, `$2`, `${name}` in `replacement` to reference capture groups.
- `split(pattern, text)` - returns a `list<string>`.
- `compile(pattern)` - validates the pattern eagerly and returns a
  reusable `Pattern` object.

### Compiled patterns

`re.compile(pattern)` returns a `Pattern` that carries the compiled
expression, so a loop states the pattern once and its methods drop
the pattern argument:

```gb
let id = re.compile("[a-z]+[0-9]+");
for (token in tokens) {
    if (id.test(token)) {
        io.println(token);
    }
}
```

`Pattern` has the same surface as the module functions without the
leading `pattern`: `test(text)`, `find(text)`, `findAll(text)`,
`match(text)`, `matchAll(text)`, `replace(replacement, text)`,
`split(text)`. Invalid patterns raise at `compile` time rather than
at first use. Performance is on par with the cached module functions
for a single hot pattern, and steadier when several patterns are
used in the same loop (each compiled form is retained, where the
plain functions share one most-recent-pattern cache slot).

### Pattern sets (1.42.2)

`re.set(patterns)` compiles a list of patterns into one `RegexSet` that
scans text once, which is much faster than testing each pattern in turn
when you need to know whether any of many signatures appear:

```gb
let signatures = re.set(["(?i)\\bunion\\s+select\\b", "(?i)<script\\b", "\\.\\./"]);
let hit = signatures.match(input);   # index of the matching pattern, or -1
if (hit >= 0) {
    io.println("matched pattern ${hit}");
}
```

| Method | Returns | Description |
|--------|---------|-------------|
| `match(text)` | `int` | Index of the pattern behind the leftmost match in `text`; when several match at the same position the lower index wins. `-1` when none match. |
| `test(text)` | `bool` | True when any pattern matches. |
| `size()` | `int` | Number of patterns. |

Each pattern keeps its own flags and groups: a leading `(?i)` applies only
to that pattern. Invalid patterns raise `ValueError` when the set is built.

### Match results

`re.match` and `re.matchAll` return dicts in the same shape:

| Field | Type | Description |
|-------|------|-------------|
| `text` | `string` | The whole match (alias for `groups[0]`). |
| `span` | `list<int>` | `[start, end]` position of the whole match (1.33.0). |
| `groups` | `list<string>` | Every group in order. `groups[0]` is the whole match; `groups[1]`, `groups[2]`, ... are the parenthesised subexpressions. |
| `spans` | `list` | `[start, end]` per group, aligned with `groups`; `null` for a group that did not participate in the match (1.33.0). |
| `named` | `dict<string, string>` | Named capture groups (`(?P<name>...)`) keyed by name. |
| `namedSpans` | `dict` | `[start, end]` per named group; `null` for an unmatched named group (1.33.0). |

Spans are character offsets (not bytes), end-exclusive, so they
compose with string indexing and slicing:
`text.substring(span[0], span[1])` is exactly the matched text, and
`span[1] - span[0]` is the match length. Multibyte characters count
as one position.

```gb
import re;
import io;

let m = re.match("(?P<word>[A-Za-z]+)([0-9]+)", "Ada123");
io.println(m["text"]);              # Ada123
io.println(m["span"]);              # [0, 6]
io.println(m["groups"][1]);         # Ada      (numbered group 1)
io.println(m["groups"][2]);         # 123      (numbered group 2)
io.println(m["spans"][2]);          # [3, 6]   (position of group 2)
io.println(m["named"]["word"]);     # Ada      (named group)
io.println(m["namedSpans"]["word"]); # [0, 3]

# Extract every name=value pair from a free-form string.
let pairs = re.matchAll(
    "(?P<k>\\w+)=\"(?P<v>[^\"]*)\"",
    "user=\"ada\" role=\"admin\""
);
for (pair in pairs) {
    io.println(pair["named"]["k"] + " -> " + pair["named"]["v"]);
}

# Where did the pattern match?
let text = "v12 and 23";
for (hit in re.matchAll("\\d+", text)) {
    let s = hit["span"];
    io.println("${hit["text"]} at ${s[0]}-${s[1]}");   # 12 at 1-3, 23 at 8-10
}
```

### Anchors and flags

Geblang regexes follow Go's RE2 syntax. Anchors `^`/`$` match at start/end of
input by default; pass `(?m)` to make them match line boundaries. Other useful
inline flags:

- `(?i)` - case-insensitive
- `(?s)` - dot matches newline
- `(?U)` - swap greedy and non-greedy quantifiers

```gb
io.println(re.test("(?i)^hello", "Hello World"));   # true
io.println(re.test("(?s)foo.bar", "foo\nbar"));      # true
```

---

## PCRE-compatible regex: `pcre`

Import `pcre`. `pcre` runs a PCRE-style engine (backed by .NET's
regex syntax) that supports the features RE2 omits: lookahead,
lookbehind, backreferences, atomic groups, possessive quantifiers,
and named captures via either `(?P<name>...)` (PHP / Python) or
`(?<name>...)` (.NET / PCRE2) syntax. Use it when porting PHP
code or when the pattern needs features RE2 can't express.

`re` and `pcre` coexist. Prefer `re` for hot paths or any input
that may be user-controlled (RE2 has linear-time matching and no
catastrophic backtracking); reach for `pcre` when you need the
richer syntax.

Every function accepts an optional flags string as the last
argument:

| Flag | Meaning |
|------|---------|
| `i` | Case-insensitive |
| `m` | Multiline (`^` / `$` match line boundaries) |
| `s` | Dotall (`.` matches newlines) |
| `x` | Extended (whitespace ignored, `#` comments allowed) |

### Functions

- `test(pattern, text, flags = "")` - returns `bool`.
- `find(pattern, text, flags = "")` - first match as a `string`, or `null`.
- `findAll(pattern, text, flags = "")` - every non-overlapping match as `list<string>`.
- `match(pattern, text, flags = "")` - dict with `text` / `span` / `groups` / `spans` / `named` / `namedSpans` (same shape as `re.match`), or `null`.
- `compile(pattern, flags = "", opts = {})` - returns a reusable `Pattern` that
  carries the pattern and flags; its methods mirror the functions
  without the `pattern`/`flags` arguments (e.g.
  `pcre.compile("^foo$", "im").test(text)`). `opts.timeoutMs` sets the
  match timeout (default 2000; `0` means no limit).

A match that runs longer than its timeout (2 seconds by default) raises
`TimeoutError`.
- `matchAll(pattern, text, flags = "")` - `list<dict>`.
- `replace(pattern, replacement, text, flags = "")` - returns a `string`. Use `$1`, `$2`, `${name}` for backrefs.
- `split(pattern, text, flags = "")` - returns a `list<string>`.
- `quote(text)` - escapes regex metacharacters in a literal string.

### Examples

```gb
import pcre;
import io;

# Lookahead: PCRE-only.
io.println(pcre.find('\w+(?=ing\b)', "swimming and running"));  # swimm

# Lookbehind: PCRE-only.
io.println(pcre.find('(?<=\$)\d+', "price is $42"));            # 42

# Backreferences: PCRE-only.
io.println(pcre.test('(\w+)\s+\1', "hello hello"));             # true

# PHP-style (?P<name>...) syntax works unchanged.
let m = pcre.match('(?P<word>[a-z]+)(?P<num>\d+)', "abc123");
io.println(m["named"]["word"]);                                  # abc

# Numbered backreference in replacement.
io.println(pcre.replace('(\w+) (\w+)', "$2 $1", "hello world")); # world hello

# Case-insensitive via flags.
io.println(pcre.test("hello", "HELLO", "i"));                    # true

# Escape user input before splicing into a pattern.
let needle = pcre.quote("a.b+c");
io.println(pcre.test(needle, "x a.b+c y"));                      # true
```

---

## Markdown: `markdown`

Import `markdown`. The module supports full [GitHub Flavored Markdown](https://github.github.com/gfm/) (GFM) - tables, strikethrough, task lists, autolinks, ordered lists, blockquotes, horizontal rules, setext headings, and raw HTML.

- `renderHtml(source, opts = {})` - render to an HTML string, safe for
  untrusted input by default (see below).
- `parse(source)` - returns a `list<dict>` of block nodes. Each dict has a `"type"` key; additional keys depend on the type (see below).
- `stripText(source)` - extract all plain text, stripping markup.

Lists and blockquotes nested more than 100 levels deep raise `ValueError`;
`renderHtml` accepts `opts.maxNesting` to change the limit.

Block types returned by `parse`:

| `type` | Additional keys |
|--------|----------------|
| `"heading"` | `level: int`, `text: string` |
| `"paragraph"` | `text: string` |
| `"list"` | `items: list<string>` |
| `"ordered_list"` | `items: list<string>` |
| `"task_list"` | `items: list<dict>` - each `{text: string, checked: bool}` |
| `"code"` | `lang: string`, `code: string` |
| `"table"` | `headers: list<string>`, `rows: list<list<string>>` |
| `"blockquote"` | `text: string` |
| `"hr"` | _(no extra keys)_ |
| `"html"` | `html: string` |

```gb
import markdown;
import io;

let src = "## Hello\n\n| col1 | col2 |\n|------|------|\n| a | b |\n\n- [x] done\n- [ ] todo";
io.println(markdown.renderHtml(src));

let blocks = markdown.parse(src);
io.println(blocks[0]["type"]);          # heading
io.println(blocks[1]["headers"][0]);    # col1
io.println(blocks[2]["items"][0]["checked"]);  # true
```

### Untrusted input

By default `renderHtml` treats its source as untrusted, so the output can be
placed in a page without letting the author inject scripts:

- Raw HTML in the source (inline tags, HTML blocks, comments) is escaped and
  shows as text: `<script>` renders as `&lt;script&gt;`.
- A link or image whose URL starts with `javascript:`, `vbscript:`, `file:`
  or `data:` (in any letter case) gets an empty `href` / `src`. `data:` URLs
  for PNG, GIF, JPEG, WebP and SVG images are kept.

For Markdown you trust, such as your own documentation, pass
`{"unsafe": true}` to render raw HTML and every URL as written:

```gb
import markdown;

markdown.renderHtml("<b>hi</b>");                     # <p>&lt;b&gt;hi&lt;/b&gt;</p>
markdown.renderHtml("<b>hi</b>", {"unsafe": true});   # <p><b>hi</b></p>
```

`parse` and `stripText` are unaffected: `parse` still reports an `"html"`
block with its source text, which is yours to escape before display.

---

## Unicode normalisation: `unicode` (1.6.0)

The `unicode` module exposes the four Unicode normalisation
forms via `unicode.normalize(s, form)`. `form` is the canonical
SPDX-style name: `"NFC"`, `"NFD"`, `"NFKC"`, or `"NFKD"`.

```gb
import unicode;
import io;

let nfd = "e\u{301}";          # e + U+0301 combining acute (2 code points)
let nfc = unicode.normalize(nfd, "NFC");
io.println(nfc.length());          # 1 - now a single code point
io.println(unicode.normalize("\u{FB01}", "NFKC"));   # fi - ligature decomposed
```

| Function | Returns | Description |
|----------|---------|-------------|
| `unicode.normalize(s, form)` | `string` | A copy of `s` normalised under `form`. Throws on an unknown form. |
| `unicode.isNormalized(s, form)` | `bool` | True when `s` is already in `form`. Cheap; does not allocate a normalised copy. |

### When to use which form

| Form | Effect | Typical use |
|------|--------|-------------|
| **NFC** | Canonical composition. Combining marks fold into precomposed code points where one exists. | Storage, display, equality comparison of "the same character" inputs. The Web's standard. |
| **NFD** | Canonical decomposition. Precomposed characters split into base + combining marks. | Sorting that respects diacritics, accent-insensitive search after stripping marks. |
| **NFKC** | Compatibility composition. Compatibility equivalents (ligatures, full-width, superscripts) fold to their base form, then canonical composition is applied. | Search across visually-similar characters; input sanitisation. |
| **NFKD** | Compatibility decomposition. Same compatibility folding as NFKC but no recomposition. | The fully decomposed canonical form; rarely needed directly. |

Normalising untrusted input before storing or comparing is good
defensive practice: it stops bypass attacks that rely on visually
identical but byte-different strings (`"admin"` vs `"adm\u{131}n"`
with a Turkish dotless i, for example - NFKC won't collapse
that, but normalising at least makes equality reliable).

---

## Templates: `template`

The `template` module is backed by Go's `html/template`: a full templating
engine with data binding, conditionals, loops, and pipelines, plus
**contextual auto-escaping** - interpolated values are HTML-escaped for the
position they appear in (element text, attribute, URL, script), so the engine
is XSS-safe by default. (For escaping a single string outside a template, see
`encoding.htmlEscape`; for sanitizing untrusted HTML, `encoding.sanitizeHtml`.)

Module functions:

- `renderString(source, data)` - render a template string against `data`,
  returning the result string. A cyclic `data` value, or one nested more than 512 levels
  deep, raises an error. Output over 1 GiB raises `ValueError`, here and in
  `Template.render` and `Engine.render`.
- `Template(string source)` or `Template(string source, string name)` - compile a
  reusable `Template` value; the name defaults to `"inline"`.
- `load(path)` - read and compile a template from a file.
- `Engine(dir)` - a `TemplateEngine` rooted at a directory; accepts a string
  path or an options dict (`{"dir": ...}`).

`Template` methods: `render(data)`, `name()`, `path()`, `toString()`.
`TemplateEngine` methods: `render(name, data)` (loads `<dir>/<name>` and
renders), `load(name)` (returns a `Template`), `dir()`.

### Syntax

Data is supplied as a dict (or any value); fields are referenced with a leading
dot:

```gb
import template;
import io;

io.println(template.renderString("Hello {{.name}}", {"name": "Ada"}));
io.println(
    template.renderString(
        "{{.user.email}}",
        {"user": {"email": "ada@example.com"}}
    )
);
```

Common actions:

- Conditionals: `{{if .admin}}Admin{{else}}Guest{{end}}`
- Iteration: `{{range .items}}<li>{{.}}</li>{{end}}` (inside `range`, `.` is the
  current element; `{{range $i, $v := .items}}` binds index and value).
- Scoping: `{{with .profile}}{{.bio}}{{end}}`
- Pipelines: `{{.name | printf "Dear %s"}}`
- Comments: `{{/* not rendered */}}`

A `decimal`, the type of literals such as `3.14`, reaches the template as its
printed text, so `{{.price}}` shows it exactly as Geblang would. Because it is
text, `printf` number verbs and the numeric comparisons (`gt`, `lt`, `eq` with
a number) do not apply to it. Format or compare in Geblang and pass the
result:

```gb
decimal price = 3.14159;
let data = {"price": price.format(2), "expensive": price > 2.0};
# 3.14 (premium)
io.println(template.renderString("{{.price}}{{if .expensive}} (premium){{end}}", data));
```

`int` and `float` values arrive as numbers and work with `printf` and the
comparisons directly.

```gb
let tmpl = template.Template("<ul>{{range .todos}}<li>{{.title}}</li>{{end}}</ul>");
io.println(tmpl.render({"todos": [{"title": "ship"}, {"title": "rest"}]}));
```

### Template source and HTML data

Keep template source under application control. Auto-escaping applies to
interpolated data, with escaping appropriate to its HTML, attribute, URL, or
script context. Markup written directly in the template source is emitted
as markup.

The `template` module has no API for marking a data string as trusted HTML.
Even a string returned by `encoding.sanitizeHtml` remains ordinary string
data and is escaped when interpolated. Put application-owned markup in the
template itself; pass variable content as data instead of concatenating it
into the source.

A value written into a URL attribute such as `href` or `src` keeps only the
`http`, `https` and `mailto` schemes and relative URLs. Any other scheme, such
as `javascript:` or `data:`, is replaced with `#ZgotmplZ`, so a link built
from user input cannot run script:

<!-- doctest:run -->
```gb
import io;
import template;

io.println(template.renderString("<a href=\"{{.u}}\">x</a>", {"u": "javascript:alert(1)"}));
```

```text
<a href="#ZgotmplZ">x</a>
```

<!-- doctest:run -->
```gb
import encoding;
import io;
import template;

let content = "<em>hello</em>";
io.println(template.renderString("<div>{{.content}}</div>", {"content": content}));
io.println(template.renderString("<div><em>{{.content}}</em></div>", {"content": "hello"}));
let cleaned = encoding.sanitizeHtml(content);
io.println(template.renderString("<div>{{.content}}</div>", {"content": cleaned}));
```

```text
<div>&lt;em&gt;hello&lt;/em&gt;</div>
<div><em>hello</em></div>
<div>&lt;em&gt;hello&lt;/em&gt;</div>
```

### Directory-backed templates

A directory-backed engine keeps templates on disk:

```gb
let engine = template.Engine("templates");
io.println(engine.render("welcome.html", {"name": "Ada"}));
```

`render` and `load` take a name relative to the engine's directory. An empty
or absolute name, or one that leaves the directory after `..` segments are
resolved (`../secret.txt`, `a/../../secret.txt`), raises an error instead of
reading the file. Symbolic links inside the directory are followed, so keep
the directory under application control.

## Character and byte lengths

`text.length()` counts Unicode characters. `text.byteLength()` counts stored
UTF-8 bytes without allocating a bytes copy; for example, `"\u{20ac}"` has
length 1 and byte length 3. Use byte length for byte limits and encoded payload
sizes. It counts stored bytes even when a string was built from invalid UTF-8.
