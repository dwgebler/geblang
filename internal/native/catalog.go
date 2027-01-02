package native

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	argbinding "geblang/internal/binding"
)

type ModuleDoc struct {
	Functions    map[string]FunctionDoc
	Classes      map[string]string
	ClassMethods map[string]map[string]FunctionDoc
}

type FunctionDoc struct {
	Name   string
	Params []string
	Result string
	Doc    string
	// Alternates lists other accepted parameter lists (overloads); argument-count checks accept any of them.
	Alternates [][]string
	// AlternateResults parallels Alternates; "" means the alternate returns Result.
	AlternateResults []string
}

func Fn(params []string, result, doc string) FunctionDoc {
	return FunctionDoc{Params: params, Result: result, Doc: doc}
}

// Or records another accepted parameter list for an overloaded native.
func (f FunctionDoc) Or(params ...string) FunctionDoc {
	return f.OrReturning("", params...)
}

// OrReturning records an overload whose result differs from the primary signature's.
func (f FunctionDoc) OrReturning(result string, params ...string) FunctionDoc {
	f.Alternates = append(f.Alternates, params)
	f.AlternateResults = append(f.AlternateResults, result)
	return f
}

// SignatureResults lists the result of the primary signature, then of each alternate.
func (f FunctionDoc) SignatureResults() []string {
	out := []string{f.Result}
	for i := range f.Alternates {
		if i < len(f.AlternateResults) && f.AlternateResults[i] != "" {
			out = append(out, f.AlternateResults[i])
		} else {
			out = append(out, f.Result)
		}
	}
	return out
}

func (f FunctionDoc) Signature() string {
	label := f.Name + "(" + strings.Join(f.Params, ", ") + ")"
	if f.Result != "" {
		label += ": " + f.Result
	}
	return label
}

// GlobalBuiltins are the top-level (bare-identifier) builtin functions
// recognised by both backends - no `import` required. They are
// special-cased in the parser/compiler dispatch and so do not live
// inside any stdlib module.
var GlobalBuiltins = map[string]FunctionDoc{
	"assert": Fn([]string{"bool cond", "string message = \"\""}, "void", "Throws AssertionError when cond is false. When message is omitted the error includes the source text of the cond expression. `--no-assert` elides the call (no argument evaluation) at compile time (1.6.0)."),
	"typeof": Fn([]string{"any value"}, "Type", "Returns a runtime Type describing the value's type."),
	"range":  Fn([]string{"int start", "int end", "int step = 1"}, "list<int>", "Builds an inclusive integer range as a list: range(n) is range(0, n); also range(start, end) or range(start, end, step). For an exclusive end see zrange.").Or("int n"),
	"zrange": Fn([]string{"int start", "int end", "int step = 1"}, "list<int>", "Builds an integer range with an exclusive end (Python-style): zrange(n) ranges 0..n-1; zrange(start, end) and zrange(start, end, step) exclude end.").Or("int n"),
	"dump":   Fn([]string{"any value"}, "string", "Returns a debug-friendly string representation of value (recursive, ordered)."),
	"dir":    Fn([]string{"any value = null"}, "list<string>", "Returns the visible names: with no argument, names in the current scope (evaluator and REPL only); with an imported-module identifier, the module's exports; with any other value, its accessible members."),
	"parent": Fn([]string{"...any args"}, "void", "Calls the parent class constructor via parent(args) or parent's method via parent.method(args); only valid inside class methods. In a destructor, parent() runs the parent's destructor and takes no arguments."),
	"embed":  Fn([]string{"string path", "dict<string, any> opts = {}"}, "string|bytes", "Embeds the file at path (relative to this source file; no \"..\") as a compile-time constant. Returns string; pass {binary: true} for bytes (1.34.0)."),
}

func GlobalBuiltinDoc(name string) (FunctionDoc, bool) {
	doc, ok := GlobalBuiltins[name]
	return doc, ok
}

func CatalogModuleNames() []string {
	names := make([]string, 0, len(stdlibCatalog))
	for name := range stdlibCatalog {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// LookupClassMethods returns the method table for a fully-qualified
// class name like "http.Request" or "db.Connection", or nil if the
// class is not catalogued.
func LookupClassMethods(qualified string) map[string]FunctionDoc {
	module, class, ok := SplitQualifiedClass(qualified)
	if !ok {
		return nil
	}
	mod, ok := StdlibModuleDoc(module)
	if !ok {
		return nil
	}
	if mod.ClassMethods == nil {
		return nil
	}
	methods, ok := mod.ClassMethods[class]
	if !ok {
		return nil
	}
	return methods
}

// exactClassCatalogs lists native classes whose catalogued methods a guard test keeps identical to the runtime's; true also types a call that returns one wherever a type is inferred.
var exactClassCatalogs = map[string]bool{
	"process.Result": true, "process.Process": true,
	"http.Client": true, "http.Builder": true, "http.CookieJar": true, "http.FetchStream": true,
	"http.Request": false, "http.Response": false,
	"db.Connection": false, "db.Transaction": false, "db.Statement": false, "db.Rows": false,
	"net.IpSet": false, "re.Pattern": false, "re.RegexSet": false, "pcre.Pattern": false,
}

// protocolMethods are the methods of exactly catalogued classes that only the language calls, so the catalog leaves them out.
var protocolMethods = map[string][]string{
	"http.Response": {"__index"},
	"db.Rows":       {"__iter", "__next", "__done"},
}

// ProtocolMethods returns the uncatalogued methods the runtime gives module.class.
func ProtocolMethods(module, class string) []string {
	return protocolMethods[module+"."+class]
}

// InferredResultClass reports whether a call returning module.class has that type in every typed context.
func InferredResultClass(module, class string) bool {
	return exactClassCatalogs[module+"."+class]
}

// ExactClassCatalogNames returns the qualified names of the native classes listed in exactClassCatalogs.
func ExactClassCatalogNames() []string {
	names := make([]string, 0, len(exactClassCatalogs))
	for name := range exactClassCatalogs {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ExactClassMethods returns the complete method table of a native class, or false when the catalog is not guarded to be complete.
func ExactClassMethods(module, class string) (map[string]FunctionDoc, bool) {
	qualified := module + "." + class
	if _, exact := exactClassCatalogs[qualified]; !exact {
		return nil, false
	}
	methods := LookupClassMethods(qualified)
	return methods, methods != nil
}

// SplitQualifiedClass parses "module.Class" -> ("module", "Class").
// Returns false for any other shape.
func SplitQualifiedClass(qualified string) (string, string, bool) {
	idx := strings.IndexByte(qualified, '.')
	if idx <= 0 || idx == len(qualified)-1 {
		return "", "", false
	}
	module := qualified[:idx]
	class := qualified[idx+1:]
	if !IsIdentLike(module) || !IsIdentLike(class) {
		return "", "", false
	}
	return module, class, true
}

func IsIdentLike(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if i == 0 && (r >= '0' && r <= '9') {
			return false
		}
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}

// TestBaseMethods enumerates the assertion methods every class
// extending `test.Test` inherits from the builtin Test base. The
// list mirrors the assertions registered in
// internal/evaluator/evaluator.go installBuiltinTypes; keep them
// in sync. Each takes an optional last message, shown before the failure. Surfaced by completion.go on `this.<TAB>` inside a
// test.Test subclass.
var TestBaseMethods = map[string]FunctionDoc{
	"assertEquals":             Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Deep equality for primitives, lists, dicts, sets, enum variants, and object fields."),
	"assertEqual":              Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Alias for assertEquals."),
	"assertNotEquals":          Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Fails when values are deeply equal."),
	"assertNotEqual":           Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Alias for assertNotEquals."),
	"equal":                    Fn([]string{"any actual", "any expected", "string message = \"\""}, "void", "assertEquals with the arguments in (actual, expected) order."),
	"isTrue":                   Fn([]string{"bool value", "string message = \"\""}, "void", "Alias for assertTrue."),
	"isFalse":                  Fn([]string{"bool value", "string message = \"\""}, "void", "Alias for assertFalse."),
	"notNull":                  Fn([]string{"any value", "string message = \"\""}, "void", "Alias for assertNotNull."),
	"assertTrue":               Fn([]string{"bool value", "string message = \"\""}, "void", "Fails unless value is true."),
	"assertFalse":              Fn([]string{"bool value", "string message = \"\""}, "void", "Fails unless value is false."),
	"assertNull":               Fn([]string{"any value", "string message = \"\""}, "void", "Fails unless value is null."),
	"assertNotNull":            Fn([]string{"any value", "string message = \"\""}, "void", "Fails when value is null."),
	"assertContains":           Fn([]string{"any haystack", "any needle", "string message = \"\""}, "void", "String substring, bytes byte/subsequence, list item, dict key, or set member."),
	"assertNotContains":        Fn([]string{"any haystack", "any needle", "string message = \"\""}, "void", "Inverse of assertContains."),
	"assertEmpty":              Fn([]string{"any value", "string message = \"\""}, "void", "Empty string, bytes, list, dict, set, range, or null."),
	"assertNotEmpty":           Fn([]string{"any value", "string message = \"\""}, "void", "Inverse of assertEmpty."),
	"assertGreaterThan":        Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Ordered numeric or string comparison."),
	"assertGreaterThanOrEqual": Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Ordered numeric or string comparison."),
	"assertLessThan":           Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Ordered numeric or string comparison."),
	"assertLessThanOrEqual":    Fn([]string{"any expected", "any actual", "string message = \"\""}, "void", "Ordered numeric or string comparison."),
	"assertThrows":             Fn([]string{"callable fn", "string expectedSubstring = \"\"", "string message = \"\""}, "void", "Fails unless the no-arg callable raises. Optional substring must appear in the error message."),
	"assertThrowsOf":           Fn([]string{"callable fn", "any classOrName", "string expectedSubstring = \"\"", "string message = \"\""}, "void", "Fails unless the no-arg callable raises an error whose class matches (walking the parent chain). Pass either a class value or a class name as string. Optional substring must appear in the error message."),
	"fail":                     Fn([]string{"string message = \"\""}, "void", "Fails immediately with an optional message."),
	"skip":                     Fn([]string{"string reason = \"\""}, "void", "Skips the current test at runtime (records a skip, not a pass/fail). Use for conditional skips; for unconditional, use the @Skip decorator."),
}

// primitiveMethodDocs enumerates the instance methods the LSP surfaces for
// each primitive type, plus fields identified by PrimitiveFields. The list tracks
// internal/bytecode/vm.go primitiveMethod (and the per-type method
// tables on List/Dict/Set/Bytes elsewhere in vm.go). When a method
// name is shared across types it is listed under every applicable
// receiver so autocomplete works regardless of the variable's type.
//
// Keys here match what fileVarTypes records: the type-keyword the
// user wrote in the declaration (`string`, `int`, etc.).
var primitiveMethodDocs = map[string]*lazyDoc[map[string]FunctionDoc]{
	"string": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":             Fn([]string{}, "int", "Number of Unicode characters."),
			"byteLength":         Fn([]string{}, "int", "UTF-8 byte length without allocating a bytes copy."),
			"isEmpty":            Fn([]string{}, "bool", "True when the string is the empty string."),
			"contains":           Fn([]string{"string needle"}, "bool", "Substring check."),
			"indexOf":            Fn([]string{"string needle"}, "int", "Index of the first match, or -1."),
			"lastIndexOf":        Fn([]string{"string needle"}, "int", "Index of the last match, or -1."),
			"search":             Fn([]string{"any value"}, "list<int>", "Positions of every occurrence of a substring, or every character where the callable predicate returns true."),
			"searchPattern":      Fn([]string{"string pattern"}, "list<int>", "Start position of every regex match."),
			"startsWith":         Fn([]string{"string prefix"}, "bool", "Prefix check."),
			"endsWith":           Fn([]string{"string suffix"}, "bool", "Suffix check."),
			"substring":          Fn([]string{"int start", "int end = length"}, "string", "Substring by code-point range."),
			"slice":              Fn([]string{"int start", "int end = length"}, "string", "Alias for substring."),
			"split":              Fn([]string{"string separator"}, "list<string>", "Split by separator."),
			"replace":            Fn([]string{"string from", "string to", "int count = -1"}, "string", "Replace occurrences; count limits how many (all by default)."),
			"splitRegex":         Fn([]string{"string pattern"}, "list<string>", "Split by a regex pattern."),
			"replaceRegex":       Fn([]string{"string pattern", "string replacement"}, "string", "Replace all regex matches; $1 / $2 capture-group references in replacement supported."),
			"matchesRegex":       Fn([]string{"string pattern"}, "bool", "Test whether the string contains a regex match."),
			"trim":               Fn([]string{}, "string", "Remove surrounding whitespace, or any of the given characters.").Or("string chars"),
			"trimStart":          Fn([]string{}, "string", "Remove leading whitespace, or any of the given characters.").Or("string chars"),
			"trimEnd":            Fn([]string{}, "string", "Remove trailing whitespace, or any of the given characters.").Or("string chars"),
			"padStart":           Fn([]string{"int width", "string pad = \" \""}, "string", "Left-pad to a width."),
			"padEnd":             Fn([]string{"int width", "string pad = \" \""}, "string", "Right-pad to a width."),
			"repeat":             Fn([]string{"int count"}, "string", "Concatenate N copies."),
			"lower":              Fn([]string{}, "string", "Lowercase; with n, only the first n characters (the last -n when negative).").Or("int n"),
			"upper":              Fn([]string{}, "string", "Uppercase; with n, only the first n characters (the last -n when negative).").Or("int n"),
			"capitalize":         Fn([]string{}, "string", "Upper-case the first character, lower-case the rest."),
			"title":              Fn([]string{}, "string", "Title-case each whitespace-separated word."),
			"isBlank":            Fn([]string{}, "bool", "True when empty or only whitespace."),
			"lines":              Fn([]string{}, "list<string>", "Split on line boundaries (handles LF and CRLF; no trailing empty)."),
			"removePrefix":       Fn([]string{"string prefix"}, "string", "Strip the prefix if present, else unchanged."),
			"removeSuffix":       Fn([]string{"string suffix"}, "string", "Strip the suffix if present, else unchanged."),
			"equalsIgnoreCase":   Fn([]string{"string other"}, "bool", "Case-insensitive equality."),
			"containsIgnoreCase": Fn([]string{"string needle"}, "bool", "Case-insensitive substring test."),
			"chars":              Fn([]string{}, "list<string>", "List of single-character substrings."),
			"get":                Fn([]string{"int index"}, "?string", "Character at position (negative counts from the end), or null when out of range."),
			"codePointAt":        Fn([]string{"int index"}, "?int", "Unicode code point at a character index (negative counts from the end), or null when out of range."),
			"codePoints":         Fn([]string{}, "list<int>", "List of Unicode code points (the ord of each character)."),
			"graphemes":          Fn([]string{}, "list<string>", "List of grapheme clusters (user-perceived characters; combining marks and emoji ZWJ sequences stay together)."),
			"graphemeLength":     Fn([]string{}, "int", "Number of grapheme clusters (the user-perceived character count)."),
			"truncateGraphemes":  Fn([]string{"int count"}, "string", "The first count grapheme clusters as a string (the whole string if shorter)."),
			"format":             Fn([]string{"...any args"}, "string", "printf-style format using % placeholders."),
			"toString":           Fn([]string{}, "string", "Identity."),
			"toIntOrNull":        Fn([]string{"int base = 10"}, "?int", "Parses an integer or returns null; without an explicit base uses the same literal syntax as toInt(). Invalid base arguments throw ValueError."),
			"toDecimalOrNull":    Fn([]string{}, "?decimal", "Parses an exact decimal or returns null for invalid text."),
			"toFloatOrNull":      Fn([]string{}, "?float", "Parses a float or returns null for invalid or out-of-range text."),
			"toInt":              Fn([]string{"int base = 10"}, "int", "Parse as int in base 2-36."),
			"toFloat":            Fn([]string{}, "float", "Parse as float."),
			"toDecimal":          Fn([]string{"int places = exact"}, "decimal", "Parse as decimal, optionally rounded to places digits."),
			"toBool":             Fn([]string{}, "bool", "Parse as bool (true/false)."),
			"isInt":              Fn([]string{}, "bool", "True if toInt would succeed (same parse)."),
			"isDecimal":          Fn([]string{}, "bool", "True if toDecimal would succeed (same parse)."),
			"isNumeric":          Fn([]string{}, "bool", "True if parses as int or decimal."),
			"isDigits":           Fn([]string{}, "bool", "True if non-empty and every character is an ASCII digit 0-9."),
			"isAlpha":            Fn([]string{}, "bool", "True if non-empty and every character is an ASCII letter."),
			"isAlphanumeric":     Fn([]string{}, "bool", "True if non-empty and every character is an ASCII letter or digit."),
			"isLower":            Fn([]string{}, "bool", "True if it has an ASCII letter and no ASCII uppercase letters."),
			"isUpper":            Fn([]string{}, "bool", "True if it has an ASCII letter and no ASCII lowercase letters."),
			"isAscii":            Fn([]string{}, "bool", "True if non-empty and every character is 7-bit ASCII."),
			"isHex":              Fn([]string{}, "bool", "True if non-empty and every character is a hex digit (no 0x prefix)."),
			"isUuid":             Fn([]string{}, "bool", "True if 8-4-4-4-12 hyphenated hex digits, any version or case."),
			"isEmail":            Fn([]string{}, "bool", "True if a pragmatic local@domain.tld address with no whitespace."),
			"isUrl":              Fn([]string{}, "bool", "True if an absolute URL with a scheme and host."),
			"isUtf8":             Fn([]string{}, "bool", "True if the string holds valid UTF-8 (strings from bytes.rawString may not)."),
			"words":              Fn([]string{}, "list<string>", "Words split at non-alphanumerics and case changes; acronyms stay whole."),
			"snakeCase":          Fn([]string{}, "string", "Words joined lowercase with underscores."),
			"camelCase":          Fn([]string{}, "string", "Words joined as camelCase."),
			"kebabCase":          Fn([]string{}, "string", "Words joined lowercase with hyphens."),
			"slugify":            Fn([]string{}, "string", "URL slug: accents stripped, lowercase ASCII letters/digits joined by hyphens."),
			"center":             Fn([]string{"int width", "string pad = \" \""}, "string", "Centre within width characters; extra padding goes on the right."),
			"wrap":               Fn([]string{"int width"}, "list<string>", "Greedy word wrap to width characters; over-long words keep their own line."),
			"count":              Fn([]string{"string needle"}, "int", "Number of non-overlapping occurrences."),
			"reverse":            Fn([]string{}, "string", "Reversed string."),
		}
	}),
	"int": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"abs":          Fn([]string{}, "int", "Absolute value."),
			"sign":         Fn([]string{}, "int", "-1, 0, or 1 by sign."),
			"clamp":        Fn([]string{"int lo", "int hi"}, "int", "Constrain to [lo, hi]."),
			"isBetween":    Fn([]string{"number lo", "number hi"}, "bool", "True if lo <= value <= hi; throws ValueError when lo > hi."),
			"gcd":          Fn([]string{"int other"}, "int", "Greatest common divisor (never negative)."),
			"lcm":          Fn([]string{"int other"}, "int", "Least common multiple (never negative; 0 if either is 0)."),
			"digits":       Fn([]string{}, "list<int>", "Decimal digits of the absolute value."),
			"isPowerOfTwo": Fn([]string{}, "bool", "True if a positive power of two."),
			"bitCount":     Fn([]string{}, "int", "Number of 1 bits in the absolute value."),
			"isPositive":   Fn([]string{}, "bool", "True if > 0."),
			"isNegative":   Fn([]string{}, "bool", "True if < 0."),
			"isZero":       Fn([]string{}, "bool", "True if == 0."),
			"isEven":       Fn([]string{}, "bool", "True if divisible by 2."),
			"isOdd":        Fn([]string{}, "bool", "True if not divisible by 2."),
			"toString":     Fn([]string{"int base = 10"}, "string", "Format in base 2-36 (lowercase a-z for digits > 9)."),
			"toFloat":      Fn([]string{}, "float", "Convert to float."),
			"toDecimal":    Fn([]string{"int places = exact"}, "decimal", "Convert to decimal, optionally rounded to places digits."),
			"toBool":       Fn([]string{}, "bool", "Non-zero -> true."),
		}
	}),
	"float": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"abs":        Fn([]string{}, "float", "Absolute value."),
			"sign":       Fn([]string{}, "int", "-1, 0, or 1 by sign."),
			"clamp":      Fn([]string{"float lo", "float hi"}, "float", "Constrain to [lo, hi]."),
			"isBetween":  Fn([]string{"number lo", "number hi"}, "bool", "True if lo <= value <= hi (false for NaN); throws ValueError when lo > hi."),
			"isCloseTo":  Fn([]string{"number other", "number relTol = 1e-9", "number absTol = 0"}, "bool", "True if |a-b| <= max(relTol * max(|a|, |b|), absTol)."),
			"round":      Fn([]string{"int places = 0"}, "float", "Round to places digits (half away from zero)."),
			"floor":      Fn([]string{"int places = 0"}, "float", "Round down to places digits."),
			"ceil":       Fn([]string{"int places = 0"}, "float", "Round up to places digits."),
			"truncate":   Fn([]string{"int places = 0"}, "float", "Round toward zero to places digits."),
			"isPositive": Fn([]string{}, "bool", "True if > 0."),
			"isNegative": Fn([]string{}, "bool", "True if < 0."),
			"isZero":     Fn([]string{}, "bool", "True if == 0."),
			"isNaN":      Fn([]string{}, "bool", "True if NaN."),
			"isInf":      Fn([]string{}, "bool", "True if infinite."),
			"isInt":      Fn([]string{}, "bool", "True if a finite whole number."),
			"toString":   Fn([]string{}, "string", "Decimal string."),
			"toInt":      Fn([]string{}, "int", "Truncates toward zero to an exact int; NaN and infinity throw ValueError."),
			"toDecimal":  Fn([]string{"int places = exact"}, "decimal", "Convert to decimal, optionally rounded to places digits."),
			"toBool":     Fn([]string{}, "bool", "Non-zero -> true."),
		}
	}),
	"decimal": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"abs":        Fn([]string{}, "decimal", "Absolute value."),
			"sign":       Fn([]string{}, "int", "-1, 0, or 1 by sign."),
			"clamp":      Fn([]string{"decimal lo", "decimal hi"}, "decimal", "Constrain to [lo, hi]."),
			"isBetween":  Fn([]string{"number lo", "number hi"}, "bool", "True if lo <= value <= hi; throws ValueError when lo > hi."),
			"round":      Fn([]string{"int places = 0"}, "decimal", "Round to places digits (half away from zero)."),
			"floor":      Fn([]string{"int places = 0"}, "decimal", "Round down to places digits."),
			"ceil":       Fn([]string{"int places = 0"}, "decimal", "Round up to places digits."),
			"truncate":   Fn([]string{"int places = 0"}, "decimal", "Round toward zero to places digits."),
			"isPositive": Fn([]string{}, "bool", "True if > 0."),
			"isNegative": Fn([]string{}, "bool", "True if < 0."),
			"isZero":     Fn([]string{}, "bool", "True if == 0."),
			"isInt":      Fn([]string{}, "bool", "True if a whole number (denominator 1)."),
			"format":     Fn([]string{"int scale"}, "string", "Fixed-scale string formatting."),
			"toString":   Fn([]string{"int scale = default"}, "string", "Default display (up to 10 places, trailing zeros dropped), or exactly scale places when given."),
			"toInt":      Fn([]string{}, "int", "Truncate to int."),
			"toFloat":    Fn([]string{}, "float", "Convert to float (may lose precision)."),
			"toDecimal":  Fn([]string{"int places = exact"}, "decimal", "Copy, optionally rounded to places digits."),
			"toBool":     Fn([]string{}, "bool", "Non-zero -> true."),
		}
	}),
	"bool": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"not":      Fn([]string{}, "bool", "Logical negation."),
			"toString": Fn([]string{}, "string", "\"true\" or \"false\"."),
			"toInt":    Fn([]string{}, "int", "true -> 1, false -> 0."),
			"toBool":   Fn([]string{}, "bool", "Identity."),
		}
	}),
	"bytes": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":      Fn([]string{}, "int", "Number of bytes."),
			"isEmpty":     Fn([]string{}, "bool", "True when length is zero."),
			"contains":    Fn([]string{"bytes|int needle"}, "bool", "Substring or byte-value check."),
			"isUtf8":      Fn([]string{}, "bool", "True if the bytes are valid UTF-8 (toString would succeed)."),
			"startsWith":  Fn([]string{"bytes|int prefix"}, "bool", "True if the bytes begin with prefix (bytes or one byte value)."),
			"endsWith":    Fn([]string{"bytes|int suffix"}, "bool", "True if the bytes end with suffix (bytes or one byte value)."),
			"indexOf":     Fn([]string{"bytes|int needle"}, "int", "Index of the first match, or -1."),
			"toString":    Fn([]string{}, "string", "Decodes valid UTF-8; throws on invalid bytes."),
			"toHex":       Fn([]string{}, "string", "Lowercase hex."),
			"toList":      Fn([]string{}, "list<int>", "List of byte values (0-255)."),
			"get":         Fn([]string{"int index"}, "?int", "Byte value at position (0-255; negative counts from the end), or null when out of range."),
			"slice":       Fn([]string{"int start", "int end = length"}, "bytes", "Fresh bytes value for the [start, end) range. Negative indices count from the end; out-of-range bounds clamp."),
			"toBase64":    Fn([]string{}, "string", "Standard Base64."),
			"toBase64Url": Fn([]string{}, "string", "Unpadded URL-safe Base64 (RFC 4648 section 5)."),
		}
	}),
	"list": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":         Fn([]string{}, "int", "Number of elements."),
			"isEmpty":        Fn([]string{}, "bool", "True when length is zero."),
			"contains":       Fn([]string{"any value"}, "bool", "Linear-scan membership check."),
			"push":           Fn([]string{"any value"}, "list<any>", "Appends value in place and returns the list, so pushes chain. Honours the declared element type (TypeError); raises ImmutableError on frozen lists."),
			"prepend":        Fn([]string{"any value"}, "list<any>", "Inserts value at the front in place; returns the list."),
			"fill":           Fn([]string{"any value", "int count"}, "list<any>", "Appends count copies of value in place and returns the list. Honours the declared element type (TypeError); count must be >= 0; raises ImmutableError on frozen lists."),
			"unshift":        Fn([]string{"any value"}, "list<any>", "Alias for prepend."),
			"pop":            Fn([]string{}, "list<any>", "Removes the last element in place (no-op when empty); returns the list."),
			"shift":          Fn([]string{}, "list<any>", "Removes the first element in place (no-op when empty); returns the list."),
			"takeFirst":      Fn([]string{}, "any", "Removes and returns the first element; ValueError when empty."),
			"takeLast":       Fn([]string{}, "any", "Removes and returns the last element; ValueError when empty."),
			"takeAt":         Fn([]string{"int index"}, "any", "Removes and returns the element at index (negative counts from the end)."),
			"remove":         Fn([]string{"any value"}, "list<any>", "Removes the first occurrence of value in place (no-op if absent); returns the list."),
			"append":         Fn([]string{"any value"}, "void", "Appends value in place. Aliases of the same list see the change. Honours the declared element type; rejects with TypeError on mismatch. Raises ImmutableError on frozen lists."),
			"extend":         Fn([]string{"list<any> other"}, "void", "Appends every element of other in place. Honours the declared element type; rejects with TypeError on mismatch. Raises ImmutableError on frozen lists."),
			"clear":          Fn([]string{}, "void", "Empties the list in place. Raises ImmutableError on frozen lists."),
			"get":            Fn([]string{"int index"}, "any", "Element at position (negative counts from the end), or null when out of range."),
			"set":            Fn([]string{"int index", "any value"}, "void", "Sets the element at index in place. Raises ImmutableError on frozen lists."),
			"indexOf":        Fn([]string{"any value"}, "int", "First index of value, or -1."),
			"lastIndexOf":    Fn([]string{"any value"}, "int", "Last index of value, or -1."),
			"search":         Fn([]string{"any value"}, "list<int>", "Indices of every element equal to value, or where the callable predicate returns true."),
			"searchPattern":  Fn([]string{"string pattern"}, "list<int>", "Indices of every string element matching the regex."),
			"slice":          Fn([]string{"int start", "int end = length"}, "list<any>", "Sub-list."),
			"reverse":        Fn([]string{}, "list<any>", "Reverses in place; returns the list."),
			"reversed":       Fn([]string{}, "list<any>", "Returns a reversed copy; receiver unchanged."),
			"sort":           Fn([]string{"func compare = null"}, "list<any>", "Sorts in place and returns the list. No argument = natural order; with a callback, either a less-than predicate (a, b) -> bool or a three-way comparator (a, b) -> int (e.g. string.compare)."),
			"sorted":         Fn([]string{"func compare = null"}, "list<any>", "Sorted copy; receiver unchanged (same optional callback as sort)."),
			"map":            Fn([]string{"func transform"}, "list<any>", "Apply transform to each element."),
			"filter":         Fn([]string{"func predicate"}, "list<any>", "Keep elements matching predicate."),
			"reduce":         Fn([]string{"func combine", "any initial"}, "any", "Left fold."),
			"find":           Fn([]string{"func predicate"}, "any", "First element matching predicate, or null."),
			"any":            Fn([]string{"func predicate"}, "bool", "True if any element matches."),
			"all":            Fn([]string{"func predicate"}, "bool", "True if every element matches."),
			"count":          Fn([]string{"func predicate"}, "int", "Number of elements matching predicate."),
			"join":           Fn([]string{"string separator"}, "string", "Concatenate as strings."),
			"first":          Fn([]string{}, "any", "First element or null."),
			"last":           Fn([]string{}, "any", "Last element or null."),
			"copy":           Fn([]string{}, "list<any>", "Shallow copy."),
			"deepCopy":       Fn([]string{}, "list<any>", "Deep copy (nested containers and objects cloned recursively; runs each copied object's __clone hook)."),
			"toList":         Fn([]string{}, "list<any>", "Identity (returns the list)."),
			"insert":         Fn([]string{"int index", "any value"}, "list<any>", "Inserts value before index in place; returns the list."),
			"removeAt":       Fn([]string{"int index"}, "list<any>", "Removes the element at index in place; returns the list."),
			"concat":         Fn([]string{"list<any> other"}, "list<any>", "Returns a new list with other appended."),
			"flatten":        Fn([]string{}, "list<any>", "Flattens one level of nested lists."),
			"unique":         Fn([]string{}, "list<any>", "Returns distinct elements, order preserved."),
			"findLast":       Fn([]string{"func predicate"}, "any", "Last matching element, or null."),
			"partition":      Fn([]string{"func predicate"}, "list<list<any>>", "Splits into [matching, non-matching]."),
			"chunk":          Fn([]string{"int size"}, "list<list<any>>", "Splits into fixed-size sublists."),
			"groupBy":        Fn([]string{"func key"}, "dict<any, list<any>>", "Groups elements by key function."),
			"indexBy":        Fn([]string{"func predicate"}, "int", "Index of the first element matching the predicate, or -1."),
			"frequencies":    Fn([]string{}, "dict<any, int>", "Counts occurrences of each element."),
			"mode":           Fn([]string{}, "any", "Most frequent element, or null when empty."),
			"sortBy":         Fn([]string{"func key", "bool descending = false"}, "list<any>", "Sorts in place by key (pass true for descending); returns the list."),
			"maxBy":          Fn([]string{"func key"}, "any", "Element with the greatest key value, or null when empty."),
			"minBy":          Fn([]string{"func key"}, "any", "Element with the least key value, or null when empty."),
			"sumBy":          Fn([]string{"func key"}, "number", "Sum of key values: float if any key is a float; otherwise the exact sum, int when whole (0 when empty), else decimal."),
			"averageBy":      Fn([]string{"func key"}, "?decimal", "Exact decimal mean of key values; null when empty."),
			"topK":           Fn([]string{"int k"}, "list<any>", "The k greatest elements."),
			"bottomK":        Fn([]string{"int k"}, "list<any>", "The k least elements."),
			"topBy":          Fn([]string{"func key", "int k"}, "list<any>", "The k elements with the greatest key value."),
			"binarySearch":   Fn([]string{"any value"}, "int", "Index of value in a sorted list, or -1."),
			"binarySearchBy": Fn([]string{"func key", "any target"}, "int", "Index of the element whose key equals target in a list sorted by that key, or -1."),
			"lowerBound":     Fn([]string{"any value"}, "int", "First index >= value in a sorted list."),
			"upperBound":     Fn([]string{"any value"}, "int", "First index > value in a sorted list."),
			"difference":     Fn([]string{"list<any> other"}, "list<any>", "Elements not in other."),
			"differenceBy":   Fn([]string{"list<any> other", "func key"}, "list<any>", "Difference compared by key function."),
			"intersection":   Fn([]string{"list<any> other"}, "list<any>", "Elements also in other."),
			"intersectionBy": Fn([]string{"list<any> other", "func key"}, "list<any>", "Intersection compared by key function."),
			"containsBy":     Fn([]string{"any value", "func key"}, "bool", "True when key(element) equals value for any element."),
			"zip":            Fn([]string{"list<any> other"}, "list<list<any>>", "Pairs elements positionally with other."),
			"zipWith":        Fn([]string{"list<any> other", "func combine"}, "list<any>", "Combines elements positionally with other."),
			"flatMap":        Fn([]string{"func transform"}, "list<any>", "Maps each element to a list and concatenates the results."),
			"enumerate":      Fn([]string{}, "list<list<any>>", "Pairs each element with its index: [[0, x0], [1, x1], ...]. Use with `for i, v in xs.enumerate()`."),
			"uniqueBy":       Fn([]string{"func key"}, "list<any>", "Removes duplicates compared by key function (keeps first)."),
			"takeWhile":      Fn([]string{"func predicate"}, "list<any>", "Leading elements while the predicate holds."),
			"dropWhile":      Fn([]string{"func predicate"}, "list<any>", "Remaining elements after the leading run where the predicate holds."),
			"windowed":       Fn([]string{"int size", "int step = 1"}, "list<list<any>>", "Overlapping sliding windows of the given size (full windows only)."),
			"unzip":          Fn([]string{}, "list<list<any>>", "Inverse of zip: a list of pairs becomes [firsts, seconds]."),
			"scan":           Fn([]string{"any initial", "func combine"}, "list<any>", "Running reduce: the initial value plus each successive accumulation."),
			"toString":       Fn([]string{}, "string", "Same text as `as string`."),
		}
	}),
	"dict": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":          Fn([]string{}, "int", "Number of entries."),
			"isEmpty":         Fn([]string{}, "bool", "True when length is zero."),
			"contains":        Fn([]string{"any key"}, "bool", "Membership check on keys (alias of hasKey)."),
			"hasKey":          Fn([]string{"any key"}, "bool", "Membership check on keys."),
			"get":             Fn([]string{"any key"}, "any", "Value or null."),
			"set":             Fn([]string{"any key", "any value"}, "void", "Sets key=value in place. Raises ImmutableError on frozen dicts."),
			"insert":          Fn([]string{"any key", "any value"}, "void", "Alias for set."),
			"delete":          Fn([]string{"any key"}, "void", "Removes the entry for key in place. No-op if absent. Raises ImmutableError on frozen dicts."),
			"remove":          Fn([]string{"any key"}, "void", "Alias for delete."),
			"clear":           Fn([]string{}, "void", "Empties the dict in place. Raises ImmutableError on frozen dicts."),
			"keys":            Fn([]string{}, "list<any>", "All keys."),
			"values":          Fn([]string{}, "list<any>", "All values."),
			"search":          Fn([]string{"any value"}, "list<any>", "Keys whose value equals value, or where the callable predicate (over the value) returns true."),
			"searchPattern":   Fn([]string{"string pattern"}, "list<any>", "Keys whose string value matches the regex."),
			"items":           Fn([]string{}, "list<list<any>>", "All [key, value] pairs."),
			"entries":         Fn([]string{}, "list<list<any>>", "Alias for items."),
			"merge":           Fn([]string{"dict<any, any> other"}, "dict<any, any>", "Right-biased merge returning a new dict."),
			"filter":          Fn([]string{"func predicate"}, "dict<any, any>", "Entries where predicate(key, value) returns true."),
			"mapValues":       Fn([]string{"func transform"}, "dict<any, any>", "Same keys with transform(value) as each value."),
			"any":             Fn([]string{"func predicate"}, "bool", "True if predicate(key, value) holds for some entry."),
			"all":             Fn([]string{"func predicate"}, "bool", "True if predicate(key, value) holds for every entry."),
			"pick":            Fn([]string{"list<any> keys"}, "dict<any, any>", "Only the named keys (missing keys are skipped)."),
			"omit":            Fn([]string{"list<any> keys"}, "dict<any, any>", "Every entry except the named keys."),
			"invert":          Fn([]string{}, "dict<any, any>", "Values become keys; throws ValueError on a duplicate value."),
			"copy":            Fn([]string{}, "dict<any, any>", "Shallow copy."),
			"deepCopy":        Fn([]string{}, "dict<any, any>", "Deep copy (nested containers and objects cloned recursively; runs each copied object's __clone hook)."),
			"bfs":             Fn([]string{"any start"}, "list<any>", "Breadth-first traversal treating the dict as an adjacency map (keys -> list of neighbours)."),
			"dfs":             Fn([]string{"any start"}, "list<any>", "Depth-first traversal of the adjacency map."),
			"shortestPath":    Fn([]string{"any from", "any to"}, "?list<any>", "Shortest path between two nodes in the adjacency map, or null when unreachable."),
			"topologicalSort": Fn([]string{}, "list<any>", "Topological ordering of the adjacency map; raises on a cycle."),
			"toString":        Fn([]string{}, "string", "Same text as `as string`."),
		}
	}),
	"set": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":              Fn([]string{}, "int", "Number of elements."),
			"isEmpty":             Fn([]string{}, "bool", "True when length is zero."),
			"contains":            Fn([]string{"any value"}, "bool", "Membership check."),
			"add":                 Fn([]string{"any value"}, "set<any>", "Adds value in place; returns the set."),
			"remove":              Fn([]string{"any value"}, "set<any>", "Removes value in place; returns the set."),
			"union":               Fn([]string{"set<any> other"}, "set<any>", "Union."),
			"intersection":        Fn([]string{"set<any> other"}, "set<any>", "Intersection."),
			"difference":          Fn([]string{"set<any> other"}, "set<any>", "Asymmetric difference."),
			"symmetricDifference": Fn([]string{"set<any> other"}, "set<any>", "Elements in exactly one of the two sets."),
			"isSubsetOf":          Fn([]string{"set<any> other"}, "bool", "True if every element is in other."),
			"isSupersetOf":        Fn([]string{"set<any> other"}, "bool", "True if every element of other is in this set."),
			"isDisjointFrom":      Fn([]string{"set<any> other"}, "bool", "True if the sets share no element."),
			"filter":              Fn([]string{"func predicate"}, "set<any>", "Elements where predicate returns true."),
			"map":                 Fn([]string{"func transform"}, "set<any>", "Set of transform results (duplicates collapse)."),
			"any":                 Fn([]string{"func predicate"}, "bool", "True if predicate holds for some element."),
			"all":                 Fn([]string{"func predicate"}, "bool", "True if predicate holds for every element."),
			"copy":                Fn([]string{}, "set<any>", "Shallow copy."),
			"deepCopy":            Fn([]string{}, "set<any>", "Deep copy (nested containers and objects cloned recursively; runs each copied object's __clone hook)."),
			"toList":              Fn([]string{}, "list<any>", "Materialise as a list."),
			"toString":            Fn([]string{}, "string", "Same text as `as string`."),
		}
	}),
	"range": lazy(func() map[string]FunctionDoc {
		return map[string]FunctionDoc{
			"length":   Fn([]string{}, "int", "Number of values in the range."),
			"start":    Fn([]string{}, "int", "Inclusive start."),
			"end":      Fn([]string{}, "int", "End bound: included for a..b, excluded for a..<b."),
			"step":     Fn([]string{}, "int", "Step value (default 1)."),
			"contains": Fn([]string{"int value"}, "bool", "Membership check."),
			"toList":   Fn([]string{}, "list<int>", "Materialise as a list."),
			"first":    Fn([]string{}, "?int", "First value, or null when empty."),
			"last":     Fn([]string{}, "?int", "Last value, or null when empty."),
			"isEmpty":  Fn([]string{}, "bool", "True when the range yields no values."),
			"toString": Fn([]string{}, "string", "Same text as `as string`."),
		}
	}),
}

// PrimitiveTypeNames are the type keywords CatalogPrimitiveMethods is keyed by.
var PrimitiveTypeNames = map[string]struct{}{
	"string": {}, "int": {}, "float": {}, "decimal": {}, "bool": {},
	"bytes": {}, "list": {}, "dict": {}, "set": {}, "range": {},
}

// lazyDoc defers building a catalog table until first lookup; built eagerly, the catalog costs ~0.9 MB of init code and 0.7 MB of heap.
type lazyDoc[T any] struct {
	once  sync.Once
	build func() T
	value T
}

func (l *lazyDoc[T]) get() T {
	l.once.Do(func() { l.value = l.build() })
	return l.value
}

func lazy[T any](build func() T) *lazyDoc[T] {
	return &lazyDoc[T]{build: build}
}

func module(build func() ModuleDoc) *lazyDoc[ModuleDoc] {
	return lazy(func() ModuleDoc {
		mod := build()
		for name, doc := range mod.Functions {
			doc.Name = name
			mod.Functions[name] = doc
		}
		return mod
	})
}

// StdlibModuleDoc returns one module's catalog entry, building only that module.
func StdlibModuleDoc(module string) (ModuleDoc, bool) {
	entry, ok := stdlibCatalog[module]
	if !ok {
		return ModuleDoc{}, false
	}
	return entry.get(), true
}

// StdlibCatalog returns every module's catalog entry.
var StdlibCatalog = sync.OnceValue(func() map[string]ModuleDoc {
	out := make(map[string]ModuleDoc, len(stdlibCatalog))
	for name, entry := range stdlibCatalog {
		out[name] = entry.get()
	}
	return out
})

// PrimitiveMethodDocs returns one primitive type's method docs, building only that type's table.
func PrimitiveMethodDocs(typeName string) map[string]FunctionDoc {
	entry, ok := primitiveMethodDocs[typeName]
	if !ok {
		return nil
	}
	return entry.get()
}

// CatalogPrimitiveMethods returns every primitive type's method docs.
var CatalogPrimitiveMethods = sync.OnceValue(func() map[string]map[string]FunctionDoc {
	out := make(map[string]map[string]FunctionDoc, len(primitiveMethodDocs))
	for name, entry := range primitiveMethodDocs {
		out[name] = entry.get()
	}
	return out
})

var stdlibCatalog = map[string]*lazyDoc[ModuleDoc]{
	"args": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse": Fn([]string{"list<string> argv", "dict<string, any> spec"}, "dict<string, any>", "Parses command-line options."),
			"help":  Fn([]string{"string name", "dict<string, any> spec"}, "string", "Builds usage text for program name from an option specification."),
		}}
	}),
	"amqp": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"dial":            Fn([]string{"string url"}, "AmqpConnectionHandle", "Opens an AMQP 0.9.1 connection. Returns a connection handle. Prefer messaging.connect({driver: \"rabbitmq\", ...}) for the high-level API."),
			"channel":         Fn([]string{"AmqpConnectionHandle connection"}, "AmqpChannelHandle", "Opens a channel on a connection. Returns a channel handle."),
			"declareQueue":    Fn([]string{"AmqpChannelHandle channel", "string name", "dict<string, any> opts = {}"}, "dict<string, any>", "Declares a queue (durable by default). Returns {name, messages, consumers}."),
			"declareExchange": Fn([]string{"AmqpChannelHandle channel", "string name", "string kind", "dict<string, any> opts = {}"}, "void", "Declares an exchange (kind: direct/fanout/topic/headers)."),
			"queueBind":       Fn([]string{"AmqpChannelHandle channel", "string queue", "string exchange", "string routingKey"}, "void", "Binds a queue to an exchange with a routing key."),
			"publish":         Fn([]string{"AmqpChannelHandle channel", "string exchange", "string routingKey", "any body", "dict<string, any> opts = {}"}, "void", "Publishes a message. opts: contentType, persistent (default true), messageId."),
			"get":             Fn([]string{"AmqpChannelHandle channel", "string queue", "bool autoAck = false"}, "?dict<string, any>", "Non-blocking get; returns null if no message. The dict carries body, deliveryTag, messageId (empty when the producer set none), contentType, routingKey, exchange, redelivered, and deliveryCount (null when unknown)."),
			"ack":             Fn([]string{"AmqpChannelHandle channel", "int deliveryTag"}, "void", "Acknowledges a delivery."),
			"nack":            Fn([]string{"AmqpChannelHandle channel", "int deliveryTag", "bool requeue = true"}, "void", "Rejects a delivery; requeue false dead-letters it when the queue has a dead-letter exchange, else drops it."),
			"close":           Fn([]string{"AmqpConnectionHandle|AmqpChannelHandle handle"}, "void", "Closes a connection or channel handle."),
		}}
	}),
	"kafka": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"writer": Fn([]string{"dict<string, any> opts"}, "KafkaWriterHandle", "Creates a Kafka producer. opts.brokers (list<string>) and opts.topic required. Returns a writer handle. Prefer messaging.connect({driver: \"kafka\", ...}) for the high-level API."),
			"write":  Fn([]string{"KafkaWriterHandle writer", "any value", "any key = null"}, "void", "Produces a record to the writer's topic. value is string or bytes. Optional key partitions by hash."),
			"reader": Fn([]string{"dict<string, any> opts"}, "KafkaReaderHandle", "Creates a Kafka consumer. opts.brokers, opts.topic, and opts.groupId required. Returns a reader handle."),
			"read":   Fn([]string{"KafkaReaderHandle reader", "int timeoutMs = 30000"}, "?dict<string, any>", "Fetches the next record assigned to the consumer group, or null on timeout. The dict carries value, key, topic, partition, offset. A negative timeoutMs raises ValueError."),
			"commit": Fn([]string{"KafkaReaderHandle reader"}, "void", "Commits the offset of the last fetched record."),
			"close":  Fn([]string{"KafkaWriterHandle|KafkaReaderHandle handle"}, "void", "Closes a writer or reader handle."),
		}}
	}),
	"metrics": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"inc":          Fn([]string{"string name", "any amount = 1", "dict<string, string> labels = {}"}, "float", "Increments a counter / gauge. When the metric was declared with labels, the labels arg picks the per-combo slot."),
			"set":          Fn([]string{"string name", "any value", "dict<string, string> labels = {}"}, "float", "Sets a counter / gauge to value. When the metric was declared with labels, the labels arg picks the per-combo slot."),
			"get":          Fn([]string{"string name", "dict<string, string> labels = {}"}, "float", "Reads a metric. A declared metric without labels sums every label set; a histogram reads as its sample count."),
			"snapshot":     Fn([]string{}, "dict<string, float>", "Returns every metric by name, as get(name) reads it."),
			"reset":        Fn([]string{"string name = \"\""}, "void", "Clears one metric's values (when name is given) or every metric's; declarations are kept."),
			"now":          Fn([]string{}, "int", "Returns an opaque monotonic timestamp token to pass to duration()."),
			"duration":     Fn([]string{"int start"}, "float", "Returns milliseconds elapsed since a now() timestamp."),
			"counter":      Fn([]string{"string name", "dict<string, any> opts = {}"}, "string", "Declares a counter. opts.help (string), opts.labels (list<string>) for label dimensions."),
			"gauge":        Fn([]string{"string name", "dict<string, any> opts = {}"}, "string", "Declares a gauge. opts.help (string), opts.labels (list<string>) for label dimensions."),
			"histogram":    Fn([]string{"string name", "dict<string, any> opts = {}"}, "string", "Declares a histogram. opts.help (string), opts.labels (list<string>), opts.buckets (list<float> ascending upper bounds)."),
			"observe":      Fn([]string{"string name", "any value", "dict<string, string> labels = {}"}, "void", "Records a histogram sample under the given label combination."),
			"toPrometheus": Fn([]string{}, "string", "Emits Prometheus v0.0.4 text; raises ValueError for invalid metric names without changing stored metrics. Legacy label-less metrics appear as untyped."),
		}}
	}),
	"trace": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"start":      Fn([]string{"string name", "dict<string, any> attrs = {}", "dict<string, any> opts = {}"}, "SpanHandle", "Starts a span. opts.parent (a previously returned span handle) makes the new span a child sharing the parent's traceId. Returns a span handle."),
			"event":      Fn([]string{"SpanHandle span", "string name", "dict<string, any> attrs = {}"}, "void", "Attaches an event to a span."),
			"end":        Fn([]string{"SpanHandle span"}, "dict<string, any>", "Finishes the span. Returns the span's full record."),
			"snapshot":   Fn([]string{}, "list<dict<string, any>>", "Returns the full list of recorded spans."),
			"reset":      Fn([]string{}, "void", "Clears every recorded span."),
			"toOtlpJson": Fn([]string{"dict<string, any> opts = {}"}, "string", "Serializes recorded spans to an OTLP/HTTP JSON request body. opts may set serviceName, scopeName, scopeVersion, and resource (dict<string, string>)."),
			"exportOtlp": Fn([]string{"string endpoint", "dict<string, any> opts = {}"}, "dict<string, any>", "POSTs every recorded span to an OTLP/HTTP collector at endpoint (e.g. http://localhost:4318); /v1/traces is appended automatically. opts may set serviceName, scopeName, scopeVersion, resource, headers, timeoutMs. Returns {status, ok}."),
		}}
	}),
	"async": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"waitAny": Fn([]string{"list<Task> tasks", "int timeoutMs"}, "int", "Waits for a completed task index or -1 on timeout without cancellation or consuming results; callers retain task ownership."),
			"run":     Fn([]string{"func task"}, "Task", "Starts asynchronous work."),
			"call":    Fn([]string{"func function", "...any args"}, "any", "Calls a function and returns its final value; an async function's body runs in the calling task, and a task it returns is waited for."),
			"sleep":   Fn([]string{"int milliseconds"}, "Task", "Completes after the requested delay."),
			"await":   Fn([]string{"Task task"}, "any", "Waits for an async task result."),
			"done":    Fn([]string{"Task task"}, "bool", "Reports whether a task has completed."),
			"all":     Fn([]string{"list<Task> tasks"}, "Task", "Waits for every task; fails fast and cancels the rest on the first error."),
			"race":    Fn([]string{"list<Task> tasks"}, "Task", "Returns the first task to complete; cancels the rest."),
			"timeout": Fn([]string{"Task task", "int milliseconds"}, "Task", "Cancels the task if it does not finish within the deadline."),
			"cancel":  Fn([]string{"Task task"}, "void", "Cancels a running task."),
			"token":   Fn([]string{}, "Task", "Returns a fresh uncompleted Task used as a pure cancellation signal (used by Timer/Ticker)."),
		}}
	}),
	"bytes": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"fromString":    Fn([]string{"string text", "string encoding = \"utf-8\""}, "bytes", "Encodes a string as bytes."),
			"fromList":      Fn([]string{"list<int> values"}, "bytes", "Builds bytes from a list of int byte values (0-255)."),
			"toString":      Fn([]string{"bytes data", "string encoding = \"utf-8\""}, "string", "Decodes valid UTF-8; throws on invalid bytes. utf-8 is the only supported encoding."),
			"rawString":     Fn([]string{"bytes data"}, "string", "Returns a byte-preserving string, including invalid UTF-8."),
			"fromHex":       Fn([]string{"string hex"}, "bytes", "Decodes hex text."),
			"toHex":         Fn([]string{"bytes data"}, "string", "Encodes bytes as hex text."),
			"fromBase64":    Fn([]string{"string text"}, "bytes", "Decodes base64 text."),
			"toBase64":      Fn([]string{"bytes data"}, "string", "Encodes bytes as standard base64 text."),
			"fromBase64Url": Fn([]string{"string text"}, "bytes", "Decodes URL-safe base64 text (padded or unpadded)."),
			"toBase64Url":   Fn([]string{"bytes data"}, "string", "Encodes bytes as unpadded URL-safe base64."),
			"concat":        Fn([]string{"...bytes parts"}, "bytes", "Concatenates any number of byte buffers in order."),
		}}
	}),
	"cli": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"readLine":       Fn([]string{"string label = \"\""}, "?string", "Reads a prompted line, preserving blank input and returning null at EOF."),
			"promptDecimal":  Fn([]string{"string label", "dict<string, any> options = {}"}, "?decimal", "Prompts for an exact decimal with shared validation; EOF or cancellation returns null."),
			"promptInt":      Fn([]string{"string label", "dict<string, any> options = {}"}, "?int", "Prompts until an integer passes min/max/choices/validate rules; returns null on EOF or a configured cancel token."),
			"withContext":    Fn([]string{"dict<string, any> options", "callable body"}, "any", "Runs a body with scoped stdin/stdout/stderr, terminal and quiet options; restores the previous context even on failure."),
			"isTerminal":     Fn([]string{"string stream = \"stderr\""}, "bool", "Reports whether the \"stdout\", \"stderr\" or \"stdin\" stream is a terminal, honoring the active context override; other stream names throw ValueError."),
			"prompt":         Fn([]string{"string label", "string default = \"\""}, "string", "Reads interactive console input."),
			"password":       Fn([]string{"string prompt = \"\""}, "string", "Reads masked console input."),
			"secret":         Fn([]string{"string prompt = \"\""}, "string", "Reads masked console input."),
			"confirm":        Fn([]string{"string label", "bool default = false"}, "bool", "Retries invalid yes/no answers, uses the default on blank input and raises IOError at EOF."),
			"choose":         Fn([]string{"string label", "list<string> choices", "?int defaultIndex = null"}, "string", "Retries invalid choices, uses a zero-based default on blank input and raises IOError at EOF."),
			"multiChoose":    Fn([]string{"string label", "list<string> choices", "list<int> preselected = []"}, "list<string>", "Selects multiple choices: an arrow-key checkbox UI on a TTY, numbered comma-separated input otherwise."),
			"style":          Fn([]string{"string text", "dict<string, any> options"}, "string", "Applies ANSI console styling; fg and bg take a color name, a 0-255 palette index or \"#rrggbb\", and invalid options throw ValueError."),
			"stripAnsi":      Fn([]string{"string text"}, "string", "Removes ANSI escape sequences."),
			"table":          Fn([]string{"list<any> rows", "any options = null"}, "string", "Formats rows using string columns or key/header/align/format/value descriptors; strict mode rejects missing keys."),
			"parseArgs":      Fn([]string{"list<string> argv", "dict<string, any> spec"}, "dict<string, any>", "Parses options with min/max/choices/validate rules; returns an error entry on rejection."),
			"help":           Fn([]string{"string name", "dict<string, any> spec"}, "string", "Builds usage text for program name from an option specification."),
			"spinnerTick":    Fn([]string{"int frameIndex", "string message"}, "int", "Renders one spinner frame to stderr; returns the next frame index (1.2.0). Use cli.widgets.Spinner for the OO wrapper."),
			"spinnerStop":    Fn([]string{"string finalMessage = \"\""}, "void", "Clears the spinner line (1.2.0)."),
			"progressRender": Fn([]string{"int current", "int total", "int width = 30", "string label = \"\""}, "void", "Renders an ANSI progress bar to stderr (1.2.0). Use cli.widgets.ProgressBar."),
			"progressFinish": Fn([]string{"string finalMessage = \"\""}, "void", "Clears the progress line (1.2.0)."),
		}}
	}),
	"cli.widgets": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"withProgress": Fn([]string{"int total", "string label", "callable body", "dict<string, any> options = {}"}, "any", "Runs a body with throttled terminal progress, cooperative cancellation, and guaranteed display cleanup."),
		}, Classes: map[string]string{
			"CancelledError":  "Catchable error raised by cooperative progress cancellation.",
			"ManagedProgress": "Scoped progress with advance/set, cancel/checkCancelled, and throttled terminal rendering. Obtain through withProgress.",
			"Spinner":         "Terminal spinner that renders to stderr (1.2.0). Construct with `Spinner(message)`; call `.tick()` periodically and `.stop(finalMessage?)` when done.",
			"ProgressBar":     "Terminal progress bar that renders to stderr (1.2.0). Construct with `ProgressBar(total, width = 30, label = \"\")`; call `.advance(n = 1)`, `.set(value)`, `.updateLabel(label)`, or `.finish(finalMessage?)`.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"ManagedProgress": {
				"cancel":         Fn([]string{}, "void", "Requests cooperative cancellation; checkCancelled or the next update raises CancelledError."),
				"checkCancelled": Fn([]string{}, "void", "Raises CancelledError when cancellation was requested."),
				"advance":        Fn([]string{"int n = 1"}, "void", "Checks cancellation and advances progress."),
				"set":            Fn([]string{"int value"}, "void", "Checks cancellation and sets progress, clamping to 0..total."),
				"updateLabel":    Fn([]string{"string label"}, "void", "Updates the label with throttled rendering."),
				"render":         Fn([]string{}, "void", "Renders when the terminal and throttle permit."),
				"finish":         Fn([]string{"string finalMessage = \"\""}, "void", "Clears a rendered progress display."),
			},
			"ProgressBar": {
				"advance":     Fn([]string{"int n = 1"}, "void", "Advances the progress bar by n steps."),
				"finish":      Fn([]string{"string finalMessage = \"\""}, "void", "Completes the progress bar with an optional final message."),
				"set":         Fn([]string{"int value"}, "void", "Sets the progress bar to an absolute value."),
				"updateLabel": Fn([]string{"string label"}, "void", "Replaces the progress bar label."),
			},
			"Spinner": {
				"stop":   Fn([]string{"string finalMessage = \"\""}, "void", "Stops the widget, printing an optional final message."),
				"tick":   Fn([]string{}, "void", "Renders the next spinner frame."),
				"update": Fn([]string{"string message"}, "void", "Replaces the spinner message."),
			},
		}}
	}),
	"collections": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"length":          Fn([]string{"list<any>|dict<any, any>|set<any>|string|bytes value"}, "int", "Returns the size of a collection, a string's length in characters, or a byte count."),
			"isEmpty":         Fn([]string{"list<any>|dict<any, any>|set<any>|string|bytes value"}, "bool", "Reports whether a collection, string or bytes value is empty."),
			"contains":        Fn([]string{"list<any>|dict<any, any>|set<any>|string|bytes collection", "any value"}, "bool", "Checks list/set membership, dict key presence, a substring, or a byte subsequence."),
			"containsBy":      Fn([]string{"list<any> values", "any value", "func key"}, "bool", "True when key(element) equals value for any element."),
			"reverse":         Fn([]string{"list<any>|string|bytes values"}, "list<any>|string|bytes", "Returns values in reverse order; a string reverses by character, bytes by byte."),
			"sort":            Fn([]string{"list<any> values"}, "list<any>", "Returns sorted values."),
			"sorted":          Fn([]string{"list<any> values", "func compare = null"}, "list<any>", "Sorted copy. No callback = natural order; callback is a less-than predicate (a,b)->bool or a three-way comparator (a,b)->int."),
			"sortBy":          Fn([]string{"list<any> values", "func keySelector", "bool descending = false"}, "list<any>", "Sorts the list in place by the selector's key and returns it; pass true to sort descending."),
			"join":            Fn([]string{"list<any> values", "string separator"}, "string", "Joins values into a string."),
			"range":           Fn([]string{"int start", "int end", "int step = 1"}, "generator<int>", "Lazy integer range; range(end) starts at 0.").Or("int end"),
			"take":            Fn([]string{"any iterable", "int count"}, "generator<any>", "Lazily yields the first count values from an iterable."),
			"map":             Fn([]string{"list<any> values", "func callback"}, "list<any>", "Maps values through a callback."),
			"lazyMap":         Fn([]string{"any iterable", "func callback"}, "generator<any>", "Lazy map that yields without materialising the full list."),
			"filter":          Fn([]string{"list<any> values", "func predicate"}, "list<any>", "Filters values by predicate."),
			"lazyFilter":      Fn([]string{"any iterable", "func predicate"}, "generator<any>", "Lazy filter that yields without materialising the full list."),
			"reduce":          Fn([]string{"list<any> values", "func reducer", "any initial"}, "any", "Reduces values to one result."),
			"find":            Fn([]string{"list<any> values", "func predicate"}, "any", "Returns the first matching value."),
			"findLast":        Fn([]string{"list<any> values", "func predicate"}, "any", "Returns the last matching value."),
			"any":             Fn([]string{"list<any> values", "func predicate"}, "bool", "Checks whether any value matches."),
			"all":             Fn([]string{"list<any> values", "func predicate"}, "bool", "Checks whether all values match."),
			"flatten":         Fn([]string{"list<any> nested"}, "list<any>", "Flattens one level of nesting."),
			"unique":          Fn([]string{"list<any> values"}, "list<any>", "Returns values with duplicates removed; preserves first occurrence."),
			"zip":             Fn([]string{"list<any> a", "list<any> b"}, "list<list<any>>", "Pairs values from both lists; output length is the shorter input."),
			"zipWith":         Fn([]string{"list<any> a", "list<any> b", "func combine"}, "list<any>", "Pairs and combines via callback."),
			"groupBy":         Fn([]string{"list<any> values", "func selector"}, "dict<any, list<any>>", "Groups values by selector."),
			"chunk":           Fn([]string{"list<any> values", "int size"}, "list<list<any>>", "Splits the list into sub-lists of size N (last may be shorter)."),
			"partition":       Fn([]string{"list<any> values", "func predicate"}, "list<list<any>>", "Splits into [matching, rest] lists."),
			"indexBy":         Fn([]string{"list<any> values", "func predicate"}, "int", "Index of the first value matching the predicate, or -1."),
			"binarySearch":    Fn([]string{"list<any> values", "any target"}, "int", "Searches a sorted list; -1 if not found."),
			"lowerBound":      Fn([]string{"list<any> values", "any target"}, "int", "Index of the first element >= target in a sorted list."),
			"upperBound":      Fn([]string{"list<any> values", "any target"}, "int", "Index of the first element > target in a sorted list."),
			"minBy":           Fn([]string{"list<any> values", "func keySelector"}, "any", "Element with the smallest selector key."),
			"maxBy":           Fn([]string{"list<any> values", "func keySelector"}, "any", "Element with the largest selector key."),
			"topBy":           Fn([]string{"list<any> values", "func keySelector", "int count"}, "list<any>", "Top N by selector key."),
			"topK":            Fn([]string{"list<any> values", "int count"}, "list<any>", "Returns the largest values."),
			"bottomK":         Fn([]string{"list<any> values", "int count"}, "list<any>", "Returns the smallest values."),
			"sumBy":           Fn([]string{"list<any> values", "func selector"}, "number", "Sum of selector results: float if any key is a float; otherwise the exact sum, int when whole (0 when empty), else decimal."),
			"averageBy":       Fn([]string{"list<any> values", "func selector"}, "?decimal", "Exact decimal mean of selector results; null when empty."),
			"frequencies":     Fn([]string{"list<any> values"}, "dict<any, int>", "Counts occurrences of each distinct value."),
			"mode":            Fn([]string{"list<any> values"}, "any", "Most frequent value; ties broken by first-seen."),
			"difference":      Fn([]string{"list<any> a", "list<any> b"}, "list<any>", "Values in a not present in b."),
			"differenceBy":    Fn([]string{"list<any> a", "list<any> b", "func selector"}, "list<any>", "Set difference using a selector for the comparison key."),
			"intersection":    Fn([]string{"list<any> a", "list<any> b"}, "list<any>", "Values common to both lists; preserves order from a."),
			"intersectionBy":  Fn([]string{"list<any> a", "list<any> b", "func selector"}, "list<any>", "Set intersection using a selector for the comparison key."),
			"flatMap":         Fn([]string{"list<any> values", "func transform"}, "list<any>", "Maps each element to a list and concatenates the results."),
			"enumerate":       Fn([]string{"list<any> values"}, "list<list<any>>", "Pairs each element with its index: [[0, x0], [1, x1], ...]."),
			"uniqueBy":        Fn([]string{"list<any> values", "func key"}, "list<any>", "Removes duplicates compared by key function (keeps first)."),
			"takeWhile":       Fn([]string{"list<any> values", "func predicate"}, "list<any>", "Leading elements while the predicate holds."),
			"dropWhile":       Fn([]string{"list<any> values", "func predicate"}, "list<any>", "Remaining elements after the leading run where the predicate holds."),
			"windowed":        Fn([]string{"list<any> values", "int size", "int step = 1"}, "list<list<any>>", "Overlapping sliding windows of the given size (full windows only)."),
			"unzip":           Fn([]string{"list<any> pairs"}, "list<list<any>>", "Inverse of zip: a list of pairs becomes [firsts, seconds]."),
			"scan":            Fn([]string{"list<any> values", "any initial", "func combine"}, "list<any>", "Running reduce: the initial value plus each successive accumulation."),
			"bfs":             Fn([]string{"dict<any, list<any>> graph", "any start"}, "list<any>", "Breadth-first traversal."),
			"dfs":             Fn([]string{"dict<any, list<any>> graph", "any start"}, "list<any>", "Depth-first traversal."),
			"topologicalSort": Fn([]string{"dict<any, list<any>> graph"}, "list<any>", "Topological sort; throws on a cycle."),
			"shortestPath":    Fn([]string{"dict<any, list<any>> graph", "any from", "any to"}, "?list<any>", "Shortest hop path from 'from' to 'to'; null when unreachable."),
		}}
	}),
	"db": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect":   Fn([]string{"string driver", "string dsn"}, "Connection", "Opens a database connection from a driver and DSN, a database URL (sqlite:, postgres://, postgresql://, mysql://; query options allowed), or an options dict.").Or("string url").Or("dict<string, any> options"),
			"open":      Fn([]string{"string driver", "string dsn"}, "ConnectionHandle", "Opens a database connection from a driver and DSN, a database URL (sqlite:, postgres://, postgresql://, mysql://; query options allowed), or an options dict.").Or("string url").Or("dict<string, any> options"),
			"driver":    Fn([]string{"ConnectionHandle|Connection conn"}, "string", "Returns the connection's normalized driver: sqlite, postgres or mysql."),
			"exec":      Fn([]string{"ConnectionHandle|Connection conn", "string sql", "...any args"}, "dict<string, int>", "Executes a statement; returns {rowsAffected, lastInsertId}."),
			"query":     Fn([]string{"ConnectionHandle|Connection conn", "string sql", "...any args"}, "list<dict<string, any>>", "Runs a query."),
			"prepare":   Fn([]string{"ConnectionHandle|Connection conn", "string sql"}, "StatementHandle", "Prepares a reusable statement."),
			"begin":     Fn([]string{"ConnectionHandle|Connection conn", "int timeoutMs = null", "dict<string, any> opts = {}"}, "TransactionHandle", "Starts a transaction with an optional deadline and explicit isolation: default/readCommitted/repeatableRead/serializable."),
			"commit":    Fn([]string{"TransactionHandle|Transaction tx"}, "void", "Commits a transaction."),
			"rollback":  Fn([]string{"TransactionHandle|Transaction tx"}, "void", "Rolls back a transaction."),
			"configure": Fn([]string{"ConnectionHandle|Connection conn", "dict<string, any> options"}, "void", "Configures connection pool options."),
			"stats":     Fn([]string{"ConnectionHandle|Connection conn"}, "dict<string, int>", "Returns connection statistics."),
			"optimize":  Fn([]string{"ConnectionHandle|Connection conn"}, "void", "Runs PRAGMA optimize on a sqlite connection."),
			"close":     Fn([]string{"ConnectionHandle|Connection conn"}, "void", "Closes a database connection."),
			"migrate":   Fn([]string{"ConnectionHandle|Connection conn", "list<dict<string, string>> migrations"}, "dict<string, list<string>>", "Applies each {id, sql} migration not yet recorded, in one transaction; returns applied and skipped ids."),
			"stmtExec":  Fn([]string{"StatementHandle|Statement stmt", "...any args"}, "dict<string, int>", "Executes a prepared statement; returns {rowsAffected, lastInsertId}."),
			"stmtQuery": Fn([]string{"StatementHandle|Statement stmt", "...any args"}, "list<dict<string, any>>", "Runs a prepared statement as a query and returns every row."),
			"stmtClose": Fn([]string{"StatementHandle|Statement stmt"}, "void", "Releases a prepared statement."),
			"txExec":    Fn([]string{"TransactionHandle|Transaction tx", "string sql", "...any args"}, "dict<string, int>", "Executes a statement within a transaction; returns {rowsAffected, lastInsertId}."),
			"txQuery":   Fn([]string{"TransactionHandle|Transaction tx", "string sql", "...any args"}, "list<dict<string, any>>", "Runs a query within a transaction and returns every row."),
		}, Classes: map[string]string{
			"Connection":  "Database connection. Open via db.connect(url), db.connect(driver, dsn) or db.Connection(...).",
			"Transaction": "In-flight SQL transaction. Returned by Connection.begin(); call .commit() or .rollback().",
			"Statement":   "Prepared SQL statement. Returned by Connection.prepare().",
			"Rows":        "Streamed query result. Iterate via .next() / .row() or call .all() to materialise.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Connection": {
				"driver":           Fn([]string{}, "string", "Returns the normalized driver: sqlite, postgres or mysql, without credentials."),
				"exec":             Fn([]string{"string sql", "...any args"}, "dict<string, int>", "Executes a non-query statement; returns {rowsAffected, lastInsertId}."),
				"query":            Fn([]string{"string sql", "...any args"}, "Rows", "Runs a query and returns a streaming Rows handle."),
				"queryOne":         Fn([]string{"string sql", "...any args"}, "any", "Runs a query and returns its first row (or null), releasing the connection immediately; with a leading class, maps the row onto that class.").Or("class target", "string sql", "...any args"),
				"begin":            Fn([]string{"int timeoutMs = null", "dict<string, any> opts = {}"}, "Transaction", "Starts a transaction with an optional deadline and explicit isolation: default/readCommitted/repeatableRead/serializable."),
				"execWithTimeout":  Fn([]string{"int timeoutMs", "string sql", "...any args"}, "dict<string, int>", "Executes with a deadline including pool wait."),
				"queryWithTimeout": Fn([]string{"int timeoutMs", "string sql", "...any args"}, "Rows", "Queries with a deadline including pool wait and streaming rows. A timeoutMs that is not positive raises ValueError."),
				"prepare":          Fn([]string{"string sql"}, "Statement", "Prepares a reusable statement."),
				"configure":        Fn([]string{"dict<string, any> options"}, "void", "Configures connection pool options (maxOpenConns, maxIdleConns, etc.)."),
				"stats":            Fn([]string{}, "dict<string, int>", "Returns connection-pool statistics."),
				"optimize":         Fn([]string{}, "void", "Runs PRAGMA optimize (sqlite maintenance)."),
				"migrate":          Fn([]string{"list<dict<string, string>> migrations"}, "dict<string, list<string>>", "Applies each {id, sql} migration not yet recorded, in one transaction; returns applied and skipped ids."),
				"close":            Fn([]string{}, "void", "Closes the connection and releases pool resources."),
			},
			"Transaction": {
				"exec":     Fn([]string{"string sql", "...any args"}, "dict<string, int>", "Executes within the transaction; returns {rowsAffected, lastInsertId}."),
				"query":    Fn([]string{"string sql", "...any args"}, "Rows", "Runs a query within the transaction."),
				"queryOne": Fn([]string{"string sql", "...any args"}, "any", "Runs a query within the transaction and returns its first row (or null); with a leading class, maps the row onto that class.").Or("class target", "string sql", "...any args"),
				"commit":   Fn([]string{}, "void", "Commits the transaction."),
				"rollback": Fn([]string{}, "void", "Rolls back the transaction."),
			},
			"Statement": {
				"exec":     Fn([]string{"...any args"}, "dict<string, int>", "Executes the prepared statement; returns {rowsAffected, lastInsertId}."),
				"query":    Fn([]string{"...any args"}, "Rows", "Runs the prepared statement as a query."),
				"queryOne": Fn([]string{"...any args"}, "any", "Runs the prepared statement and returns its first row (or null); with a leading class, maps the row onto that class.").Or("class target", "...any args"),
				"close":    Fn([]string{}, "void", "Releases the statement."),
			},
			"Rows": {
				"next":    Fn([]string{}, "bool", "Advances to the next row. Returns false past end."),
				"row":     Fn([]string{}, "any", "Current row as a dict (a target-class instance on an as() view), or null before the first next() and once exhausted."),
				"columns": Fn([]string{}, "list<string>", "Column names in order."),
				"close":   Fn([]string{}, "void", "Closes the result set early."),
				"all":     Fn([]string{}, "list<any>", "Materialises every remaining row: dicts, or target-class instances on an as() view."),
				"length":  Fn([]string{}, "int", "Total row count (consumes the rows)."),
				"isEmpty": Fn([]string{}, "bool", "True if the result set has no rows."),
				"get":     Fn([]string{"int index"}, "any", "Returns the row at index (a target-class instance on an as() view), or null past the end."),
				"first":   Fn([]string{}, "any", "First row (a target-class instance on an as() view), or null when there is none."),
				"toList":  Fn([]string{}, "list<any>", "Alias for all()."),
				"as":      Fn([]string{"class target"}, "Rows", "Returns a view of the same cursor whose rows are mapped onto the target class."),
				"mapTo":   Fn([]string{"class target"}, "list<any>", "Maps every remaining row onto the target class and returns the instances."),
			},
		}}
	}),
	"http": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"serve":              Fn([]string{"string addr", "func handler", "dict<string, any> opts = {}"}, "void", "Starts an HTTP server. opts may set maxConcurrent / queueSize / onOverload, maxConnections (cap on open TCP connections; 0 = unlimited), maxStreams (open WebSockets/streams, default 10000), maxBodyValues (Request.json() value budget, default 1000000), maxBodyBytes (413 over the cap), trustedProxies (addresses whose X-Forwarded-* headers are believed), trustedHeaders (headers removed unless a trusted proxy sent them), and tls ({cert, key} or {selfSigned: true}, optional minVersion \"1.2\" or \"1.3\") to serve HTTPS. Unknown keys and wrong-typed or negative values, in opts or in tls, raise ValueError."),
			"listen":             Fn([]string{"string addr", "func handler", "dict<string, any> opts = {}"}, "ServerHandle", "Starts an HTTP server handle. opts may set maxConcurrent / queueSize / onOverload, maxConnections (cap on open TCP connections; 0 = unlimited), maxStreams (open WebSockets/streams, default 10000), maxBodyValues (Request.json() value budget, default 1000000), maxBodyBytes (413 over the cap), trustedProxies (addresses whose X-Forwarded-* headers are believed), trustedHeaders (headers removed unless a trusted proxy sent them), and tls ({cert, key} or {selfSigned: true}, optional minVersion \"1.2\" or \"1.3\") to serve HTTPS. Unknown keys and wrong-typed or negative values, in opts or in tls, raise ValueError."),
			"close":              Fn([]string{"ServerHandle server"}, "void", "Closes a server."),
			"shutdown":           Fn([]string{"ServerHandle server", "int timeoutMs = 5000"}, "void", "Gracefully shuts down a server. A negative timeoutMs raises ValueError."),
			"serverStats":        Fn([]string{"ServerHandle server"}, "dict<string, int>", "Pool stats: active, queued, rejected, maxConcurrent."),
			"wait":               Fn([]string{"ServerHandle server"}, "void", "Blocks until the server has stopped, including the requests a running shutdown is finishing."),
			"stream":             Fn([]string{"func handler"}, "dict<string, func>", "Creates a streaming response descriptor {stream: handler}; return it from a server handler and the handler writes the body."),
			"streamWrite":        Fn([]string{"StreamHandle stream", "string chunk"}, "void", "Writes a streaming response chunk; raises TimeoutError when the client makes no progress for the server writeTimeoutMs."),
			"streamFlush":        Fn([]string{"StreamHandle stream"}, "void", "Flushes a streaming response; raises TimeoutError when the client makes no progress for the server writeTimeoutMs."),
			"streamClose":        Fn([]string{"StreamHandle stream"}, "void", "Closes a stream."),
			"get":                Fn([]string{"string url", "dict<string, any>|Headers headers = {}", "dict<string, any> options = {}"}, "Response", "Performs an HTTP GET request with optional request headers. options: the client options of requestWithOptions (timeoutMs, connectTimeoutMs, readTimeoutMs, maxResponseBytes, followRedirects, blockPrivateNetworks, tls)."),
			"post":               Fn([]string{"string url", "string|bytes|FileHandle|IOStream body", "dict<string, any>|Headers headers = {}", "dict<string, any> options = {}"}, "Response", "Performs an HTTP POST request with optional request headers. options: the client options of requestWithOptions (timeoutMs, connectTimeoutMs, readTimeoutMs, maxResponseBytes, followRedirects, blockPrivateNetworks, tls)."),
			"postJson":           Fn([]string{"string url", "any payload", "dict<string, any>|Headers headers = {}", "dict<string, any> options = {}"}, "Response", "POSTs JSON with optional request headers. options: the client options of requestWithOptions (timeoutMs, connectTimeoutMs, readTimeoutMs, maxResponseBytes, followRedirects, blockPrivateNetworks, tls)."),
			"request":            Fn([]string{"string url"}, "Builder", "One arg starts a fluent request builder; the method/url/body form performs the request and returns a Response; its options take the client options of requestWithOptions (timeoutMs, connectTimeoutMs, readTimeoutMs, maxResponseBytes, followRedirects, blockPrivateNetworks, tls).").OrReturning("Response", "string method", "string url", "?string|bytes|FileHandle|IOStream body", "dict<string, string> headers = {}", "dict<string, any> options = {}"),
			"requestWithOptions": Fn([]string{"dict<string, any> options"}, "Response", "Performs a configured HTTP request. Options: method, url, body, headers, followRedirects (bool, default true), timeoutMs (default 30000), connectTimeoutMs, readTimeoutMs, maxResponseBytes (default 64 MiB; 0 = unlimited), blockPrivateNetworks (bool, default false) refuses loopback, private and link-local targets, tls (as http.newClient). Unknown keys and wrong-typed values raise ValueError."),
			"requestStream":      Fn([]string{"dict<string, any> options"}, "StreamResponse", "Performs a request and returns a StreamResponse for incremental body reads. followRedirects (bool, default true) controls whether to follow redirects; connectTimeoutMs and readTimeoutMs bound connecting and each wait for data; idleTimeoutMs (default 300000) bounds each wait for body data and maxEventBytes (default 8 MiB) caps one nextEvent() event, 0 disabling either; blockPrivateNetworks (bool, default false) refuses loopback, private and link-local targets; tls (as http.newClient). Unknown keys and wrong-typed values raise ValueError."),
			"jsonResponse":       Fn([]string{"any payload", "int status = 200"}, "Response", "Creates a JSON response."),
			"response":           Fn([]string{"any body", "int status = 200", "dict<string, string> headers = {}"}, "Response", "Creates a response. A string or bytes is sent as is; any other value is sent as its text.").Or("dict<string, any> response"),
			"redirect":           Fn([]string{"string url", "int status = 302"}, "Response", "Creates a redirect response with a Location header."),
			"newClient":          Fn([]string{"dict<string, any> options = {}"}, "Client", "Builds a reusable HTTP client. Options: followRedirects (bool, default true), timeoutMs (default 30000), connectTimeoutMs, readTimeoutMs, maxResponseBytes (default 64 MiB; 0 = unlimited), baseUrl, headers, cookieJar (CookieJar | true), keepAlive, maxIdleConns, proxy, proxyFromEnv (default true; false ignores HTTP_PROXY/HTTPS_PROXY/NO_PROXY), tls ({verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion \"1.2\" or \"1.3\"}). Unknown keys and wrong-typed or negative values, in options or in tls, raise ValueError."),
			"newCookieJar":       Fn([]string{}, "CookieJar", "Returns a new in-memory cookie jar to share across requests."),
			"build":              Fn([]string{"string url"}, "Builder", "Starts a fluent request builder."),
			"serverAddr":         Fn([]string{"ServerHandle server"}, "string", "Returns the bound address (host:port) of a running server."),
			"serverCert":         Fn([]string{"ServerHandle server"}, "?string", "Returns the server's TLS certificate as PEM (so a client can trust it via tls.caCerts), or null for a plain-HTTP server."),
			"fetchAll":           Fn([]string{"list<any> requests", "dict<string, any> options = {}"}, "Task<list<Response>>", "Performs multiple requests (dict specs or Builders) concurrently; await the Task for the Responses in input order. options.limit caps concurrency."),
			"getAll":             Fn([]string{"list<string> urls", "dict<string, any> options = {}"}, "Task<list<Response>>", "Performs parallel GETs for a list of urls; await the Task for the Responses in input order. options.limit caps concurrency."),
			"fetchStream":        Fn([]string{"list<any> requests"}, "FetchStream", "Performs multiple requests (dict specs or Builders) concurrently and yields each Response as it completes."),
			"parseJson":          Fn([]string{"Response response"}, "any", "Parses a response body as JSON."),
		}, Classes: map[string]string{
			"Request":        "HTTP request; http.Request(dict) builds one from a request dict. Fields: method, path, routePath (the path the router matched, set by web routing), rawPath (the path as sent, still percent-encoded), pathInfo (the path after the page under geblang serve with a folder), query, remoteAddr, body, headers.",
			"Response":       "HTTP response. Fields: status, body, headers, and url (the final URL after redirects, for client responses).",
			"Client":         "Reusable HTTP client. Build via http.newClient(opts).",
			"Builder":        "Fluent request builder. Start with http.build(url) and chain header/body/send/timeoutMs/etc.",
			"CookieJar":      "Cookie jar shared across requests. Build via http.newCookieJar().",
			"Cookie":         "HTTP cookie with name, value, and attributes.",
			"FetchStream":    "Completion-ordered results of http.fetchStream(requests); each Response carries index and url.",
			"StreamResponse": "Incremental response body reader from http.requestStream(opts); read() yields lines until null at EOF.",
			"Headers":        "Case-insensitive collection of HTTP header values.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"FetchStream": {
				"next":      Fn([]string{}, "?Response", "Blocks for the next completed Response, or null once all have been read."),
				"nextAsync": Fn([]string{}, "Task<?Response>", "Awaitable form of next()."),
				"remaining": Fn([]string{}, "int", "Number of Responses not yet read."),
				"done":      Fn([]string{}, "bool", "True once every Response has been read."),
			},
			"StreamResponse": {
				"read":         Fn([]string{}, "?string", "Returns the next line of the response body, or null at end of stream."),
				"nextEvent":    Fn([]string{}, "?dict<string, string>", "Reads the next server-sent event as {event, data, id}, or null at end of stream. event defaults to \"message\"; data lines are joined with newlines."),
				"nextAwsEvent": Fn([]string{}, "?dict<string, any>", "Reads the next AWS event-stream message as {headers, payload}, payload as bytes, verifying its checksums; null at end of stream."),
				"status":       Fn([]string{}, "int", "The HTTP status code of the response."),
				"headers":      Fn([]string{}, "dict<string, string|list<string>>", "The response headers; repeated Set-Cookie headers are a list<string>."),
				"headerValues": Fn([]string{"string name"}, "list<string>", "Returns every value of the named header, in order."),
				"done":         Fn([]string{}, "bool", "True once the stream has been fully read or closed."),
				"close":        Fn([]string{}, "void", "Closes the underlying connection."),
			},
			"Request": {
				"header":          Fn([]string{"string name"}, "?string", "Returns the first value of the named header, or null."),
				"headerValues":    Fn([]string{"string name"}, "list<string>", "Returns every value of the named header, in order."),
				"json":            Fn([]string{}, "any", "Parses the request body as JSON."),
				"bodyText":        Fn([]string{}, "string", "Returns the body as a UTF-8 string."),
				"bodyBytes":       Fn([]string{}, "bytes", "Returns the body as raw bytes."),
				"text":            Fn([]string{}, "string", "Returns the body as a UTF-8 string."),
				"scheme":          Fn([]string{}, "string", "Request scheme (\"http\" or \"https\"), proxy-aware."),
				"isSecure":        Fn([]string{}, "bool", "True when the request scheme is https."),
				"host":            Fn([]string{}, "string", "Request host, proxy-aware."),
				"clientIp":        Fn([]string{}, "string", "Client IP address, proxy-aware (trusted proxies honour X-Forwarded-For)."),
				"viaTrustedProxy": Fn([]string{}, "bool", "True when the connection came from an address in the server's trustedProxies (1.58.0)."),
				"clientCert":      Fn([]string{}, "?dict<string, any>", "The verified client certificate (subject/issuer/serialNumber/notBefore/notAfter/dnsNames), or null."),
				"isMethod":        Fn([]string{"string method"}, "bool", "True when the request method matches (case-insensitive)."),
				"isJson":          Fn([]string{}, "bool", "True when the Content-Type is JSON."),
				"cookie":          Fn([]string{"string name"}, "?string", "Returns the named cookie value, or null."),
				"query":           Fn([]string{"string name"}, "?string", "Returns the first query value for the name, or null."),
				"queryInt":        Fn([]string{"string name"}, "?int", "Returns the query value parsed as int, or null."),
				"queryBool":       Fn([]string{"string name"}, "?bool", "Returns the query value parsed as bool, or null."),
				"queryAll":        Fn([]string{"string name"}, "list<string>", "Returns all query values for the name."),
				"routeParam":      Fn([]string{"string name"}, "?string", "Returns the named route (path) parameter, or null."),
				"routeParams":     Fn([]string{}, "dict<string, string>", "Returns all route (path) parameters as a dict."),
				"toDict":          Fn([]string{}, "dict<string, any>", "Snapshots the request as a plain dict."),
				"inspect":         Fn([]string{}, "string", "Human-readable representation."),
			},
			"Response": {
				"withHeader":    Fn([]string{"string name", "string value"}, "Response", "Returns a new response with the header replaced, matching names case-insensitively; Set-Cookie adds a cookie, replacing only an earlier cookie of the same name."),
				"withBody":      Fn([]string{"any body"}, "Response", "Returns a new response with the body replaced."),
				"withStatus":    Fn([]string{"int status"}, "Response", "Returns a new response with the status replaced."),
				"status":        Fn([]string{}, "int", "Returns the status code."),
				"ok":            Fn([]string{}, "bool", "True for a 2xx status."),
				"isSuccessful":  Fn([]string{}, "bool", "True for a 2xx status."),
				"isRedirect":    Fn([]string{}, "bool", "True for a 3xx status."),
				"isClientError": Fn([]string{}, "bool", "True for a 4xx status."),
				"isServerError": Fn([]string{}, "bool", "True for a 5xx status."),
				"isNotFound":    Fn([]string{}, "bool", "True for a 404 status."),
				"isError":       Fn([]string{}, "bool", "True when the request never completed a round trip (batch result only)."),
				"error":         Fn([]string{}, "?string", "The transport failure message, or null when isError() is false."),
				"body":          Fn([]string{}, "any", "Returns the raw body value, untyped (the method form of r[\"body\"])."),
				"text":          Fn([]string{}, "string", "Returns the body as text; a received body is decoded with the character set of its Content-Type (UTF-8 without one)."),
				"bytes":         Fn([]string{}, "bytes", "Returns the body as raw bytes."),
				"json":          Fn([]string{}, "any", "Parses the body as JSON."),
				"header":        Fn([]string{"string name"}, "?string", "Returns the first value of the named header, or null."),
				"headers":       Fn([]string{}, "dict<string, any>", "Returns the response headers."),
				"headerValues":  Fn([]string{"string name"}, "list<string>", "Returns every value of the named header, such as each Set-Cookie line."),
				"url":           Fn([]string{}, "string", "Returns the final URL the response came from, after any redirects (empty for responses not produced by a request)."),
				"toDict":        Fn([]string{}, "dict<string, any>", "Snapshots the response as a plain dict."),
				"inspect":       Fn([]string{}, "string", "Human-readable representation."),
			},
			"Client": {
				"get":              Fn([]string{"string url", "dict<string, string> headers = {}"}, "Response", "Performs a GET via the client."),
				"post":             Fn([]string{"string url", "?string|bytes|FileHandle|IOStream body", "dict<string, string> headers = {}"}, "Response", "Performs a POST via the client."),
				"request":          Fn([]string{"dict<string, any> options"}, "Response", "Performs a request from an options dict: method, url, body (string, bytes, FileHandle or IOStream), headers, followRedirects, timeoutMs, connectTimeoutMs, readTimeoutMs, maxResponseBytes, retries, retryBackoffMs, retryBackoffMaxMs, retryStatuses."),
				"getAsync":         Fn([]string{"string url", "dict<string, string> headers = {}"}, "Task<Response>", "Starts a GET and returns a Task resolving to the Response."),
				"postAsync":        Fn([]string{"string url", "?string|bytes|FileHandle|IOStream body", "dict<string, string> headers = {}"}, "Task<Response>", "Starts a POST and returns a Task resolving to the Response."),
				"requestAsync":     Fn([]string{"dict<string, any> options"}, "Task<Response>", "Starts a request from an options dict, including followRedirects, timeoutMs, connectTimeoutMs and readTimeoutMs, and returns a Task resolving to the Response."),
				"fetchAll":         Fn([]string{"list<any> requests", "dict<string, any> options = {}"}, "Task<list<Response>>", "Runs the requests concurrently through the client; await the Task for the Responses in input order."),
				"fetchStream":      Fn([]string{"list<any> requests"}, "FetchStream", "Runs the requests concurrently through the client, yielding results as they complete."),
				"setTimeout":       Fn([]string{"int milliseconds"}, "void", "Sets the client's per-request timeout; a negative or non-int value raises ValueError."),
				"setBaseUrl":       Fn([]string{"string url"}, "void", "Sets the prefix for relative URLs."),
				"setDefaultHeader": Fn([]string{"string name", "string value"}, "void", "Adds a header sent with every request."),
				"attachCookieJar":  Fn([]string{"CookieJar jar"}, "void", "Persists cookies in the given jar."),
				"cookieJar":        Fn([]string{}, "CookieJar", "Returns the client's cookie jar, creating one if needed."),
			},
			"Builder": {
				"method":        Fn([]string{"string method"}, "Builder", "Sets the HTTP method (mutating)."),
				"header":        Fn([]string{"string name", "string value"}, "Builder", "Adds a header (mutating)."),
				"body":          Fn([]string{"?string|bytes|FileHandle|IOStream body"}, "Builder", "Sets the request body (mutating)."),
				"timeout":       Fn([]string{"int ms"}, "Builder", "Per-request timeout (mutating); a negative or non-int value raises ValueError."),
				"withMethod":    Fn([]string{"string method"}, "Builder", "Returns a new builder with the method set."),
				"withHeader":    Fn([]string{"string name", "string value"}, "Builder", "Returns a new builder with the header set."),
				"withHeaders":   Fn([]string{"dict<string, string> headers"}, "Builder", "Returns a new builder with the headers merged in."),
				"withQuery":     Fn([]string{"string name", "string value"}, "Builder", "Returns a new builder with a query-string parameter appended."),
				"withBody":      Fn([]string{"?string|bytes|FileHandle|IOStream body"}, "Builder", "Returns a new builder with the body set."),
				"withBodyFile":  Fn([]string{"string path"}, "Builder", "Returns a new builder that streams the file at path as the request body (Content-Length from the file size; the body never loads into memory)."),
				"withJson":      Fn([]string{"any payload"}, "Builder", "Returns a new builder with a JSON body and Content-Type set."),
				"withBearer":    Fn([]string{"string token"}, "Builder", "Returns a new builder with a Bearer Authorization header."),
				"withBasicAuth": Fn([]string{"string user", "string password"}, "Builder", "Returns a new builder with a Basic Authorization header."),
				"withTimeout":   Fn([]string{"int ms"}, "Builder", "Returns a new builder with the per-request timeout set; a negative or non-int value raises ValueError."),
				"send":          Fn([]string{}, "Response", "Performs the request and returns the Response."),
			},
			"CookieJar": {
				"setCookies":     Fn([]string{"string url", "list<dict<string, any>> cookies"}, "void", "Stores cookies scoped to the URL."),
				"receiveCookies": Fn([]string{"string url", "dict<string, any> headers"}, "void", "Stores Set-Cookie headers using cookie expiry, deletion, domain, path and Secure rules."),
				"cookies":        Fn([]string{"string url"}, "list<dict<string, any>>", "Returns the cookies a request to the URL would send, with domain (empty when only the exact host gets it), path, secure and httpOnly."),
				"clear":          Fn([]string{}, "void", "Removes every cookie."),
			},
		}}
	}),
	"io": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"print":           Fn([]string{"any value"}, "void", "Writes a value to stdout."),
			"println":         Fn([]string{"any value"}, "void", "Writes a value and newline to stdout."),
			"readText":        Fn([]string{"string path"}, "string", "Reads a UTF-8 text file."),
			"writeText":       Fn([]string{"string path", "string text"}, "void", "Writes a UTF-8 text file."),
			"appendText":      Fn([]string{"string path", "string text"}, "void", "Appends UTF-8 text."),
			"readBytes":       Fn([]string{"string path"}, "bytes", "Reads a file as bytes.").Or("FileHandle|IOStream stream", "int n"),
			"writeBytes":      Fn([]string{"string path", "bytes data"}, "void", "Writes bytes to a file; through a handle, returns the bytes written.").OrReturning("int", "FileHandle|IOStream handle", "bytes data"),
			"exists":          Fn([]string{"string path"}, "bool", "Checks whether a path exists."),
			"isReadable":      Fn([]string{"string path"}, "bool", "Reports whether the current process can read the path; false when it is missing."),
			"isWritable":      Fn([]string{"string path"}, "bool", "Reports whether the current process has write permission on the path; false when it is missing."),
			"open":            Fn([]string{"string path", "string mode"}, "FileHandle", "Opens a file handle. Modes: r, w, a, r+, w+, a+, x (exclusive create), x+."),
			"seek":            Fn([]string{"FileHandle handle", "int offset", "string whence = \"start\""}, "int", "Repositions a file handle; whence is \"start\", \"current\", or \"end\". Returns the new offset."),
			"tell":            Fn([]string{"FileHandle handle"}, "int", "Returns the current byte offset of a file handle."),
			"truncate":        Fn([]string{"FileHandle handle", "int size"}, "void", "Resizes the open file to the given length."),
			"atEnd":           Fn([]string{"FileHandle handle"}, "bool", "Reports whether a file handle is at end-of-file."),
			"memory":          Fn([]string{"string|bytes initial = \"\""}, "IOStream", "Creates an in-memory stream, optionally seeded with text or bytes."),
			"stdin":           Fn([]string{}, "IOStream", "Returns stdin as a stream."),
			"stdout":          Fn([]string{}, "IOStream", "Returns stdout as a stream."),
			"stderr":          Fn([]string{}, "IOStream", "Returns stderr as a stream."),
			"read":            Fn([]string{"FileHandle|IOStream stream", "int count"}, "string", "Reads from a stream."),
			"readAll":         Fn([]string{"FileHandle|IOStream stream", "int maxBytes = 0"}, "string", "Reads all stream content. Socket streams are capped at 64 MiB unless maxBytes is given (0 = no limit); over the cap raises IOError."),
			"write":           Fn([]string{"FileHandle|IOStream stream", "string text"}, "int", "Writes to a stream."),
			"writeln":         Fn([]string{"FileHandle|IOStream stream", "string text"}, "int", "Writes a line to a stream."),
			"flush":           Fn([]string{"FileHandle|IOStream stream"}, "void", "Flushes a stream."),
			"close":           Fn([]string{"FileHandle|IOStream stream"}, "void", "Closes a stream."),
			"captureStdout":   Fn([]string{}, "IOCapture", "Starts capturing stdout into a stream handle; read the captured text with io.toString and stop with io.close."),
			"captureStderr":   Fn([]string{}, "IOCapture", "Starts capturing stderr into a stream handle; read the captured text with io.toString and stop with io.close."),
			"redirectStdout":  Fn([]string{"FileHandle|IOStream stream"}, "func", "Redirects stdout until the returned restore function is called."),
			"redirectStderr":  Fn([]string{"FileHandle|IOStream stream"}, "func", "Redirects stderr until the returned restore function is called."),
			"redirectStdin":   Fn([]string{"FileHandle|IOStream stream"}, "func", "Redirects stdin until the returned restore function is called."),
			"mkdir":           Fn([]string{"string path", "int mode"}, "void", "Creates a directory."),
			"chmod":           Fn([]string{"string path", "int mode"}, "void", "Changes file permissions."),
			"tempFile":        Fn([]string{"string pattern = \"\""}, "string", "Creates a temporary file."),
			"tempDir":         Fn([]string{"string pattern = \"\""}, "string", "Creates a temporary directory."),
			"listDir":         Fn([]string{"string path"}, "list<string>", "Lists directory entries."),
			"remove":          Fn([]string{"string path"}, "void", "Removes a file or directory tree."),
			"rename":          Fn([]string{"string oldPath", "string newPath"}, "void", "Renames a path within the same filesystem (fails across devices)."),
			"copy":            Fn([]string{"string src", "string dst"}, "void", "Copies a file, overwriting dst and preserving the source mode bits."),
			"copyTree":        Fn([]string{"string src", "string dst"}, "void", "Recursively copies a file or directory tree, recreating symlinks."),
			"move":            Fn([]string{"string src", "string dst"}, "void", "Moves a file or directory, falling back to copy+delete across filesystems."),
			"touch":           Fn([]string{"string path"}, "void", "Creates the file if absent, otherwise updates its modification time."),
			"writeTextAtomic": Fn([]string{"string path", "string text"}, "void", "Atomically writes text via a same-directory temp file and rename."),
			"stat":            Fn([]string{"string path"}, "dict<string, any>", "Returns metadata for a path, following symlinks (name, size, mode, isDir, isFile, isSymlink, modUnix, modUnixNano)."),
			"lstat":           Fn([]string{"string path"}, "dict<string, any>", "Like stat but does not follow symlinks (isSymlink is true for a link)."),
			"diskSpace":       Fn([]string{"string path"}, "dict<string, int>", "Returns the size of the filesystem holding a path, in bytes: total, used and available, which is what the current user can still write (1.58.0)."),
			"scanDir":         Fn([]string{"string path"}, "list<dict<string, any>>", "Lists directory entries with type flags (name, isDir, isFile, isSymlink)."),
			"walkDir":         Fn([]string{"string path"}, "list<dict<string, any>>", "Recursively returns metadata for a directory tree."),
			"appendBytes":     Fn([]string{"string path", "bytes data"}, "void", "Appends bytes to a file."),
			"chown":           Fn([]string{"string path", "int uid", "int gid"}, "void", "Changes numeric owner and group."),
			"symlink":         Fn([]string{"string target", "string linkPath"}, "void", "Creates a symbolic link."),
			"readLink":        Fn([]string{"string linkPath"}, "string", "Reads a symbolic link target."),
			"sync":            Fn([]string{"FileHandle handle"}, "void", "Flushes file data and metadata to disk."),
			"dataSync":        Fn([]string{"FileHandle handle"}, "void", "Flushes file data to disk without metadata."),
			"lock":            Fn([]string{"FileHandle handle", "string mode = \"exclusive\""}, "void", "Acquires an advisory lock, blocking if needed. mode is \"exclusive\" (default) or \"shared\"; any number of handles may hold a shared lock at once."),
			"tryLock":         Fn([]string{"FileHandle handle", "string mode = \"exclusive\""}, "bool", "Attempts an advisory lock without blocking; false when another handle holds a conflicting lock. mode is \"exclusive\" (default) or \"shared\"."),
			"unlock":          Fn([]string{"FileHandle handle"}, "void", "Releases an advisory lock."),
			"buffer":          Fn([]string{}, "IOBuffer", "Creates an in-memory buffer."),
			"bufferToString":  Fn([]string{"IOBuffer buffer"}, "string", "Returns buffer contents as text."),
			"bufferReset":     Fn([]string{"IOBuffer buffer"}, "void", "Clears buffer contents."),
			"toString":        Fn([]string{"IOStream|IOCapture|IOBuffer stream"}, "string", "Returns the contents of a memory stream, capture or buffer."),
			"stdoutWrite":     Fn([]string{"string text"}, "void", "Writes a string directly to stdout."),
			"stderrWrite":     Fn([]string{"string text"}, "void", "Writes a string directly to stderr."),
			"stderrPrintln":   Fn([]string{"any value"}, "void", "Writes a printable value to stderr with a newline."),
			"stdinReadLine":   Fn([]string{}, "?string", "Reads one line from stdin, or null at EOF."),
			"stdinReadAll":    Fn([]string{}, "string", "Reads all of stdin."),
			"readLine":        Fn([]string{"FileHandle|IOStream handle"}, "?string", "Reads one line from an open file handle or stream, stripping the newline; null at EOF."),
			"withStdin":       Fn([]string{"string input", "func body"}, "any", "Runs body with console input served from the given string (line input or raw key sequences) instead of stdin; restores it after. For testing interactive prompts."),
			"readLines":       Fn([]string{"FileHandle|IOStream handle", "int maxBytes = 0"}, "list<string>", "Reads all remaining lines from an open file handle or stream. Socket streams are capped at 64 MiB in total unless maxBytes is given (0 = no limit)."),
			"readCSV":         Fn([]string{"string path"}, "list<list<string>>", "Reads a whole CSV file."),
			"writeCSV":        Fn([]string{"string path", "list<list<string>> rows"}, "void", "Writes rows to a CSV file."),
		}, Classes: map[string]string{
			"IOStream":  "Readable/writable stream from io.memory/stdout/stderr/stdin and io.open-style constructors; nameable as io.IOStream.",
			"IOBuffer":  "In-memory write target from io.buffer(); nameable as io.IOBuffer.",
			"IOCapture": "Captured stdout/stderr from io.captureStdout()/captureStderr(); nameable as io.IOCapture.",
		}}
	}),
	"json": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"write":            Fn([]string{"any value", "any stream"}, "int", "Streams JSON to a borrowed writable stream; retries short writes and never flushes or closes it. Errors can leave partial output."),
			"parse":            Fn([]string{"string text", "dict<string, any> opts = {}"}, "any", "Parses JSON text. A duplicate key within one object is an error unless opts.allowDuplicateKeys (bool) is true, which keeps the last value. opts.maxValues (int) makes a document with more values a parse error."),
			"parseAs":          Fn([]string{"string text", "class target", "dict<string, any> opts = {}"}, "any", "Parses JSON text into an instance of the target class (uses a static __deserialize factory when defined, else matches dict keys to constructor parameters). Missing non-nullable fields without a default raise MissingFieldError (e.fields lists the paths) unless opts.allowMissingFields is true; opts.allowDuplicateKeys as for json.parse. An enum-typed field takes its backing value, or case name when unbacked."),
			"stringify":        Fn([]string{"any value", "dict<string, any> opts = {}"}, "string", "Encodes a value as JSON. Dict keys keep insertion order; opts.sortKeys (bool) sorts them, opts.indent (int spaces or a string) pretty-prints; other keys are rejected. An enum variant encodes as its backing value, or case name when unbacked; a set encodes as an array."),
			"validate":         Fn([]string{"string text", "dict<string, any> opts = {}"}, "bool", "Checks whether JSON text is valid; duplicate object keys are invalid unless opts.allowDuplicateKeys is true; opts.maxValues as for json.parse."),
			"tryParse":         Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Parses JSON without throwing; opts.allowDuplicateKeys and opts.maxValues as for json.parse."),
			"validateDetailed": Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Returns detailed validation information; opts.allowDuplicateKeys and opts.maxValues as for json.parse."),
			"reader":           Fn([]string{"any source"}, "JsonReader", "Creates a JSON event reader from text, bytes, or an open I/O source. Use .hasNext(), .next(), and .close()."),
			"stream":           Fn([]string{"any source", "any handler"}, "int", "Parses text, bytes, or an open I/O source through a JsonStreamInterface handler object; returns the event count, including any error event."),
		}, Classes: map[string]string{
			"JsonReader": "Incremental JSON reader from json.reader(source); nameable as json.JsonReader.",
		}}
	}),
	"llm": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"client":       Fn([]string{"dict<string, any> opts"}, "Client", "Build a provider-agnostic LLM client. opts.provider picks the backend (\"openai\" / \"anthropic\" / \"bedrock\" / \"azure\" / \"gemini\" / \"vertex\"); remaining keys are validated by the chosen provider."),
			"tools":        Fn([]string{"list<any> entries"}, "list<dict<string, any>>", "Tool definitions for opts.tools: a function becomes {name, description, parameters, function} with a JSON Schema derived from its signature and doc comment (@llm.tool(name, description) overrides); a tool dict passes unchanged (1.51.0)."),
			"conversation": Fn([]string{"Client client", "dict<string, any> opts = {}"}, "Conversation", "A conversation whose run() calls the model and its tools until done; opts are chat options such as model, system and tools (1.51.0)."),
			"fake":         Fn([]string{"list<any> turns"}, "FakeClient", "A test Client that replies with scripted turns (textTurn, toolTurn or an error to throw) and records every request (1.51.0)."),
			"textTurn":     Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "A scripted text reply; opts may set stopReason, usage, model and blocks (1.51.0)."),
			"toolTurn":     Fn([]string{"string name", "dict<string, any> arguments", "dict<string, any> opts = {}"}, "dict<string, any>", "A scripted reply calling one tool, or several given as a list of {name, arguments} (1.51.0).").Or("list<dict<string, any>> calls", "dict<string, any> opts = {}"),
		}, Classes: map[string]string{
			"LlmError":     "HTTP error response from a provider: status, errorType, retryable, retryAfterMs, requestId, body.",
			"Conversation": "A conversation that runs tools; history and usage carry across run() calls.",
			"FakeClient":   "A scripted Client for tests; requests lists every call made.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Conversation": conversationMethods,
			"FakeClient":   fakeClientMethods,
		}}
	}),
	"log": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"stdout":   Fn([]string{"dict<string, any> opts = {}"}, "Logger", "Creates a stdout logger. opts.level sets the minimum level (debug, info, warn, error; default debug)."),
			"stderr":   Fn([]string{"dict<string, any> opts = {}"}, "Logger", "Creates a stderr logger. opts.level sets the minimum level."),
			"file":     Fn([]string{"string path", "dict<string, any> opts = {}"}, "Logger", "Creates a file logger. opts.level sets the minimum level."),
			"toStream": Fn([]string{"IOStream stream", "dict<string, any> opts = {}"}, "Logger", "Creates a logger that writes JSON lines to the given IOStream. The stream's lifetime is owned by the caller - closing the logger does not close the stream. opts.level sets the minimum level."),
			"custom":   Fn([]string{"LogInterface handler", "dict<string, any> opts = {}"}, "Logger", "Creates a custom logger. opts.level sets the minimum level."),
			"syslog":   Fn([]string{"dict<string, any> opts"}, "Logger", "Creates an RFC 5424 syslog logger. opts: network (\"udp\" default | \"tcp\" | \"local\"), address (host:port for udp/tcp), facility (default \"user\"), app, hostname, level (minimum level). Cross-platform; \"local\" is Unix-only."),
			"info":     Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes an info log. Pass a Logger as the first arg to target a specific sink; otherwise uses the default stderr logger, filtered by GEBLANG_LOG_LEVEL.").Or("Logger logger", "string message", "dict<string, any> context = {}"),
			"warn":     Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes a warning log. Pass a Logger as the first arg to target a specific sink; otherwise uses the default stderr logger.").Or("Logger logger", "string message", "dict<string, any> context = {}"),
			"error":    Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes an error log. Pass a Logger as the first arg to target a specific sink; otherwise uses the default stderr logger.").Or("Logger logger", "string message", "dict<string, any> context = {}"),
			"debug":    Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes a debug log. Pass a Logger as the first arg to target a specific sink; otherwise uses the default stderr logger.").Or("Logger logger", "string message", "dict<string, any> context = {}"),
			"close":    Fn([]string{"Logger logger"}, "void", "Closes a logger."),
		}, Classes: map[string]string{
			"Logger": "A logging sink. Construct via log.stdout() / log.stderr() / log.file(path) / log.custom(handler).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Logger": {
				"info":     Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes an info-level event."),
				"warn":     Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes a warn-level event."),
				"error":    Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes an error-level event."),
				"debug":    Fn([]string{"string message", "dict<string, any> context = {}"}, "void", "Writes a debug-level event."),
				"close":    Fn([]string{}, "void", "Flushes and closes the logger."),
				"setLevel": Fn([]string{"string level"}, "void", "Sets the minimum level written: debug, info, warn or error."),
				"level":    Fn([]string{}, "string", "The minimum level this logger writes."),
			},
		}}
	}),
	"math": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"abs":        Fn([]string{"number value"}, "number", "Absolute value."),
			"min":        Fn([]string{"number|string left", "number|string right"}, "number|string", "Minimum value; numbers compare numerically, strings lexically.").Or("number|string first", "...number|string rest"),
			"max":        Fn([]string{"number|string left", "number|string right"}, "number|string", "Maximum value; numbers compare numerically, strings lexically.").Or("number|string first", "...number|string rest"),
			"clamp":      Fn([]string{"number|string value", "number|string min", "number|string max"}, "number|string", "Clamps a value between min and max."),
			"lerp":       Fn([]string{"number a", "number b", "number t"}, "number", "Linear interpolation a+(b-a)*t. int/decimal inputs return an exact decimal; all-float inputs return float; mixing float with int/decimal throws (1.10.0)."),
			"remap":      Fn([]string{"number x", "number inLow", "number inHigh", "number outLow", "number outHigh"}, "number", "Linearly remaps x from [inLow,inHigh] onto [outLow,outHigh]. int/decimal inputs return an exact decimal; all-float inputs return float; mixing float with int/decimal throws (1.10.0)."),
			"floor":      Fn([]string{"number value"}, "int", "Largest integer <= value."),
			"ceil":       Fn([]string{"number value"}, "int", "Smallest integer >= value."),
			"round":      Fn([]string{"number value"}, "int", "Rounds to nearest integer."),
			"trunc":      Fn([]string{"number value"}, "float", "Truncates toward zero."),
			"sqrt":       Fn([]string{"number value"}, "float", "Square root."),
			"cbrt":       Fn([]string{"number value"}, "float", "Cube root."),
			"pow":        Fn([]string{"number base", "number exponent"}, "float", "Raises base to exponent."),
			"hypot":      Fn([]string{"number a", "number b"}, "float", "sqrt(a*a + b*b) without overflow."),
			"exp":        Fn([]string{"number value"}, "float", "e raised to value."),
			"log":        Fn([]string{"number value"}, "float", "Natural logarithm."),
			"log2":       Fn([]string{"number value"}, "float", "Base-2 logarithm."),
			"log10":      Fn([]string{"number value"}, "float", "Base-10 logarithm."),
			"sin":        Fn([]string{"number radians"}, "float", "Sine."),
			"cos":        Fn([]string{"number radians"}, "float", "Cosine."),
			"tan":        Fn([]string{"number radians"}, "float", "Tangent."),
			"asin":       Fn([]string{"number value"}, "float", "Arcsine; result in radians."),
			"acos":       Fn([]string{"number value"}, "float", "Arccosine; result in radians."),
			"atan":       Fn([]string{"number value"}, "float", "Arctangent; result in radians."),
			"atan2":      Fn([]string{"number y", "number x"}, "float", "Arctangent of y/x using sign of both args to pick the quadrant."),
			"sign":       Fn([]string{"number value"}, "int", "Returns -1, 0, or 1."),
			"inf":        Fn([]string{}, "float", "Positive infinity."),
			"nan":        Fn([]string{}, "float", "Not-a-number value."),
			"isNaN":      Fn([]string{"number value"}, "bool", "True when value is NaN."),
			"isInf":      Fn([]string{"number value"}, "bool", "True when value is +/- infinity."),
			"pi":         Fn([]string{}, "float", "Returns pi."),
			"e":          Fn([]string{}, "float", "Returns Euler's number."),
			"tau":        Fn([]string{}, "float", "Returns tau (2 * pi)."),
			"ln2":        Fn([]string{}, "float", "Returns the natural logarithm of 2."),
			"ln10":       Fn([]string{}, "float", "Returns the natural logarithm of 10."),
			"sqrt2":      Fn([]string{}, "float", "Returns the square root of 2."),
			"phi":        Fn([]string{}, "float", "Returns the golden ratio (1 + sqrt(5)) / 2."),
			"maxInt":     Fn([]string{}, "int", "Largest representable int64."),
			"minInt":     Fn([]string{}, "int", "Smallest representable int64."),
			"maxFloat":   Fn([]string{}, "float", "Largest finite float64."),
			"minFloat":   Fn([]string{}, "float", "Smallest positive non-zero float64."),
			"epsilon":    Fn([]string{}, "float", "Smallest float such that 1 + epsilon != 1."),
			"sqrt2Pi":    Fn([]string{}, "float", "Returns sqrt(2 * pi)."),
			"log2Pi":     Fn([]string{}, "float", "Returns log(2 * pi)."),
			"median":     Fn([]string{"list<number> xs"}, "float", "Median (50th percentile) using linear-interpolation."),
			"percentile": Fn([]string{"list<number> xs", "number p"}, "float", "p-th percentile (0..100) using R type-7 linear interpolation."),
			"quantile":   Fn([]string{"list<number> xs", "number q"}, "float", "q-quantile (0..1) using R type-7 linear interpolation."),
			"mode":       Fn([]string{"list<number> xs"}, "float", "Most-frequent value; ties broken by lowest value."),
			"mean":       Fn([]string{"list<number>|set<number> xs"}, "float", "Arithmetic mean of a list or set of numbers."),
			"sum":        Fn([]string{"list<number>|set<number> xs"}, "number", "Sum of a list or set with + promotion rules; 0 when empty."),
			"isPrime":    Fn([]string{"int n"}, "bool", "Primality test (Baillie-PSW + 20 rounds of Miller-Rabin); returns false for n < 2."),
			"gamma":      Fn([]string{"float x"}, "float", "Gamma function."),
			"lgamma":     Fn([]string{"float x"}, "float", "Natural log of the absolute value of Gamma."),
			"beta":       Fn([]string{"float a", "float b"}, "float", "Beta function."),
			"lbeta":      Fn([]string{"float a", "float b"}, "float", "Log of the Beta function."),
			"erf":        Fn([]string{"float x"}, "float", "Error function."),
			"erfc":       Fn([]string{"float x"}, "float", "Complementary error function."),
			"erfinv":     Fn([]string{"float x"}, "float", "Inverse error function."),
			"j0":         Fn([]string{"float x"}, "float", "Bessel function of the first kind, order 0."),
			"j1":         Fn([]string{"float x"}, "float", "Bessel function of the first kind, order 1."),
			"jn":         Fn([]string{"int n", "float x"}, "float", "Bessel function of the first kind, order n."),
			"y0":         Fn([]string{"float x"}, "float", "Bessel function of the second kind, order 0."),
			"y1":         Fn([]string{"float x"}, "float", "Bessel function of the second kind, order 1."),
			"yn":         Fn([]string{"int n", "float x"}, "float", "Bessel function of the second kind, order n."),
			"factorial":  Fn([]string{"int n"}, "int", "n! as an exact integer."),
			"comb":       Fn([]string{"int n", "int k"}, "int", "Binomial coefficient C(n, k)."),
			"perm":       Fn([]string{"int n", "int k"}, "int", "Permutations n!/(n-k)!."),
			"gcd":        Fn([]string{"int a", "int b"}, "int", "Greatest common divisor."),
			"lcm":        Fn([]string{"int a", "int b"}, "int", "Least common multiple."),
			"lcomb":      Fn([]string{"int n", "int k"}, "float", "Log of the binomial coefficient."),
		}}
	}),
	"messaging": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "MessageQueue", "Build a queue handle. opts.driver picks the backend (sqs / rabbitmq / stomp / activemq / kafka)."),
			"topic":   Fn([]string{"dict<string, any> opts"}, "MessageTopic", "Build a pub/sub topic handle. opts.driver picks the backend (rabbitmq / stomp / activemq / kafka / sns)."),
		}, Classes: map[string]string{
			"MessageQueue":        "Serial queue publish, receive and acknowledgement contract.",
			"MessageTopic":        "Pub/sub topic contract.",
			"ManagedMessageQueue": "Optional cooperative consumeUntil lifecycle contract.",
			"ManagedMessageTopic": "Optional cooperative subscribeUntil lifecycle contract.",
			"NotSupportedError":   "RuntimeError raised by a queue operation the broker cannot perform, such as nack on a queue without it.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"MessageQueue":        {"nack": Fn([]string{"any message", "bool requeue = true"}, "void", "Rejects a received message; requeue asks the broker to deliver it again. Raises NotSupportedError unless the queue implements it.")},
			"ManagedMessageQueue": {"consumeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Consumes serially, acknowledges successful handlers, then closes after drain.")},
			"ManagedMessageTopic": {"subscribeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Subscribes until cooperative stop, joining dispatch before closing.")},
		}}
	}),
	"net": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"joinHostPort":  Fn([]string{"string host", "int|string port"}, "string", "Joins host and port, bracketing IPv6 hosts; an int port must be 0-65535, else ValueError."),
			"splitHostPort": Fn([]string{"string address"}, "dict<string, string>", "Splits host and port into {host, port}; port stays a string."),
			"lookupHost":    Fn([]string{"string host"}, "list<string>", "Looks up host addresses."),
			"listenTcp":     Fn([]string{"string address"}, "ListenerHandle", "Starts a TCP listener."),
			"connectTcp":    Fn([]string{"string address", "dict<string, any> opts = {}"}, "SocketHandle", "Connects to a TCP server. opts: tls (true, or {verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion}) and timeoutMs (connect timeout); other keys, in opts or in tls, raise ValueError."),
			"accept":        Fn([]string{"ListenerHandle listener"}, "SocketHandle", "Accepts a TCP connection."),
			"read":          Fn([]string{"SocketHandle conn", "int count"}, "bytes", "Reads from a connection."),
			"write":         Fn([]string{"SocketHandle conn", "string|bytes data"}, "int", "Writes to a connection."),
			"close":         Fn([]string{"SocketHandle|ListenerHandle resource"}, "void", "Closes a network resource."),
			"serve":         Fn([]string{"string host", "int port", "func handler", "dict<string, any> opts = {}"}, "dict<string, any>", "Starts a TCP server. opts may set maxConcurrent / queueSize / onOverload, ipBlocklist, idleTimeoutMs (per read/write progress timeout; 0 = off), and maxConnections (open connections, default 10000; 0 = unlimited). Unknown keys and wrong-typed or negative values raise ValueError."),
			"closeListener": Fn([]string{"NetServerHandle handle"}, "void", "Stops a TCP server started with net.serve."),
			"serverStats":   Fn([]string{"NetServerHandle handle"}, "dict<string, int>", "Pool stats: active, queued, rejected, maxConcurrent."),
			"dial":          Fn([]string{"string host", "int port", "dict<string, any> opts = {}"}, "dict<string, any>", "Opens a TCP connection to host:port and returns {handle (SocketHandle), stream, localAddr, remoteAddr}. opts: tls (true, or {verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion}) and timeoutMs (connect timeout); other keys, in opts or in tls, raise ValueError."),
			"dialUdp":       Fn([]string{"string address"}, "SocketHandle", "Opens a UDP socket to an address."),
			"listenUdp":     Fn([]string{"string address"}, "SocketHandle", "Binds a UDP socket for receiving."),
			"localAddr":     Fn([]string{"SocketHandle|ListenerHandle resource"}, "string", "Returns the local address of a listener or connection."),
			"remoteAddr":    Fn([]string{"SocketHandle conn"}, "string", "Returns the remote peer address of a connection."),
			"readFrom":      Fn([]string{"SocketHandle conn", "int size"}, "dict<string, any>", "Reads a UDP datagram, returning addr and data."),
			"writeTo":       Fn([]string{"SocketHandle socket", "string addr", "string|bytes data"}, "int", "Sends a UDP datagram to an address."),
			"setDeadline":   Fn([]string{"SocketHandle|ListenerHandle conn", "int ms"}, "void", "Sets a read/write deadline in milliseconds. A negative ms raises ValueError."),
			"clearDeadline": Fn([]string{"SocketHandle|ListenerHandle conn"}, "void", "Clears a previously set deadline."),
			"parseIp":       Fn([]string{"string s"}, "dict<string, any>", "Parses an IPv4 or IPv6 address. Returns {version: 4|6, address: canonical string, bytes: 4 or 16 raw bytes}. Throws on malformed input (1.6.0)."),
			"parseCidr":     Fn([]string{"string s"}, "dict<string, any>", "Parses a CIDR. Returns {network, prefixLen, version, first, last, count}. The network field is the masked base address; count is the total host count (lifts to bigint for /n < 64). Throws on malformed input (1.6.0)."),
			"cidrContains":  Fn([]string{"string cidr", "string ip"}, "bool", "True if ip falls within cidr. Works for IPv4 and IPv6 (1.6.0)."),
			"cidrRange":     Fn([]string{"string cidr"}, "dict<string, any>", "Returns {first, last, count} for the CIDR's inclusive range (1.6.0)."),
			"isIpv4":        Fn([]string{"string s"}, "bool", "True when s parses as an IPv4 address. Never throws (1.6.0)."),
			"isIpv6":        Fn([]string{"string s"}, "bool", "True when s parses as a native IPv6 address. Never throws. Returns false for IPv4-mapped addresses (1.6.0)."),
			"ipToBytes":     Fn([]string{"string s"}, "bytes", "Returns the raw 4-byte (IPv4) or 16-byte (IPv6) representation. Throws on malformed input (1.6.0)."),
			"ipFromBytes":   Fn([]string{"bytes b"}, "string", "Decodes 4 or 16 bytes to an IP string. Throws on any other length (1.6.0)."),
			"ipSet":         Fn([]string{"list<string> entries = []"}, "IpSet", "Builds a thread-safe set of IPs and CIDR prefixes for fast membership checks and the servers' ipBlocklist option (1.42.2)."),
		}, Classes: map[string]string{
			"IpSet": "Thread-safe set of IP addresses and CIDR prefixes with optional per-entry expiry, from net.ipSet. Pass it as ipBlocklist to http.listen / http.serve / net.serve to drop blocked clients at connect time (1.42.2).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"IpSet": {
				"add":      Fn([]string{"string entry", "int ttlSeconds = 0"}, "void", "Adds an IP or CIDR; a positive ttlSeconds makes the entry expire."),
				"remove":   Fn([]string{"string entry"}, "bool", "Removes an IP or CIDR; returns whether it was present."),
				"contains": Fn([]string{"string ip"}, "bool", "True when ip is in the set or inside one of its prefixes; false for an invalid address."),
				"size":     Fn([]string{}, "int", "Number of unexpired entries."),
				"entries":  Fn([]string{}, "list<string>", "Unexpired entries, sorted: a single address as 1.2.3.4, a prefix as 10.0.0.0/8."),
				"dropped":  Fn([]string{}, "int", "Number of connections and requests that servers using this set as ipBlocklist have dropped (1.58.0)."),
				"clear":    Fn([]string{}, "void", "Removes every entry."),
			},
		}}
	}),
	"re": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"test":     Fn([]string{"string pattern", "string text"}, "bool", "Reports whether pattern matches text."),
			"find":     Fn([]string{"string pattern", "string text"}, "?string", "Returns the first match, or null when none."),
			"findAll":  Fn([]string{"string pattern", "string text"}, "list<string>", "Returns all matches."),
			"match":    Fn([]string{"string pattern", "string text"}, "?dict<string, any>", "Returns the first match, or null when none, with text, span, groups, spans, named, and namedSpans fields; spans are [start, end] character offsets, end-exclusive (1.33.0)."),
			"matchAll": Fn([]string{"string pattern", "string text"}, "list<dict<string, any>>", "Returns every non-overlapping match, each with span positions (1.33.0)."),
			"replace":  Fn([]string{"string pattern", "string replacement", "string text"}, "string", "Replaces every match; replacement uses $1, ${name} backrefs."),
			"split":    Fn([]string{"string pattern", "string text"}, "list<string>", "Splits text by pattern."),
			"compile":  Fn([]string{"string pattern"}, "Pattern", "Validates the pattern eagerly and returns a reusable Pattern object carrying the match surface."),
			"set":      Fn([]string{"list<string> patterns"}, "RegexSet", "Compiles several patterns into one matcher that scans text once and reports which pattern matched (1.42.2). Invalid patterns raise ValueError."),
		}, Classes: map[string]string{
			"Pattern":  "A compiled regular expression from re.compile. Methods mirror the module functions without the pattern argument.",
			"RegexSet": "Several patterns compiled into one matcher by re.set; scans text once (1.42.2).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"RegexSet": {
				"match": Fn([]string{"string text"}, "int", "Index of the pattern behind the leftmost match in text (ties go to the lower index), or -1."),
				"test":  Fn([]string{"string text"}, "bool", "True when any pattern matches."),
				"size":  Fn([]string{}, "int", "Number of patterns."),
			},
			"Pattern": {
				"test":     Fn([]string{"string text"}, "bool", "True when the pattern matches anywhere in text."),
				"find":     Fn([]string{"string text"}, "?string", "First match, or null when none."),
				"findAll":  Fn([]string{"string text"}, "list<string>", "Every non-overlapping match."),
				"match":    Fn([]string{"string text"}, "?dict<string, any>", "First match with text, span, groups, spans, named, and namedSpans fields, or null when none (1.33.0)."),
				"matchAll": Fn([]string{"string text"}, "list<dict<string, any>>", "Every non-overlapping match with groups and span positions."),
				"replace":  Fn([]string{"string replacement", "string text"}, "string", "Replaces every match in text."),
				"split":    Fn([]string{"string text"}, "list<string>", "Splits text around matches."),
			},
		}}
	}),
	"pcre": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"test":     Fn([]string{"string pattern", "string text", "string flags = \"\""}, "bool", "PCRE-compatible test. Supports lookarounds and backreferences. Flags: imsx."),
			"find":     Fn([]string{"string pattern", "string text", "string flags = \"\""}, "?string", "Returns the first PCRE match or null."),
			"findAll":  Fn([]string{"string pattern", "string text", "string flags = \"\""}, "list<string>", "Returns all PCRE matches."),
			"match":    Fn([]string{"string pattern", "string text", "string flags = \"\""}, "?dict<string, any>", "First PCRE match with text, span, groups, spans, named, and namedSpans fields; spans are [start, end] character offsets, end-exclusive (1.33.0)."),
			"matchAll": Fn([]string{"string pattern", "string text", "string flags = \"\""}, "list<dict<string, any>>", "Every non-overlapping PCRE match, each with span positions (1.33.0)."),
			"replace":  Fn([]string{"string pattern", "string replacement", "string text", "string flags = \"\""}, "string", "Replaces PCRE matches; replacement uses $1, $2, ${name} backrefs."),
			"split":    Fn([]string{"string pattern", "string text", "string flags = \"\""}, "list<string>", "Splits text by PCRE pattern."),
			"quote":    Fn([]string{"string text"}, "string", "Escapes regex metacharacters in a literal string."),
			"compile":  Fn([]string{"string pattern", "string flags = \"\"", "dict<string, any> opts = {}"}, "Pattern", "Validates the PCRE pattern (imsx flags) eagerly and returns a reusable Pattern object. A match running longer than opts.timeoutMs (default 2000; 0 = no limit) raises TimeoutError."),
		}, Classes: map[string]string{
			"Pattern": "A compiled PCRE pattern from pcre.compile, carrying its flags. Methods mirror the module functions.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Pattern": {
				"test":     Fn([]string{"string text"}, "bool", "True when the pattern matches anywhere in text."),
				"find":     Fn([]string{"string text"}, "?string", "First match, or null when none."),
				"findAll":  Fn([]string{"string text"}, "list<string>", "Every non-overlapping match."),
				"match":    Fn([]string{"string text"}, "?dict<string, any>", "First match with text, span, groups, spans, named, and namedSpans fields (1.33.0)."),
				"matchAll": Fn([]string{"string text"}, "list<dict<string, any>>", "Every non-overlapping match with groups and span positions."),
				"replace":  Fn([]string{"string replacement", "string text"}, "string", "Replaces every match using $1, ${name} backrefs."),
				"split":    Fn([]string{"string text"}, "list<string>", "Splits text around matches."),
			},
		}}
	}),
	"profiler": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"snapshot":     Fn([]string{}, "dict<string, int>", "Captures wall clock, heap allocation, peak allocation, GC count, and CPU nanoseconds."),
			"delta":        Fn([]string{"dict<string, any> snapshot"}, "dict<string, int|float>", "Returns elapsed_ms, cpu_ms, heap_alloc, allocs, and gc_count since the snapshot."),
			"memory":       Fn([]string{}, "dict<string, int>", "Returns current heap_alloc, peak_alloc, heap_sys, stack_sys, total_alloc, and gc_count."),
			"cpu":          Fn([]string{}, "dict<string, float>", "Returns user_ms and sys_ms CPU time for this process."),
			"peak":         Fn([]string{}, "dict<string, int>", "Returns peak_alloc: highest heap bytes observed since the profiler was first used."),
			"beginCapture": Fn([]string{"dict<string, bool> options = {}"}, "void", "Starts recording database (db) and outgoing HTTP (http) calls made by the current task; captures nest (1.54.0)."),
			"endCapture":   Fn([]string{}, "list<dict<string, any>>", "Ends the current task's innermost capture and returns its recorded call events in order (1.54.0)."),
			"captureDepth": Fn([]string{}, "int", "Returns how many captures are active on the current task; 0 when none (1.54.0)."),
			"timer":        Fn([]string{}, "Timer", "Returns a Timer context manager; bracket a block with `with` and read elapsedMs()/elapsedNs() after (1.14.0)."),
			"profile":      Fn([]string{}, "Profile", "Returns a Profile context manager capturing time, CPU, and memory; read accessors/report() after the block (1.14.0)."),
		}, Classes: map[string]string{
			"Timer":   "Wall-clock timer context manager (with). Read elapsedMs()/elapsedNs() after the block.",
			"Profile": "Profiling context manager (with) capturing time, CPU, and memory. Read accessors or report() after the block.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Timer": {
				"elapsedNs": Fn([]string{}, "int", "Elapsed nanoseconds for the bracketed block (0 before exit)."),
				"elapsedMs": Fn([]string{}, "float", "Elapsed milliseconds, microsecond precision."),
			},
			"Profile": {
				"elapsedMs": Fn([]string{}, "float", "Wall-clock milliseconds for the block."),
				"cpuMs":     Fn([]string{}, "float", "CPU milliseconds (user + sys) for the block."),
				"heapBytes": Fn([]string{}, "int", "Net heap bytes allocated during the block."),
				"allocs":    Fn([]string{}, "int", "Total bytes allocated during the block."),
				"gcCount":   Fn([]string{}, "int", "GC cycles during the block."),
				"report":    Fn([]string{}, "dict<string, any>", "The full measurement dict (elapsed_ms, cpu_ms, heap_alloc, allocs, gc_count)."),
			},
		}}
	}),
	"reflect": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"decorators":       Fn([]string{"any target"}, "list<dict<string, any>>", "Returns decorator metadata."),
			"parameters":       Fn([]string{"any function"}, "list<dict<string, any>>", "Returns one dict per parameter: name, type, hasDefault, variadic, the classes the type names, and typeArguments for a generic class."),
			"returnType":       Fn([]string{"any function"}, "string", "Returns a function's declared return type as written."),
			"functionName":     Fn([]string{"any function"}, "?string", "Returns the declared name of a function or method, or null for an anonymous function (1.51.0)."),
			"returnClass":      Fn([]string{"any function"}, "dict<string, any>", "Returns {class, elementClass, valueClass}, plus typeArguments for a generic class, for the declared return type, resolved in the function's module."),
			"resolveClass":     Fn([]string{"any scope", "string typeName"}, "?Type", "Resolves a class name as written in the module that declares scope (function, method, class or instance), or null."),
			"parentType":       Fn([]string{"any class"}, "?string", "Returns the extends clause of a class or instance's class as written, type arguments included, or null."),
			"resolveEnum":      Fn([]string{"any scope", "string typeName"}, "?Type", "Resolves an enum name as written in the module that declares scope (function, method, class or instance), or null."),
			"enumCases":        Fn([]string{"any enum"}, "list<dict<string, any>>", "Returns an enum's variants in declared order as {name, value, fields} dicts; value is null for an unbacked enum."),
			"enumBacking":      Fn([]string{"any enum"}, "?string", "Returns an enum's backing type (int or string), or null for an unbacked enum."),
			"parentClass":      Fn([]string{"any class"}, "?Type", "Returns the parent class value of a class or instance, resolved in the class's module, or null."),
			"doc":              Fn([]string{"any target"}, "string", "Returns the docblock of a function, method, class, interface, enum, or an instance's class or variant's enum."),
			"docs":             Fn([]string{"any target"}, "dict<string, any>", "Returns structured documentation metadata for the same targets as doc."),
			"typeOf":           Fn([]string{"any value"}, "Type", "Returns runtime type metadata."),
			"reaches":          Fn([]string{"any root", "any target"}, "bool", "Reports whether target is root or is reached from it through list and set elements, dict keys and values, instance fields, built-in error fields, enum variant payloads, bound method receivers and closure captures (not module-level variables), compared with is (1.53.3)."),
			"location":         Fn([]string{"any target"}, "?dict<string, any>", "Returns the source position of a function, class, interface, enum, or an instance's class or variant's enum as {module, line, column}; null when unknown (1.0.6)."),
			"exports":          Fn([]string{"Module module"}, "list<string>", "Lists the sorted names a module value exports."),
			"fields":           Fn([]string{"Type class", "bool inherited = false"}, "list<dict<string, any>>", "Returns the own fields of a class or instance's class, or with inherited: true its ancestors' too, each tagged with declaringClass. Sorted by name; position gives the declared order."),
			"methods":          Fn([]string{"Type class"}, "list<string>", "Returns the method names of a class, instance, enum or enum variant."),
			"class":            Fn([]string{"string name"}, "?Type", "Returns the named class itself, callable like the class, or null."),
			"interface":        Fn([]string{"string name"}, "?Type", "Returns the named interface itself, resolved like reflect.class, or null."),
			"className":        Fn([]string{"any value"}, "string", "Returns the class name of a value or class reference, or an interface's declared name."),
			"isBuiltin":        Fn([]string{"Type class"}, "bool", "True for a class exported by a built-in module (http.Request, test.Test), false for a class declared in source."),
			"classes":          Fn([]string{}, "list<Type>", "Returns every registered class."),
			"function":         Fn([]string{"string name"}, "?func", "Returns the named top-level function, callable, or null."),
			"module":           Fn([]string{"string name"}, "Module", "Looks up an imported module by name; null when nothing is imported under it."),
			"constructors":     Fn([]string{"Type class"}, "list<list<dict<string, any>>>", "Returns one parameter-metadata list per constructor overload of a class or an instance's class."),
			"method":           Fn([]string{"any target", "string name"}, "?func", "Returns the method bound to an instance or enum variant, or unbound (receiver first) for a class or enum."),
			"staticMethod":     Fn([]string{"Type class", "string name"}, "?func", "Returns a static method of a class or an instance's class, searching ancestors, or null."),
			"staticMethods":    Fn([]string{"Type class"}, "list<string>", "Returns the own static method names of a class or an instance's class."),
			"parent":           Fn([]string{"Type class"}, "?string", "Returns the parent class name of a class or instance, or null."),
			"interfaces":       Fn([]string{"Type class"}, "list<string>", "Returns the names of the interfaces a class or an instance's class implements."),
			"interfaceMethods": Fn([]string{"Type iface"}, "list<dict<string, any>>", "Returns method metadata declared by an interface."),
			"interfaceParents": Fn([]string{"Type iface"}, "list<string>", "Returns the names of an interface's parent interfaces."),
			"getField":         Fn([]string{"any instance", "string name"}, "any", "Reads an instance field by name."),
			"setField":         Fn([]string{"any instance", "string name", "any value"}, "any", "Writes an instance field by name, bypassing @immutable and set-once locks; returns the instance."),
			"hasDecorator":     Fn([]string{"any target", "string name"}, "bool", "Reports whether a target carries a decorator with exactly this name (case-sensitive)."),
			"decorator":        Fn([]string{"any target", "string name"}, "?dict<string, any>", "Returns metadata for the first decorator with exactly this name (case-sensitive), or null."),
			"typeBindings":     Fn([]string{"any value"}, "dict<string, string>", "Returns reified generic type bindings for a value."),
			"typeParameters":   Fn([]string{"any target"}, "list<string>", "Returns the declared type-parameter names of a class, interface or instance's class, in order."),
		}}
	}),
	"sys": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"exit":               Fn([]string{"int code"}, "void", "Exits the process."),
			"cwd":                Fn([]string{}, "string", "Returns the current working directory."),
			"getenv":             Fn([]string{"string name"}, "?string", "Reads an environment variable, or null when it is unset."),
			"setenv":             Fn([]string{"string name", "string value"}, "void", "Sets an environment variable."),
			"unsetenv":           Fn([]string{"string name"}, "void", "Removes an environment variable; removing an unset variable is not an error."),
			"onSignal":           Fn([]string{"string name", "func handler"}, "void", "Registers a handler for a named signal (SIGINT, SIGTERM, SIGHUP, SIGQUIT, SIGUSR1, SIGUSR2); the handler runs isolated and receives the signal name."),
			"clearSignal":        Fn([]string{"string name"}, "void", "Restores default delivery for a named signal."),
			"raise":              Fn([]string{"string name"}, "void", "Sends a named signal to the current process."),
			"environ":            Fn([]string{}, "dict<string, string>", "Returns every environment variable as a dict."),
			"bundleDir":          Fn([]string{}, "string", "Returns the extract directory of a built binary's embedded resources, or \"\" when not running from a bundle."),
			"packageRoot":        Fn([]string{}, "string", "Returns the current package manifest directory, or an empty string."),
			"appInfo":            Fn([]string{}, "dict<string, any>", "Returns the application identity: {name, version, runtime, packages}; a built binary reports its manifest and bundled packages."),
			"args":               Fn([]string{}, "list<string>", "Returns command-line arguments."),
			"run":                Fn([]string{"string command", "list<string> args = []"}, "dict<string, any>", "Runs a process.").Or("string command", "...string args"),
			"shell":              Fn([]string{"string command"}, "dict<string, any>", "Runs a command through the shell and returns its result."),
			"runWithOptions":     Fn([]string{"dict<string, any> options"}, "dict<string, any>", "Runs a command with options (command, args, cwd, env, timeoutMs)."),
			"start":              Fn([]string{"string command", "list<string> args = []"}, "ProcessHandle", "Starts a process for interaction.").Or("string command", "...string args"),
			"startWithOptions":   Fn([]string{"dict<string, any> options"}, "ProcessHandle", "Starts a process with options."),
			"processWrite":       Fn([]string{"ProcessHandle proc", "string text"}, "int", "Writes text to the process's stdin; returns the bytes written."),
			"processCloseStdin":  Fn([]string{"ProcessHandle proc"}, "void", "Closes the process's stdin; a repeat close does nothing."),
			"processReadStdout":  Fn([]string{"ProcessHandle proc"}, "string", "Reads all remaining stdout."),
			"processReadStderr":  Fn([]string{"ProcessHandle proc"}, "string", "Reads all remaining stderr."),
			"processReadStdoutN": Fn([]string{"ProcessHandle proc", "int n"}, "string", "Reads up to n bytes of stdout."),
			"processReadStderrN": Fn([]string{"ProcessHandle proc", "int n"}, "string", "Reads up to n bytes of stderr."),
			"processWait":        Fn([]string{"ProcessHandle proc"}, "int", "Waits for exit and returns the exit code; -1 when a signal ended the process."),
			"processKill":        Fn([]string{"ProcessHandle proc"}, "void", "Sends SIGKILL to the process."),
			"processSignal":      Fn([]string{"ProcessHandle proc", "string signal"}, "void", "Sends KILL, TERM, INT or HUP; the SIG prefix is optional."),
			"processPid":         Fn([]string{"ProcessHandle proc"}, "int", "Returns the OS process ID."),
			"sleep":              Fn([]string{"int milliseconds"}, "void", "Sleeps for a duration."),
			"platform":           Fn([]string{}, "string", "Returns OS platform."),
			"arch":               Fn([]string{}, "string", "Returns CPU architecture."),
			"version":            Fn([]string{}, "string", "Returns the running Geblang version, such as \"1.54.0\"; a built binary returns the version it was built with (1.54.0)."),
			"restricted":         Fn([]string{}, "bool", "Reports whether the program runs in restricted mode, where natives outside the allowed set throw PermissionError (1.55.0)."),
			"setGcPercent":       Fn([]string{"int percent"}, "int", "Sets how far the heap may grow past the live data before the next garbage collection, in percent (100 by default, as Go's GOGC), and returns the previous setting. Higher collects less often and uses more memory; a negative value turns collection off. Affects the whole process (1.38.0)."),
			"cpuCount":           Fn([]string{}, "int", "Returns how many CPUs this process can run code on at once (honours container CPU limits). Size a pool of CPU-bound async tasks with it (1.38.0)."),
			"hostname":           Fn([]string{}, "string", "Returns the machine hostname."),
			"username":           Fn([]string{}, "string", "Returns the active OS username."),
			"pid":                Fn([]string{}, "int", "Returns the current process id."),
			"executable":         Fn([]string{}, "string", "Returns the absolute path of the running executable: the geblang binary, or the program binary built by geblang build (1.53.2)."),
			"goroutineId":        Fn([]string{}, "int", "Returns the id of the current goroutine. Unique among live goroutines (reused after one exits); a stable key for goroutine-local / request-scoped state. Advanced (1.8.0)."),
			"tmpdir":             Fn([]string{}, "string", "Returns the temporary directory."),
			"homedir":            Fn([]string{}, "string", "Returns the home directory from HOME (USERPROFILE on Windows), falling back to the account's home directory."),
			"osVersion":          Fn([]string{}, "string", "Returns the OS kernel/release string (Linux: uname release; throws on unsupported platforms)."),
		}}
	}),
	"test": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"run":        Fn([]string{"Type testClass", "dict<string, any> options = {}"}, "dict<string, any>", "Runs tests for a class. Options: tags, methods (method-name globs) and filter (Class.method globs), case-insensitive."),
			"mock":       Fn([]string{"string moduleName", "dict<string, callable> replacements"}, "void", "Patch stdlib functions with user-supplied callables for the duration of the current @test method. Auto-restored between methods."),
			"patch":      Fn([]string{"any classOrObject", "string methodName", "callable replacement"}, "void", "Replace an instance method on a class or one object for the current @test method; the replacement receives the receiver then the call's arguments. Auto-restored between methods."),
			"restore":    Fn([]string{"any moduleOrTarget", "string name"}, "void", "Remove a single test.mock patch (module name, function name) or test.patch replacement (class or object, method name)."),
			"restoreAll": Fn([]string{}, "void", "Clear every active test.mock and test.patch replacement."),
		}, Classes: map[string]string{"Test": "Base class for unit tests. Subclass and annotate methods with @test, and with @cases(\"rows\") to run once for each row the method rows() returns. Use this.assertEquals / assertTrue / assertThrows / etc. inside test bodies."}}
	}),
	"web": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"new":             Fn([]string{}, "AppHandle", "Creates a web application."),
			"use":             Fn([]string{"AppHandle app", "func middleware"}, "void", "Adds middleware."),
			"before":          Fn([]string{"AppHandle app", "func middleware"}, "void", "Adds before middleware."),
			"after":           Fn([]string{"AppHandle app", "func middleware"}, "void", "Adds after middleware."),
			"route":           Fn([]string{"AppHandle app", "string method", "string path", "func handler"}, "void", "Adds a route."),
			"get":             Fn([]string{"AppHandle app", "string path", "func handler"}, "void", "Adds a GET route."),
			"post":            Fn([]string{"AppHandle app", "string path", "func handler"}, "void", "Adds a POST route."),
			"handle":          Fn([]string{"AppHandle app", "dict<string, any> request"}, "dict<string, any>", "Dispatches a request through the app: a request dict returns the response dict, an http.Request returns an http.Response.").OrReturning("http.Response", "AppHandle app", "http.Request request"),
			"headerPolicy":    Fn([]string{"AppHandle app", "dict<string, any> policy"}, "void", "Sets response headers web.handle adds to every response that lacks them, after all middleware: a default set plus path-prefix and route entries merged over it; {nonce} expands to a per-request nonce exposed as request _cspNonce."),
			"withHeader":      Fn([]string{"dict<string, any> response", "string name", "string value"}, "dict<string, any>", "Returns a response with a header; Set-Cookie adds a cookie, replacing only an earlier cookie of the same name."),
			"parseMultipart":  Fn([]string{"dict<string, any> request"}, "dict<string, dict<string, any>>", "Parses a multipart/form-data request body into {fields, files, fieldValues, fileValues}; the last two list every value of a repeated name. File names are RFC 2047-decoded, then reduced to their base name without control or bidi-override characters."),
			"serveFileMarker": Fn([]string{"dict<string, any> descriptor"}, "any", "Wraps a file descriptor in an unforgeable native marker the HTTP writer recognises for file serving."),
			"serveFilePath":   Fn([]string{"any marker"}, "string", "Reads the file path from a serve-file marker, or an empty string for any other value."),
		}}
	}),
	"websocket": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect":   Fn([]string{"string url", "dict<string, any> headers = {}", "dict<string, any> opts = {}"}, "WebSocketHandle", "Connects to a WebSocket URL and returns an opaque connection handle. opts: maxMessageBytes (default 1 MiB; 0 = unlimited), idleTimeoutMs (0 = off), writeTimeoutMs (default 10000), pingIntervalMs (0 = off). A negative or non-int option, an unknown key, non-dict opts or headers that are not dict<string, string> raise ValueError."),
			"upgrade":   Fn([]string{"func handler"}, "dict<string, func>", "Returns the upgrade descriptor {websocket: handler}; return it from a server handler to upgrade the request to WebSocket."),
			"sendText":  Fn([]string{"WebSocketHandle conn", "string message"}, "void", "Sends a text frame."),
			"readText":  Fn([]string{"WebSocketHandle conn"}, "string", "Reads a text frame."),
			"sendBytes": Fn([]string{"WebSocketHandle conn", "bytes data"}, "void", "Sends a binary frame."),
			"readBytes": Fn([]string{"WebSocketHandle conn"}, "bytes", "Reads a binary frame."),
			"close":     Fn([]string{"WebSocketHandle conn"}, "void", "Closes a WebSocket connection."),
		}}
	}),
	"compress": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"gzip":           Fn([]string{"bytes data"}, "bytes", "Compresses bytes with gzip."),
			"gunzip":         Fn([]string{"bytes data", "int maxBytes = 268435456"}, "bytes", "Decompresses gzip-compressed bytes. Output over maxBytes (default 256 MiB; 0 = no cap) raises IOError."),
			"deflate":        Fn([]string{"bytes data", "dict<string, any> opts = {}"}, "bytes", "Compresses bytes with zlib, or raw deflate. opts: format \"zlib\" (default) or \"raw\"; level 0 (store) to 9 (smallest). A wrong option raises ValueError (1.58.0)."),
			"inflate":        Fn([]string{"bytes data", "dict<string, any> opts = {}"}, "bytes", "Decompresses zlib or raw deflate data and ignores bytes after its end. opts: format \"zlib\" (default) or \"raw\"; maxBytes (default 256 MiB; 0 = no cap). Cut-off data and output over maxBytes raise IOError, other damage RuntimeError (1.58.0)."),
			"inflatePartial": Fn([]string{"bytes data", "dict<string, any> opts = {}"}, "dict<string, any>", "Decompresses as much as it can of damaged zlib or raw deflate data; returns {data, complete, error, consumed}. Takes the options of inflate; output over maxBytes still raises IOError (1.58.0)."),
		}}
	}),
	"archive_native": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"zipRead":       Fn([]string{"bytes data", "int maxBytes = 268435456"}, "list<dict<string, any>>", "Reads all zip entries, capping total decompressed bytes."),
			"zipWrite":      Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a zip archive."),
			"tarRead":       Fn([]string{"bytes data"}, "list<dict<string, any>>", "Reads all tar entries."),
			"tarWrite":      Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a tar archive."),
			"tarGzRead":     Fn([]string{"bytes data", "int maxBytes = 268435456"}, "list<dict<string, any>>", "Reads all gzipped tar entries, capping total decompressed bytes."),
			"tarGzWrite":    Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a gzipped tar archive."),
			"open":          Fn([]string{"string path", "string format"}, "ArchiveReader", "Opens a streaming archive handle; format is zip, tar or tar.gz."),
			"next":          Fn([]string{"any reader"}, "?dict<string, any>", "Returns the next streaming entry metadata."),
			"readBytes":     Fn([]string{"any entry", "int count"}, "bytes", "Reads bytes from the current entry."),
			"closeEntry":    Fn([]string{"any entry"}, "void", "Closes an entry."),
			"closeReader":   Fn([]string{"any reader"}, "void", "Closes an archive reader."),
			"create":        Fn([]string{"string path", "string format"}, "ArchiveWriter", "Creates a streaming archive handle; format is zip, tar or tar.gz."),
			"addFile":       Fn([]string{"any writer", "string name", "any source"}, "void", "Adds file bytes or a file path."),
			"addDir":        Fn([]string{"any writer", "string name"}, "void", "Adds a directory entry."),
			"closeWriter":   Fn([]string{"any writer"}, "void", "Finalizes an archive."),
			"extractEntry":  Fn([]string{"any entry", "string destination", "bool overwrite", "int maxEntryBytes", "int remainingBytes"}, "int", "Extracts one entry with path and size checks."),
			"validateEntry": Fn([]string{"any entry"}, "void", "Rejects unsafe entry names and link types."),
		}}
	}),
	"archive": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"open":       Fn([]string{"string path", "string format = \"auto\""}, "ArchiveReader", "Opens a streaming zip, tar, or tar.gz reader."),
			"create":     Fn([]string{"string path", "string format"}, "ArchiveWriter", "Creates a streaming zip, tar, or tar.gz writer."),
			"extract":    Fn([]string{"string path", "string destination", "dict<string, any> opts = {}"}, "list<string>", "Extracts an archive with path, entry-count, and decompressed-size limits."),
			"zipRead":    Fn([]string{"bytes data", "int maxBytes = 268435456"}, "list<dict<string, any>>", "Reads a zip archive and returns a list of {name, data, isDir, size, safeName} entry dicts; safeName is false for a name archive.extract would reject. Total decompressed size over maxBytes (default 256 MiB; 0 = no cap) raises IOError."),
			"zipWrite":   Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a zip archive from a list of {name, data} entries (data may be string or bytes)."),
			"tarRead":    Fn([]string{"bytes data"}, "list<dict<string, any>>", "Reads an uncompressed tar archive and returns a list of {name, data, isDir, size, safeName} entry dicts; safeName is false for a name archive.extract would reject."),
			"tarWrite":   Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a tar archive from a list of {name, data} entries."),
			"tarGzRead":  Fn([]string{"bytes data", "int maxBytes = 268435456"}, "list<dict<string, any>>", "Reads a gzipped tar (.tar.gz / .tgz) archive into {name, data, isDir, size, safeName} entry dicts. Total decompressed size over maxBytes (default 256 MiB; 0 = no cap) raises IOError."),
			"tarGzWrite": Fn([]string{"list<dict<string, any>> entries"}, "bytes", "Writes a gzipped tar (.tar.gz / .tgz) archive."),
		}, Classes: map[string]string{
			"ArchiveReader": "Streaming archive cursor. Close it after use.",
			"ArchiveEntry":  "Current archive entry with name, size, isDir, safeName (false for a name archive.extract would reject), and bounded readBytes.",
			"ArchiveWriter": "Streaming archive writer. Close it to finalize output.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"ArchiveReader": {
				"next":  Fn([]string{}, "?ArchiveEntry", "Returns the next entry or null at EOF and closes the previous entry."),
				"close": Fn([]string{}, "void", "Closes the archive and current entry."),
			},
			"ArchiveEntry": {
				"readBytes": Fn([]string{"int n"}, "bytes", "Reads up to n bytes of the entry."),
				"close":     Fn([]string{}, "void", "Closes this entry."),
			},
			"ArchiveWriter": {
				"addFile": Fn([]string{"string name", "any source"}, "void", "Streams bytes, a file path, or a binary stream into an entry."),
				"addDir":  Fn([]string{"string name"}, "void", "Adds a directory entry."),
				"close":   Fn([]string{}, "void", "Finalizes and closes the archive."),
			},
		}}
	}),
	"crypt": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"md5":                     Fn([]string{"string|bytes data"}, "string", "MD5 hash as lowercase hex (legacy use only). Accepts string or bytes."),
			"sha1":                    Fn([]string{"string|bytes data"}, "string", "SHA-1 hash as lowercase hex (legacy use only). Accepts string or bytes."),
			"sha256":                  Fn([]string{"string|bytes data"}, "string", "SHA-256 hash as lowercase hex. Accepts string or bytes."),
			"sha384":                  Fn([]string{"string|bytes data"}, "string", "SHA-384 hash as lowercase hex. Accepts string or bytes."),
			"sha512":                  Fn([]string{"string|bytes data"}, "string", "SHA-512 hash as lowercase hex. Accepts string or bytes."),
			"sha3_256":                Fn([]string{"string|bytes data"}, "string", "SHA3-256 hash as lowercase hex. Accepts string or bytes."),
			"blake2b":                 Fn([]string{"string|bytes data"}, "string", "BLAKE2b hash as lowercase hex. Accepts string or bytes."),
			"crc32":                   Fn([]string{"string|bytes data"}, "int", "CRC32 checksum (not cryptographic). Accepts string or bytes."),
			"hmac":                    Fn([]string{"string algorithm", "string|bytes secret", "string|bytes message"}, "string", "HMAC as lowercase hex; algorithm is sha1, sha256, sha384 or sha512."),
			"hmacBytes":               Fn([]string{"string algorithm", "string|bytes secret", "string|bytes message"}, "bytes", "HMAC as raw bytes; algorithm is sha1, sha256, sha384 or sha512."),
			"hmacSha256":              Fn([]string{"string|bytes secret", "string|bytes message"}, "string", "HMAC-SHA256 as lowercase hex. Both args accept string or bytes."),
			"hmacSha256Bytes":         Fn([]string{"string|bytes secret", "string|bytes message"}, "bytes", "HMAC-SHA256 as raw bytes. Both args accept string or bytes."),
			"randomHex":               Fn([]string{"int byteCount"}, "string", "Cryptographically random hex string of 2N chars. Prefer secrets.randomHex."),
			"bcryptHash":              Fn([]string{"string password", "int cost = 10"}, "string", "Hashes a password with bcrypt. A password that is not a string or is over 72 bytes, or a cost that is not an int or is below 4 or above 16, raises ValueError."),
			"bcryptVerify":            Fn([]string{"string password", "string hash"}, "bool", "Verifies a bcrypt password hash; false when the hash cost is above 16."),
			"argon2idHash":            Fn([]string{"string password", "dict<string, any> options = {}"}, "string", "Hashes a password with Argon2id (PHC format). memory above 262144 KiB, time or parallelism above 16, a non-int option, or an unknown key raises ValueError."),
			"argon2idVerify":          Fn([]string{"string password", "string hash"}, "bool", "Verifies an Argon2id password hash; false when the hash asks for memory above 262144 KiB or time or parallelism above 16."),
			"passwordHash":            Fn([]string{"string password", "dict<string, any> opts = {}"}, "string", "PHP-compatible password hash. opts.algorithm: \"argon2id\" (default), \"bcrypt\" (emits $2y$; over 72 bytes raises ValueError), or \"argon2i\". opts.cost (bcrypt; requires algorithm \"bcrypt\", else ValueError; below 4 or above 16 raises ValueError) / opts.memory / opts.time / opts.parallelism (argon2; above 262144 KiB / 16 / 16 raises ValueError). A non-string algorithm, a non-int cost or argon2 option, or a key the algorithm does not read raises ValueError. Output round-trips with PHP password_hash / password_verify."),
			"passwordVerify":          Fn([]string{"string password", "string hash"}, "bool", "PHP-compatible password verify. Auto-detects bcrypt ($2a$/$2b$/$2y$) and Argon2 ($argon2i$/$argon2id$) by hash prefix; returns false on any malformed input and on a hash whose cost is over the verification limits (argon2 memory 262144 KiB, time 16, parallelism 16; bcrypt cost 16)."),
			"base64Encode":            Fn([]string{"string text"}, "string", "Base64-encodes a string. For bytes use encoding.base64Encode."),
			"base64Decode":            Fn([]string{"string text"}, "string", "Base64-decodes a string."),
			"jwtSign":                 Fn([]string{"any payload", "any key", "dict<string, any> opts = {}"}, "string", "Signs a JWT. opts.alg picks the algorithm (HS256/384/512, RS256/384/512, PS256/384/512, ES256/384/512, EdDSA; case-sensitive, any other value raises ValueError); defaults to HS256. key is the HMAC secret (non-empty string/bytes; an empty one or a PEM raises ValueError) or a PEM private key; an RSA key must be 2048 to 8192 bits. \"none\", or an alg missing from opts.allowedAlgs, raises ValueError; opt in to \"none\" by passing it inside opts.allowedAlgs. opts.kid sets the header kid; opts.typ (non-empty string, default \"JWT\") sets the header typ. Any other opts key, or an opts value of the wrong type, raises ValueError."),
			"jwtVerify":               Fn([]string{"string token", "any key", "dict<string, any> opts = {}"}, "?dict<string, any>", "Verifies a JWT. key is a secret (string/bytes), a public PEM (string/bytes), or a JWK/JWKS dict (selected by the token's kid and alg; a key whose use is not sig is skipped). An RSA key must be 2048 to 8192 bits. Refuses a token with a crit header. The allow-list is pinned to the key type; opts.allowedAlgs (list<string>) only narrows it to the listed algorithms of that family; include \"none\" to accept unsigned tokens. Rejects tokens past exp or before nbf; opts.leewaySeconds allows clock skew and opts.now fixes the clock. opts.issuer (non-empty string) requires iss to equal it; opts.audience (non-empty string) requires aud to equal it or, for a list of strings, contain it. Any other opts key, or an opts value of the wrong type, raises ValueError. Returns the payload or null on failure, including an HS token with an empty secret."),
			"jwtVerifyDetailed":       Fn([]string{"string token", "any key", "dict<string, any> opts = {}"}, "dict<string, any>", "Same checks and opts as jwtVerify; returns {valid, payload, reason}. reason is null when valid, else malformed, unsupported_critical_header, algorithm_not_allowed, key_not_found, weak_key, bad_signature, expired, not_yet_valid, invalid_claim, invalid_issuer or invalid_audience; payload is null unless valid."),
			"jwk":                     Fn([]string{"string pem", "dict<string, any> opts = {}"}, "dict<string, any>", "Builds the RFC 7517 public JWK for a public, certificate, or private PEM. opts may set kid (default: RFC 7638 thumbprint), alg, and use."),
			"jwks":                    Fn([]string{"list<any> keys"}, "dict<string, any>", "Builds an RFC 7517 JWKS document ({keys: [...]}) from PEM strings, {pem, kid, alg} dicts, or ready JWK dicts."),
			"jwtDecode":               Fn([]string{"string token"}, "dict<string, any>", "Decodes a JWT without verifying the signature; returns {header, payload}."),
			"sign":                    Fn([]string{"string alg", "any privateKey", "any data", "dict<string, any> opts = {}"}, "bytes", "Signs a string (its UTF-8 bytes) or bytes with a private key PEM. alg is ES256/384/512, RS256/384/512, PS256/384/512 or EdDSA; the function hashes the data itself. opts.ecdsaFormat (ES algorithms only) is \"der\" (default) or \"raw\". Every failure raises ValueError."),
			"verify":                  Fn([]string{"string alg", "any key", "any data", "bytes signature", "dict<string, any> opts = {}"}, "bool", "Verifies a signature over a string (its UTF-8 bytes) or bytes. key is a public key or certificate PEM (string/bytes; a certificate's trust and expiry are not checked) or a JWK dict. alg is ES256/384/512, RS256/384/512, PS256/384/512 or EdDSA. opts.ecdsaFormat (ES algorithms only) is \"der\" (default) or \"raw\". Returns false for a wrong or malformed signature; an unsupported alg, an invalid key, a key that does not match alg, or a wrong argument or option raises ValueError."),
			"generateRsaKey":          Fn([]string{"int bits = 2048"}, "string", "Generates an RSA private key as PKCS#8 PEM. bits outside 1024-8192, or not an int, raise ValueError."),
			"generateEcKey":           Fn([]string{"string curve = \"P-256\""}, "string", "Generates an ECDSA private key as PKCS#8 PEM."),
			"generateEd25519Key":      Fn([]string{}, "string", "Generates an Ed25519 private key as PKCS#8 PEM."),
			"publicKey":               Fn([]string{"string privatePem"}, "string", "Extracts the public key from any supported private key PEM."),
			"generateSelfSignedCert":  Fn([]string{"dict<string, any> options"}, "dict<string, string>", "Generates a self-signed X.509 certificate and returns {cert, key} PEMs. An unknown key, an option of the wrong type, an unknown keyType, a notBefore that is not RFC 3339 or a validDays outside 1 to 36500 raises ValueError."),
			"generateCsr":             Fn([]string{"dict<string, any> options"}, "string", "Generates a PKCS#10 CSR PEM. An unknown key or an option of the wrong type raises ValueError."),
			"parseCert":               Fn([]string{"string pem"}, "dict<string, any>", "Parses an X.509 certificate PEM, including its publicKey (PEM) and raw extensions (oid/critical/value)."),
			"signCertificate":         Fn([]string{"dict<string, any> options"}, "string", "Signs a CSR with a CA key + cert and returns the issued certificate PEM. Options: csr, caCert, caKey (all PEM strings), validDays (default 365, 1 to 36500), isCA (default false), dnsNames, ipAddresses, serialBits (default 128, 32 to 159). An unknown key, an option of the wrong type, or an ipAddresses entry that is not an IP, raises ValueError."),
			"verifyCertChain":         Fn([]string{"dict<string, any> options"}, "list<dict<string, any>>", "Verifies a certificate chain's signatures up to a trusted root, throwing on failure. Options: leaf (PEM), roots (list of PEM, required), intermediates (list of PEM), time (RFC3339), skipExpiry (bool), allowCritical (list of OIDs of critical extensions of the leaf that you have checked yourself). Returns the validated chain leaf-to-root."),
			"asn1Decode":              Fn([]string{"bytes der"}, "any", "Decodes a DER-encoded ASN.1 value into a nested structure (sequences to lists, integers, octet-strings to bytes, OIDs, booleans, context-tagged dicts). Data nested more than 512 levels deep raises an error."),
			"parseAndroidAttestation": Fn([]string{"string pem"}, "dict<string, any>", "Parses the Android Key Attestation extension into attestationVersion, security levels, attestationChallenge, uniqueId, and keyOrigin."),
			"pkcs12Decode":            Fn([]string{"bytes pfx", "string password = \"\""}, "dict<string, any>", "Decodes a PKCS#12 / PFX archive and returns {key, cert, caCerts}; key is a PKCS#8 PEM, cert is a CERTIFICATE PEM (or null), caCerts is a list of CERTIFICATE PEM strings."),
			"jweEncrypt":              Fn([]string{"string|bytes payload", "any key", "dict<string, any> opts = {}"}, "string", "Encrypts a payload as a JWE compact-serialised token. opts.alg picks the key-wrap algorithm (dir, RSA-OAEP-256); opts.enc picks the content cipher (A256GCM only). dir requires a 32-byte CEK; RSA-OAEP-256 requires an RSA public key PEM."),
			"jweDecrypt":              Fn([]string{"string token", "any key"}, "bytes", "Decrypts a JWE compact token using the supplied key (32-byte CEK for dir, RSA private key PEM for RSA-OAEP-256) and returns the plaintext bytes. Throws for a token with a crit or zip header."),
			"jwtSignRS256":            Fn([]string{"any payload", "string privatePem"}, "string", "Deprecated: use crypt.jwtSign(payload, privatePem, {alg: \"RS256\"})."),
			"jwtVerifyRS256":          Fn([]string{"string token", "string publicPem"}, "?dict<string, any>", "Deprecated: use crypt.jwtVerify(token, publicPem, {allowedAlgs: [\"RS256\"]})."),
			"jwtSignES256":            Fn([]string{"any payload", "string privatePem"}, "string", "Deprecated: use crypt.jwtSign(payload, privatePem, {alg: \"ES256\"})."),
			"jwtVerifyES256":          Fn([]string{"string token", "string publicPem"}, "?dict<string, any>", "Deprecated: use crypt.jwtVerify(token, publicPem, {allowedAlgs: [\"ES256\"]})."),
			"aesEncrypt":              Fn([]string{"bytes key", "string|bytes plaintext", "?bytes associatedData = null"}, "dict<string, bytes>", "AES-256-GCM encrypt; returns {nonce, ciphertext}."),
			"aesDecrypt":              Fn([]string{"bytes key", "bytes nonce", "bytes ciphertext", "?bytes associatedData = null"}, "bytes", "AES-256-GCM decrypt; throws on authentication failure."),
			"aesCbcEncrypt":           Fn([]string{"bytes key", "bytes iv", "string|bytes data", "dict<string, any> opts = {}"}, "bytes", "AES-CBC encrypt, for formats that demand it; it does not detect changed data, so prefer aesEncrypt. key has 16, 24 or 32 bytes and iv 16. opts.padding is \"pkcs7\" (default) or \"none\" (1.58.0)."),
			"aesCbcDecrypt":           Fn([]string{"bytes key", "bytes iv", "bytes data", "dict<string, any> opts = {}"}, "bytes", "AES-CBC decrypt. opts.padding is \"pkcs7\" (default) or \"none\". Wrong padding raises RuntimeError with one fixed message; a wrong length raises ValueError (1.58.0)."),
			"rc4":                     Fn([]string{"bytes key", "bytes data"}, "bytes", "RC4, a broken cipher, only for reading old data; the same call encrypts and decrypts. key has 1 to 256 bytes (1.58.0)."),
			"chacha20Encrypt":         Fn([]string{"bytes key", "string|bytes plaintext", "?bytes associatedData = null"}, "dict<string, bytes>", "XChaCha20-Poly1305 encrypt; returns {nonce, ciphertext}."),
			"chacha20Decrypt":         Fn([]string{"bytes key", "bytes nonce", "bytes ciphertext", "?bytes associatedData = null"}, "bytes", "XChaCha20-Poly1305 decrypt; throws on authentication failure."),
		}}
	}),
	"process": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"run":              Fn([]string{"string cmd", "list<string> args = []", "dict<string, any> opts = {}"}, "Result", "Runs a command to completion and returns a Result; opts takes cwd, env and timeoutMs.").Or("string cmd", "...string args"),
			"runWithOptions":   Fn([]string{"dict<string, any> options"}, "Result", "Runs a command with options (command, args, cwd, env, timeoutMs)."),
			"shell":            Fn([]string{"string command"}, "Result", "Runs a command through the shell and returns a Result."),
			"start":            Fn([]string{"string cmd", "list<string> args = []"}, "Process", "Starts a process for interaction.").Or("string cmd", "...string args"),
			"startWithOptions": Fn([]string{"dict<string, any> options"}, "Process", "Starts a process with options."),
			"pid":              Fn([]string{}, "int", "Returns the current process id."),
			"ppid":             Fn([]string{}, "int", "Returns the parent process id."),
			"uid":              Fn([]string{}, "int", "Returns the current real user id (unix; throws on unsupported platforms)."),
			"gid":              Fn([]string{}, "int", "Returns the current real group id (unix; throws on unsupported platforms)."),
			"euid":             Fn([]string{}, "int", "Returns the current effective user id (unix; throws on unsupported platforms)."),
			"egid":             Fn([]string{}, "int", "Returns the current effective group id (unix; throws on unsupported platforms)."),
			"groups":           Fn([]string{}, "list<int>", "Returns the supplementary group ids (unix; throws on unsupported platforms)."),
			"list":             Fn([]string{}, "list<dict<string, any>>", "Returns running processes as dicts with pid, ppid, name, cmdline, state (Linux; throws on unsupported platforms)."),
			"info":             Fn([]string{"int pid"}, "?dict<string, any>", "Returns one process as a dict, or null if absent (Linux; throws on unsupported platforms)."),
			"exists":           Fn([]string{"int pid"}, "bool", "Reports whether a process with the given pid is running."),
			"setuid":           Fn([]string{"int uid"}, "void", "Sets the real user id (unix, root-only). Privileged: requires the --allow-process-control launch flag, else throws PermissionError."),
			"setgid":           Fn([]string{"int gid"}, "void", "Sets the real group id (unix, root-only). Privileged: requires the --allow-process-control launch flag, else throws PermissionError."),
			"kill":             Fn([]string{"int pid"}, "void", "Sends SIGKILL to an arbitrary pid. Privileged: requires the --allow-process-control launch flag, else throws PermissionError."),
			"signal":           Fn([]string{"int pid", "string name"}, "void", "Sends a named signal to an arbitrary pid. Privileged: requires the --allow-process-control launch flag, else throws PermissionError."),
		}, Classes: map[string]string{
			"Process": "A running child process. Returned by process.start(); read/write its streams and wait().",
			"Result":  "A finished command result with code, stdout, stderr, and timedOut.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Result": {
				"isOk":     Fn([]string{}, "bool", "Reports whether the exit code is 0."),
				"code":     Fn([]string{}, "int", "Returns the exit code."),
				"stdout":   Fn([]string{}, "string", "Returns the captured stdout."),
				"stderr":   Fn([]string{}, "string", "Returns the captured stderr."),
				"timedOut": Fn([]string{}, "bool", "Reports whether the process was killed by the timeout."),
			},
			"Process": {
				"write":       Fn([]string{"string text"}, "int", "Writes text to the process's stdin."),
				"closeStdin":  Fn([]string{}, "void", "Closes the process's stdin; a repeat close does nothing."),
				"readStdout":  Fn([]string{}, "string", "Reads all remaining stdout."),
				"readStderr":  Fn([]string{}, "string", "Reads all remaining stderr."),
				"readStdoutN": Fn([]string{"int n"}, "string", "Reads up to n bytes from stdout."),
				"readStderrN": Fn([]string{"int n"}, "string", "Reads up to n bytes from stderr."),
				"wait":        Fn([]string{}, "int", "Waits for the process to exit and returns its exit code."),
				"kill":        Fn([]string{}, "void", "Sends SIGKILL."),
				"signal":      Fn([]string{"string name"}, "void", "Sends KILL, TERM, INT or HUP; the SIG prefix is optional."),
				"pid":         Fn([]string{}, "int", "Returns the OS process ID."),
			},
		}}
	}),
	"profile": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"now":      Fn([]string{}, "int", "Returns an opaque monotonic timestamp token to pass to elapsed()."),
			"elapsed":  Fn([]string{"int start"}, "float", "Returns milliseconds elapsed since a profile.now() timestamp."),
			"memStats": Fn([]string{}, "dict<string, int>", "Returns current memory statistics in bytes and counts (alloc, totalAlloc, sys, heapAlloc, heapSys, heapObjects, numGC, goroutines)."),
			"gc":       Fn([]string{}, "void", "Forces a garbage-collection cycle."),
		}}
	}),
	"dotenv": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"load":         Fn([]string{"string path = \".env\""}, "dict<string, string>", "Loads and parses a .env file; a malformed line raises ValueError naming the path and line."),
			"parse":        Fn([]string{"string text"}, "dict<string, string>", "Parses .env-format text into a dict; a malformed line raises ValueError naming the line."),
			"apply":        Fn([]string{"dict<string, string> vars"}, "void", "Sets each variable that is not already in the process environment; existing variables win."),
			"loadAndApply": Fn([]string{"string path = \".env\""}, "dict<string, string>", "Loads a .env file and sets each variable not already in the environment."),
		}}
	}),
	"serde": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":     Fn([]string{"string format", "string text"}, "any", "Parses text in the given format: json, yaml (or yml) or toml."),
			"stringify": Fn([]string{"string format", "any value"}, "string", "Encodes a value in the given format: json, yaml (or yml) or toml."),
		}}
	}),
	"smtp": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"message": Fn([]string{"dict<string, any> fields"}, "string", "Renders a message dict (from, to, cc, bcc, replyTo, subject, text, html, headers, attachments) as raw RFC 5322 text. An unknown key, or a wrong-typed or malformed field, in the message or an attachment raises ValueError."),
			"send":    Fn([]string{"dict<string, any> transport", "dict<string, any> message"}, "dict<string, any>", "Sends a message through an SMTP transport and returns {ok, recipients}. Refuses an unencrypted connection to a non-loopback host unless transport.requireTLS is false. transport.tls / transport.startTLS take a bool or a dict {minVersion: \"1.2\" or \"1.3\"} that turns the mode on; other dict keys raise ValueError. transport.timeoutMs (default 30000) bounds connecting and the session; a server reply over 1 MiB raises IOError. An unknown key or wrong-typed field in the transport, message or an attachment raises ValueError."),
		}}
	}),
	"ext": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect":         Fn([]string{"string address"}, "ExtensionHandle", "Connects to an extension server over a socket."),
			"load":            Fn([]string{"string name"}, "ExtensionHandle", "Loads a registered extension by name."),
			"call":            Fn([]string{"ExtensionHandle conn", "string function", "...any args"}, "any", "Calls an extension function."),
			"callWithOptions": Fn([]string{"ExtensionHandle conn", "string function", "dict<string, any> options", "...any args"}, "any", "Calls an extension function with options (timeoutMs, maxResponseBytes). A negative option raises ValueError."),
			"functions":       Fn([]string{"ExtensionHandle conn"}, "list<string>", "Lists the functions exposed by an extension."),
			"close":           Fn([]string{"ExtensionHandle conn"}, "void", "Closes an extension connection."),
		}}
	}),
	"calendar_native": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"addPeriod": Fn([]string{"int unix", "int years", "int months", "int days", "string zone"}, "int", "Applies clamped calendar arithmetic in a zone."),
			"candidate": Fn([]string{"int start", "string frequency", "int interval", "int index", "string zone", "list<int> weekdays"}, "?int", "Resolves one local-wall-time recurrence candidate."),
			"indexNear": Fn([]string{"int start", "int from", "string frequency", "int interval", "string zone", "list<int> weekdays"}, "int", "Finds a recurrence index near a range start."),
			"localDate": Fn([]string{"int unix", "string zone"}, "dict<string, any>", "Returns the local date and ISO weekday."),
			"validDate": Fn([]string{"string date"}, "bool", "Validates a strict YYYY-MM-DD date."),
		}}
	}),
	"datetime.period": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"isBusinessDay":   Fn([]string{"datetime.Instant instant", "string zone = \"UTC\"", "list<string> holidays = []"}, "bool", "Reports whether a local date is a weekday outside the holiday list."),
			"addBusinessDays": Fn([]string{"datetime.Instant instant", "int count", "string zone = \"UTC\"", "list<string> holidays = []"}, "datetime.Instant", "Moves by business days while preserving local time."),
		}, Classes: map[string]string{
			"Period":     "Calendar amount with years, months, and days; clamps month ends.",
			"Recurrence": "Lazy daily, weekly, monthly, or yearly local-wall-time schedule.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Period": {
				"addTo": Fn([]string{"datetime.Instant instant", "string zone = \"UTC\""}, "datetime.Instant", "Applies years, months, then days with clamping."),
			},
			"Recurrence": {
				"candidate":   Fn([]string{"int index"}, "?datetime.Instant", "Returns one candidate before recurrence filters."),
				"occurrences": Fn([]string{"int limit"}, "generator<datetime.Instant>", "Yields up to limit occurrences."),
				"between":     Fn([]string{"datetime.Instant from", "datetime.Instant to", "int limit"}, "generator<datetime.Instant>", "Yields occurrences in a half-open range."),
			},
		}}
	}),
	"datetime": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"sleep":          Fn([]string{"int milliseconds"}, "void", "Blocks the current thread for the given milliseconds."),
			"nowUnix":        Fn([]string{}, "int", "Current Unix time in seconds."),
			"unix":           Fn([]string{"int seconds"}, "string", "Formats Unix seconds as an RFC3339 UTC timestamp."),
			"parse":          Fn([]string{"string text", "string layout = \"\""}, "int", "Parses a date/time string into a Unix timestamp (RFC3339, or a strftime/preset/Go layout)."),
			"format":         Fn([]string{"int unix", "string layout"}, "string", "Formats a Unix timestamp; layout is strftime (%Y-%m-%d), a preset name, or a Go layout."),
			"addSeconds":     Fn([]string{"int unix", "int seconds"}, "int", "Adds seconds to a Unix timestamp."),
			"addDays":        Fn([]string{"int unix", "int days"}, "int", "Adds days to a Unix timestamp."),
			"addMonths":      Fn([]string{"int unix", "int months"}, "int", "Adds months to a Unix timestamp."),
			"addYears":       Fn([]string{"int unix", "int years"}, "int", "Adds years to a Unix timestamp."),
			"diff":           Fn([]string{"int from", "int to"}, "dict<string, any>", "Returns the difference between two Unix timestamps."),
			"toLocal":        Fn([]string{"int unix", "string zone"}, "string", "Renders a Unix timestamp in a zone."),
			"toUtc":          Fn([]string{"int unix"}, "string", "Renders a Unix timestamp as UTC RFC3339."),
			"now":            Fn([]string{"string zone = \"UTC\""}, "dict<string, any>", "Returns parts of the current date/time."),
			"nowInstant":     Fn([]string{}, "Instant", "Returns the current Instant value."),
			"fromUnixMillis": Fn([]string{"int millis"}, "Instant", "Builds an Instant from Unix milliseconds, keeping the fraction of a second."),
			"fromUnixNanos":  Fn([]string{"int nanos"}, "Instant", "Builds an Instant from Unix nanoseconds, keeping the fraction of a second."),
			"make":           Fn([]string{"int year", "int month", "int day", "int hour = 0", "int minute = 0", "int second = 0"}, "int", "Builds a Unix timestamp from parts."),
			"formatRFC3339":  Fn([]string{"int unix"}, "string", "Renders RFC3339 ('2006-01-02T15:04:05Z')."),
			"formatDate":     Fn([]string{"int unix"}, "string", "Renders YYYY-MM-DD."),
			"formatTime":     Fn([]string{"int unix"}, "string", "Renders HH:MM:SS."),
			"formatHTTP":     Fn([]string{"int unix"}, "string", "Renders an HTTP-date (RFC 1123)."),
			"partsInZone":    Fn([]string{"int unix", "string zone"}, "dict<string, any>", "Returns date/time parts in the given zone."),
			"parseRFC3339":   Fn([]string{"string text"}, "int", "Parses an RFC3339 timestamp into Unix seconds."),
			"weekdayName":    Fn([]string{"int weekday"}, "string", "Returns the English weekday name for 0 (Sunday) to 6 (Saturday); other values wrap modulo 7."),
			"monthName":      Fn([]string{"int month"}, "string", "Returns the English month name for 1 to 12; other values throw."),
		}, Classes: map[string]string{
			"Instant":  "Immutable point-in-time value.",
			"Duration": "Immutable duration value.",
			"Zone":     "Time zone identifier.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Instant": {
				"unix":          Fn([]string{}, "int", "Whole Unix seconds (any fraction rounded down)."),
				"toUnix":        Fn([]string{}, "int", "Whole Unix seconds (any fraction rounded down)."),
				"toUnixMillis":  Fn([]string{}, "int", "Unix milliseconds, including the fraction of a second."),
				"toUnixNanos":   Fn([]string{}, "int", "Unix nanoseconds, including the fraction of a second."),
				"format":        Fn([]string{"string layout"}, "string", "Formats with a layout: strftime (%Y-%m-%d), a preset name, or a Go layout."),
				"formatRFC3339": Fn([]string{}, "string", "Renders RFC3339."),
				"formatHTTP":    Fn([]string{}, "string", "Renders an HTTP-date (RFC 1123)."),
				"toUtc":         Fn([]string{}, "string", "Renders RFC3339 in UTC."),
				"toLocal":       Fn([]string{"Zone|string zone"}, "string", "Renders RFC3339 in the given zone."),
				"add":           Fn([]string{"Duration duration"}, "Instant", "Returns a new Instant offset by the duration."),
				"sub":           Fn([]string{"Duration duration"}, "Instant", "Returns a new Instant offset back by the duration."),
				"addSeconds":    Fn([]string{"int seconds"}, "Instant", "Returns a new Instant offset by whole seconds."),
				"addDays":       Fn([]string{"int days"}, "Instant", "Returns a new Instant offset by whole days."),
				"addMonths":     Fn([]string{"int months"}, "Instant", "Returns a new Instant offset by whole months."),
				"addYears":      Fn([]string{"int years"}, "Instant", "Returns a new Instant offset by whole years."),
				"diff":          Fn([]string{"Instant other"}, "Duration", "Returns the exact (absolute) duration between two Instants."),
				"isBefore":      Fn([]string{"Instant other"}, "bool", "Reports whether this Instant is earlier."),
				"isAfter":       Fn([]string{"Instant other"}, "bool", "Reports whether this Instant is later."),
				"equals":        Fn([]string{"Instant other"}, "bool", "Reports whether two Instants are equal."),
				"inZone":        Fn([]string{"Zone|string zone"}, "dict<string, any>", "Returns date/time parts in the zone."),
				"parts":         Fn([]string{}, "dict<string, any>", "Returns UTC date/time parts; a nanos entry is added when there is a fraction of a second."),
				"year":          Fn([]string{}, "int", "UTC year."),
				"month":         Fn([]string{}, "int", "UTC month (1-12)."),
				"day":           Fn([]string{}, "int", "UTC day of month."),
				"hour":          Fn([]string{}, "int", "UTC hour (0-23)."),
				"minute":        Fn([]string{}, "int", "UTC minute."),
				"second":        Fn([]string{}, "int", "UTC second."),
				"weekday":       Fn([]string{}, "int", "ISO weekday (1=Monday .. 7=Sunday)."),
				"dayOfYear":     Fn([]string{}, "int", "Day of the year (1-366)."),
				"isWeekend":     Fn([]string{}, "bool", "Reports whether the day is Saturday or Sunday."),
				"copy":          Fn([]string{}, "Instant", "Returns an identical Instant (immutable, so a structural copy)."),
				"toString":      Fn([]string{}, "string", "RFC 3339 rendering, with the fraction of a second when there is one."),
			},
			"Duration": {
				"seconds":   Fn([]string{}, "int", "Whole seconds, truncated toward zero."),
				"inSeconds": Fn([]string{}, "int", "Whole seconds, truncated toward zero."),
				"inMillis":  Fn([]string{}, "int", "Milliseconds, truncated toward zero."),
				"inNanos":   Fn([]string{}, "int", "Whole nanoseconds."),
				"abs":       Fn([]string{}, "Duration", "Absolute value."),
				"negate":    Fn([]string{}, "Duration", "Returns the negated duration."),
				"add":       Fn([]string{"Duration other"}, "Duration", "Sum of two durations."),
				"sub":       Fn([]string{"Duration other"}, "Duration", "Difference of two durations."),
				"toDict":    Fn([]string{}, "dict<string, any>", "Returns {days, hours, minutes, seconds} parts, plus nanos when there is a fraction."),
				"toString":  Fn([]string{}, "string", "Seconds with any fraction (e.g. \"3600s\", \"1.5s\")."),
			},
			"Zone": {
				"name":     Fn([]string{}, "string", "Zone name (e.g. \"UTC\", \"America/New_York\")."),
				"offset":   Fn([]string{}, "int", "Current offset from UTC in seconds."),
				"offsetAt": Fn([]string{"Instant at"}, "int", "Offset from UTC in seconds at the given Instant."),
				"toString": Fn([]string{}, "string", "Zone name."),
			},
		}}
	}),
	"binary": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"pack":        Fn([]string{"string format", "...any values"}, "bytes", "Pack values into bytes using a Python struct-style format string."),
			"unpack":      Fn([]string{"string format", "bytes data"}, "list<int|float|bytes>", "Decode bytes into a list of typed values (integer codes give int, f/d give float, Ns gives bytes)."),
			"unpackNamed": Fn([]string{"list<dict<string, string>> spec", "bytes data"}, "dict<string, int|float|bytes>", "Decode bytes into a dict; spec items are {name, type} pairs whose type is a format fragment."),
			"size":        Fn([]string{"string format"}, "int", "Number of bytes the format consumes."),
		}}
	}),
	"encoding": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"decodeText":      Fn([]string{"bytes data", "string charset", "dict<string, any> opts = {}"}, "string", "Decodes bytes in a named character set. opts.errors: replace (default) or strict."),
			"encodeText":      Fn([]string{"string text", "string charset", "dict<string, any> opts = {}"}, "bytes", "Encodes text in a named character set. opts.errors: replace (default, writes ?) or strict."),
			"base64Encode":    Fn([]string{"string|bytes value"}, "string", "Standard Base64 encode (string or bytes input)."),
			"base64Decode":    Fn([]string{"string text"}, "string", "Standard Base64 decode to a string. For binary, use bytes.fromBase64."),
			"base32Encode":    Fn([]string{"string|bytes value"}, "string", "Base32 encode (RFC 4648, string or bytes input)."),
			"base32Decode":    Fn([]string{"string text"}, "bytes", "Base32 decode (padded or unpadded)."),
			"base58Encode":    Fn([]string{"string|bytes value"}, "string", "Base58 encode (Bitcoin/IPFS alphabet; string or bytes input)."),
			"base58Decode":    Fn([]string{"string text"}, "bytes", "Base58 decode."),
			"base64UrlEncode": Fn([]string{"string|bytes value"}, "string", "Unpadded URL-safe Base64 encode of string or bytes input (RFC 4648 section 5; matches JWT/JOSE)."),
			"base64UrlDecode": Fn([]string{"string text"}, "string", "URL-safe Base64 decode to a string; accepts padded or unpadded input. For binary, use bytes.fromBase64Url."),
			"urlEncode":       Fn([]string{"string text"}, "string", "URL-encodes a string."),
			"urlDecode":       Fn([]string{"string text"}, "string", "URL-decodes a string."),
			"htmlEscape":      Fn([]string{"string text"}, "string", "Escapes HTML entities so user text is safe to render."),
			"htmlUnescape":    Fn([]string{"string text"}, "string", "Unescapes HTML entities."),
			"sanitizeHtml":    Fn([]string{"string html"}, "string", "Sanitizes untrusted HTML against a safe allow-list (keeps common formatting tags, strips scripts/styles/event handlers)."),
		}}
	}),
	"errors": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"new":           Fn([]string{"string class", "string message = \"\""}, "Error", "Constructs a new error value."),
			"message":       Fn([]string{"Error err"}, "string", "Returns the error message."),
			"class":         Fn([]string{"Error err"}, "string", "Returns the error class name."),
			"is":            Fn([]string{"Error err", "string class"}, "bool", "Reports whether err's class matches (including ancestors)."),
			"wrap":          Fn([]string{"Error err", "string message"}, "Error", "Wraps an error with additional context."),
			"stackTrace":    Fn([]string{"Error err"}, "errors.StackTrace", "Returns the error's stack trace as an errors.StackTrace value."),
			"frames":        Fn([]string{"Error err"}, "list<dict<string, any>>", "Returns the error's stack frames as a list of dicts with function, line, module and file."),
			"hasStackTrace": Fn([]string{"Error err"}, "bool", "Reports whether the error carries a stack trace."),
		}, Classes: map[string]string{
			"StackTrace": "Structured stack trace of a caught error, from errors.stackTrace or Error.stackTrace().",
			"Frame":      "One stack frame of an errors.StackTrace.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"StackTrace": {
				"frames":   Fn([]string{}, "list<errors.Frame>", "Structured frame values, innermost first."),
				"length":   Fn([]string{}, "int", "Number of frames."),
				"first":    Fn([]string{}, "?errors.Frame", "Innermost frame, or null when empty."),
				"toList":   Fn([]string{}, "list<dict<string, any>>", "Frames as dicts with function, line, module and file."),
				"toString": Fn([]string{}, "string", "Original formatted stack text."),
			},
			"Frame": {
				"function": Fn([]string{}, "string", "Function name, or <top level>."),
				"line":     Fn([]string{}, "int", "Source line when available, otherwise 0."),
				"module":   Fn([]string{}, "?string", "Declaring module of the frame's code, or null when unknown."),
				"file":     Fn([]string{}, "?string", "Source file of the frame's code, or null when unknown."),
				"toDict":   Fn([]string{}, "dict<string, any>", "The frame as {function, line, module, file}."),
				"toString": Fn([]string{}, "string", "Human-readable single frame."),
			},
		}}
	}),
	"freeze": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"shallow":  Fn([]string{"any value"}, "any", "Shallow-freezes a value (top-level fields become read-only)."),
			"deep":     Fn([]string{"any value"}, "any", "Deep-freezes a value (transitively read-only)."),
			"isFrozen": Fn([]string{"any value"}, "bool", "Reports whether a value is frozen."),
		}}
	}),
	"clone": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"deep": Fn([]string{"any value"}, "any", "Returns a deep copy of any value (containers, objects and enum payloads cloned recursively; method values bound to the copied receiver; resource handles passed through). Runs each copied object's __clone hook, children first."),
		}}
	}),
	"dataframe": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"fromDict":    Fn([]string{"dict<string, list<any>> columns"}, "dataframe.DataFrame", "Builds a frame from column-name to value-list; dtypes inferred per column, nulls masked (1.19.0)."),
			"fromRecords": Fn([]string{"list<dict<string, any>> records"}, "dataframe.DataFrame", "Builds a frame from row dicts; columns are the key union with nulls for absences (1.19.0)."),
			"fromCsv":     Fn([]string{"string text", "dict<string, any> opts = {}"}, "dataframe.DataFrame", "Parses CSV text with a header row; column types inferred, opts.types overrides per column (1.19.0)."),
			"fromJson":    Fn([]string{"string text"}, "dataframe.DataFrame", "Parses a JSON array of records into a frame (1.19.0); a record that repeats a key is an error."),
			"col":         Fn([]string{"string name"}, "dataframe.Expr", "A column reference expression for filter/withColumn composition (1.19.0)."),
			"lit":         Fn([]string{"any value"}, "dataframe.Expr", "A literal expression operand (1.19.0)."),
			"concat":      Fn([]string{"list<dataframe.DataFrame> frames"}, "dataframe.DataFrame", "Concatenates frames sharing the same columns (1.19.0)."),
			"readCsv":     Fn([]string{"string path", "dict<string, any> opts = {}"}, "dataframe.DataFrame", "Reads a CSV file; column types inferred, opts.types overrides per column (1.19.0)."),
			"writeCsv":    Fn([]string{"dataframe.DataFrame frame", "string path"}, "void", "Writes the frame as CSV with a header row; nulls become empty cells (1.19.0)."),
			"fromQuery":   Fn([]string{"ConnectionHandle|Connection conn", "string sql", "...any params"}, "dataframe.DataFrame", "Runs a query on a db connection and loads the rows as a frame (1.19.0)."),
			"toTable":     Fn([]string{"dataframe.DataFrame frame", "ConnectionHandle|Connection conn", "string table"}, "int", "Bulk-inserts the frame into a table (created if missing); returns the row count (1.19.0)."),
		}, Classes: map[string]string{"DataFrame": "Columnar table; nameable as dataframe.DataFrame.", "Series": "One named column; nameable as dataframe.Series.", "Expr": "Column expression for select/filter/withColumn; nameable as dataframe.Expr.", "GroupBy": "Grouped frame awaiting an aggregation; nameable as dataframe.GroupBy."}}
	}),
	"ndarray": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"array":    Fn([]string{"list values"}, "ndarray.NDArray", "Builds an N-dimensional array from a (possibly nested) numeric list; float literals give float64, all-int input gives int64 (1.19.0)."),
			"zeros":    Fn([]string{"list<int> shape"}, "ndarray.NDArray", "A float64 array of the given shape filled with zeros (1.19.0)."),
			"ones":     Fn([]string{"list<int> shape"}, "ndarray.NDArray", "A float64 array of the given shape filled with ones (1.19.0)."),
			"full":     Fn([]string{"list<int> shape", "number value"}, "ndarray.NDArray", "An array of the given shape filled with value; dtype follows the fill value (1.19.0)."),
			"eye":      Fn([]string{"int n"}, "ndarray.NDArray", "The n x n float64 identity matrix (1.19.0)."),
			"arange":   Fn([]string{"int start", "int stop", "int step = 1"}, "ndarray.NDArray", "An int64 range [start, stop) with the given step (1.19.0)."),
			"linspace": Fn([]string{"float start", "float stop", "int count"}, "ndarray.NDArray", "count evenly spaced float64 values from start to stop inclusive (1.19.0)."),
			"random":   Fn([]string{"list<int> shape", "dict<string, any> opts = {}"}, "ndarray.NDArray", "Uniform [0, 1) float64 samples; opts.seed makes the sequence reproducible (same generator family as the random module; not crypto) (1.19.0)."),
			"randn":    Fn([]string{"list<int> shape", "dict<string, any> opts = {}"}, "ndarray.NDArray", "Standard normal float64 samples; opts.seed makes the sequence reproducible (1.19.0)."),
			"solve":    Fn([]string{"ndarray.NDArray a", "ndarray.NDArray b"}, "ndarray.NDArray", "Solves a x = b by Gaussian elimination with partial pivoting; throws on a singular matrix (1.19.0)."),
			"inv":      Fn([]string{"ndarray.NDArray a"}, "ndarray.NDArray", "The inverse of a square matrix; throws on a singular matrix (1.19.0)."),
			"det":      Fn([]string{"ndarray.NDArray a"}, "float", "The determinant of a square matrix (1.19.0)."),
		}, Classes: map[string]string{"NDArray": "N-dimensional numeric array; nameable as ndarray.NDArray."}}
	}),
	"markdown": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":      Fn([]string{"string source"}, "list<dict<string, any>>", "Parses GFM Markdown into block-node dicts."),
			"renderHtml": Fn([]string{"string source", "dict<string, any> opts = {}"}, "string", "Renders GFM Markdown to HTML. Raw HTML is escaped and javascript:/vbscript:/file:/data: links are dropped unless opts.unsafe is true. List/blockquote nesting beyond opts.maxNesting (default 100) raises ValueError."),
			"stripText":  Fn([]string{"string source"}, "string", "Extracts plain text, stripping all markup."),
		}}
	}),
	"html": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse": Fn([]string{"string source"}, "html.Node", "Parses an HTML document and returns the root node. For bytes the character set comes from a byte order mark, opts.contentType, a meta declaration, or a guess.").Or("bytes source", "dict<string, any> opts = {}"),
		}, Classes: map[string]string{"Node": "Parsed HTML node; nameable as html.Node."}, ClassMethods: map[string]map[string]FunctionDoc{
			"Node": {
				"select":          Fn([]string{"string selector"}, "list<html.Node>", "Every matching descendant element, in document order."),
				"selectFirst":     Fn([]string{"string selector"}, "?html.Node", "The first matching descendant element, or null."),
				"matches":         Fn([]string{"string selector"}, "bool", "Whether this element itself matches the selector."),
				"closest":         Fn([]string{"string selector"}, "?html.Node", "This element or its nearest ancestor that matches, or null."),
				"text":            Fn([]string{}, "string", "All the text inside this node."),
				"attr":            Fn([]string{"string name"}, "?string", "One attribute's value, or null."),
				"attrs":           Fn([]string{}, "dict<string, string>", "Every attribute."),
				"tag":             Fn([]string{}, "string", "The element's tag name."),
				"kind":            Fn([]string{}, "string", "document, element, text, comment or doctype."),
				"data":            Fn([]string{}, "string", "The text of a text or comment node, and an empty string for the others."),
				"html":            Fn([]string{}, "string", "The markup inside this node."),
				"outerHtml":       Fn([]string{}, "string", "The markup of this node, itself included."),
				"children":        Fn([]string{}, "list<html.Node>", "Child elements."),
				"childNodes":      Fn([]string{}, "list<html.Node>", "Children of every kind, text and comments included."),
				"parent":          Fn([]string{}, "?html.Node", "The parent node, or null at the root."),
				"nextSibling":     Fn([]string{}, "?html.Node", "The next element beside this node, or null."),
				"previousSibling": Fn([]string{}, "?html.Node", "The previous element beside this node, or null."),
				"nextNode":        Fn([]string{}, "?html.Node", "The next node of any kind beside this one, or null."),
				"previousNode":    Fn([]string{}, "?html.Node", "The previous node of any kind beside this one, or null."),
				"charset":         Fn([]string{}, "?string", "The character set a document parsed from bytes was read in, or null when it was parsed from a string."),
			},
		}}
	}),
	"maps": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"DictInterface": "Dict-like contract: implement __index(key) + keys() (and optional __setIndex) to inherit contains/get/values/length/isEmpty and the `in` operator.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"DictInterface": {
				"__index":    Fn([]string{"any key"}, "any", "Required: value for key (backs obj[key])."),
				"keys":       Fn([]string{}, "list<any>", "Required: the key set."),
				"contains":   Fn([]string{"any key"}, "bool", "Whether key is present (default)."),
				"get":        Fn([]string{"any key", "any fallback"}, "any", "Value for key, or fallback (default)."),
				"values":     Fn([]string{}, "list<any>", "Values for every key (default)."),
				"length":     Fn([]string{}, "int", "Number of keys (default)."),
				"isEmpty":    Fn([]string{}, "bool", "Whether there are no keys (default)."),
				"__contains": Fn([]string{"any key"}, "bool", "Backs `key in obj` (default)."),
			},
		}}
	}),
	"stats": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"normal":                       Fn([]string{"float mu", "float sigma"}, "stats.Distribution", "Normal (Gaussian) distribution N(mu, sigma)."),
			"uniform":                      Fn([]string{"float a", "float b"}, "stats.Distribution", "Continuous uniform distribution on [a, b]."),
			"exponential":                  Fn([]string{"float rate"}, "stats.Distribution", "Exponential distribution with the given rate."),
			"lognormal":                    Fn([]string{"float mu", "float sigma"}, "stats.Distribution", "Log-normal distribution."),
			"weibull":                      Fn([]string{"float shape", "float scale"}, "stats.Distribution", "Weibull distribution."),
			"gamma":                        Fn([]string{"float shape", "float scale"}, "stats.Distribution", "Gamma distribution."),
			"chiSquared":                   Fn([]string{"float df"}, "stats.Distribution", "Chi-squared distribution with df degrees of freedom."),
			"beta":                         Fn([]string{"float alpha", "float beta"}, "stats.Distribution", "Beta distribution on [0, 1]."),
			"studentT":                     Fn([]string{"float df"}, "stats.Distribution", "Student's t distribution."),
			"f":                            Fn([]string{"float d1", "float d2"}, "stats.Distribution", "F distribution with (d1, d2) degrees of freedom."),
			"binomial":                     Fn([]string{"int n", "float p"}, "stats.Distribution", "Binomial distribution (n trials, success probability p)."),
			"poisson":                      Fn([]string{"float lambda"}, "stats.Distribution", "Poisson distribution with rate lambda."),
			"tTestOneSample":               Fn([]string{"list<float> sample", "float mu", "dict<string, any> opts = {}"}, "dict<string, float>", "One-sample t-test."),
			"tTestIndependent":             Fn([]string{"list<float> a", "list<float> b", "dict<string, any> opts = {}"}, "dict<string, float>", "Two-sample t-test (pooled; Welch with equalVar=false)."),
			"tTestPaired":                  Fn([]string{"list<float> a", "list<float> b", "dict<string, any> opts = {}"}, "dict<string, float>", "Paired t-test."),
			"chiSquareTest":                Fn([]string{"list<float> observed", "list<float> expected = []", "dict<string, any> opts = {}"}, "dict<string, float>", "Chi-squared goodness-of-fit test."),
			"chiSquareIndependence":        Fn([]string{"list<list<float>> table"}, "dict<string, float|list<list<float>>>", "Chi-squared test of independence on a contingency table."),
			"mannWhitneyU":                 Fn([]string{"list<float> a", "list<float> b", "dict<string, any> opts = {}"}, "dict<string, float>", "Mann-Whitney U test (normal approximation)."),
			"ksTest":                       Fn([]string{"list<float> a", "list<float> b"}, "dict<string, float>", "Two-sample Kolmogorov-Smirnov test."),
			"confidenceIntervalMean":       Fn([]string{"list<float> sample", "float level = 0.95"}, "dict<string, float>", "t-based confidence interval for a mean."),
			"confidenceIntervalProportion": Fn([]string{"int successes", "int n", "float level = 0.95"}, "dict<string, float>", "Wald confidence interval for a proportion."),
			"confidenceIntervalDiffMeans":  Fn([]string{"list<float> a", "list<float> b", "float level = 0.95", "dict<string, any> opts = {}"}, "dict<string, float>", "Confidence interval for a difference of means."),
			"linregress":                   Fn([]string{"list<float> x", "list<float> y"}, "dict<string, float>", "Simple linear regression (slope, intercept, r, r2, pvalue, stderr)."),
			"polyfit":                      Fn([]string{"list<float> x", "list<float> y", "int degree"}, "list<float>", "Least-squares polynomial fit; returns coefficients highest degree first."),
			"polyval":                      Fn([]string{"list<float> coeffs", "float x"}, "float", "Evaluate a polynomial (coefficients highest degree first) at x."),
			"skewness":                     Fn([]string{"list<float> xs"}, "float", "Population skewness."),
			"variance":                     Fn([]string{"list<number> xs", "dict<string, any> opts = {}"}, "float", "Sample variance (n-1); {population: true} for the population variance."),
			"stdev":                        Fn([]string{"list<number> xs", "dict<string, any> opts = {}"}, "float", "Sample standard deviation; {population: true} for the population form."),
			"geometricMean":                Fn([]string{"list<number> xs"}, "float", "Geometric mean of positive values."),
			"harmonicMean":                 Fn([]string{"list<number> xs"}, "float", "Harmonic mean of positive values."),
			"weightedMean":                 Fn([]string{"list<number> xs", "list<number> weights"}, "float", "Mean weighted by non-negative weights."),
			"range":                        Fn([]string{"list<number>|set<number> xs"}, "float", "Max minus min."),
			"iqr":                          Fn([]string{"list<number> xs"}, "float", "Interquartile range Q3 - Q1 (R type-7)."),
			"mad":                          Fn([]string{"list<number> xs"}, "float", "Median absolute deviation (unscaled)."),
			"zscores":                      Fn([]string{"list<number> xs"}, "list<float>", "Standard scores using the sample standard deviation."),
			"describe":                     Fn([]string{"list<number> xs"}, "dict<string, int|float>", "Summary: count, mean, stdev, min, q1, median, q3, max."),
			"kurtosis":                     Fn([]string{"list<float> xs"}, "float", "Population excess kurtosis (normal is 0)."),
			"covariance":                   Fn([]string{"list<float> xs", "list<float> ys"}, "float", "Sample covariance of two equal-length samples."),
			"corrcoef":                     Fn([]string{"list<float> xs", "list<float> ys"}, "float", "Pearson correlation coefficient."),
		}, Classes: map[string]string{"Distribution": "A probability distribution object."}, ClassMethods: map[string]map[string]FunctionDoc{
			"Distribution": {
				"pdf":      Fn([]string{"float x"}, "float", "Probability density (or mass) at x."),
				"cdf":      Fn([]string{"float x"}, "float", "Cumulative distribution function at x."),
				"ppf":      Fn([]string{"float p"}, "float", "Inverse CDF (quantile) for p in [0, 1]."),
				"mean":     Fn([]string{}, "float", "Distribution mean."),
				"variance": Fn([]string{}, "float", "Distribution variance."),
				"std":      Fn([]string{}, "float", "Standard deviation."),
				"sample":   Fn([]string{"int n", "dict<string, any> opts = {}"}, "ndarray.NDArray", "Draw n variates as a 1-D ndarray."),
			},
		}}
	}),
	"physics": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"c":                Fn([]string{}, "float", "Speed of light in m/s."),
			"G":                Fn([]string{}, "float", "Newtonian constant of gravitation in m^3 kg^-1 s^-2."),
			"planck":           Fn([]string{}, "float", "Planck constant in J s."),
			"hbar":             Fn([]string{}, "float", "Reduced Planck constant in J s."),
			"avogadro":         Fn([]string{}, "float", "Avogadro constant in mol^-1."),
			"boltzmann":        Fn([]string{}, "float", "Boltzmann constant in J K^-1."),
			"gasConstant":      Fn([]string{}, "float", "Molar gas constant in J mol^-1 K^-1."),
			"elementaryCharge": Fn([]string{}, "float", "Elementary charge in C."),
			"electronMass":     Fn([]string{}, "float", "Electron rest mass in kg."),
			"protonMass":       Fn([]string{}, "float", "Proton rest mass in kg."),
			"stefanBoltzmann":  Fn([]string{}, "float", "Stefan-Boltzmann constant in W m^-2 K^-4."),
			"gravity":          Fn([]string{}, "float", "Standard gravity in m/s^2."),
			"convert":          Fn([]string{"float value", "string fromUnit", "string toUnit"}, "float", "Convert a value between units of the same dimension."),
		}}
	}),
	"complex": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"of":        Fn([]string{"float re", "float im"}, "complex.Complex", "Creates a complex number from real and imaginary parts."),
			"fromPolar": Fn([]string{"float r", "float theta"}, "complex.Complex", "Creates a complex number from polar form (r, theta in radians)."),
		}, Classes: map[string]string{"Complex": "A complex number backed by complex128."}, ClassMethods: map[string]map[string]FunctionDoc{
			"Complex": {
				"re":     Fn([]string{}, "float", "Real part."),
				"im":     Fn([]string{}, "float", "Imaginary part."),
				"abs":    Fn([]string{}, "float", "Modulus (absolute value)."),
				"arg":    Fn([]string{}, "float", "Argument (phase angle in radians)."),
				"conj":   Fn([]string{}, "complex.Complex", "Complex conjugate."),
				"neg":    Fn([]string{}, "complex.Complex", "Negation."),
				"exp":    Fn([]string{}, "complex.Complex", "Exponential e^z."),
				"sqrt":   Fn([]string{}, "complex.Complex", "Principal square root."),
				"add":    Fn([]string{"complex.Complex|float other"}, "complex.Complex", "Addition."),
				"sub":    Fn([]string{"complex.Complex|float other"}, "complex.Complex", "Subtraction."),
				"mul":    Fn([]string{"complex.Complex|float other"}, "complex.Complex", "Multiplication."),
				"div":    Fn([]string{"complex.Complex|float other"}, "complex.Complex", "Division."),
				"pow":    Fn([]string{"complex.Complex|float other"}, "complex.Complex", "Exponentiation."),
				"equals": Fn([]string{"complex.Complex|float other"}, "bool", "Equality comparison."),
			},
		}}
	}),
	"geo": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"haversineDistance": Fn([]string{"float lat1", "float lon1", "float lat2", "float lon2", "string unit = \"km\""}, "float", "Great-circle distance (km default)."),
			"bearing":           Fn([]string{"float lat1", "float lon1", "float lat2", "float lon2"}, "float", "Initial bearing in degrees [0, 360)."),
			"midpoint":          Fn([]string{"float lat1", "float lon1", "float lat2", "float lon2"}, "dict<string, float>", "Geographic midpoint as {lat, lon}."),
			"destination":       Fn([]string{"float lat", "float lon", "float bearing", "float distance", "string unit = \"km\""}, "dict<string, float>", "Destination point given start, bearing, and distance."),
		}}
	}),
	"random": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"seed":     Fn([]string{"int seed"}, "void", "Seeds the deterministic PRNG (not for cryptography)."),
			"next":     Fn([]string{}, "int", "Returns the next pseudo-random non-negative 63-bit int.").Or("random.Generator rng"),
			"intRange": Fn([]string{"int min", "int max"}, "int", "Returns a pseudo-random int in [min, max); max must exceed min.").Or("random.Generator rng", "int min", "int max"),
			"float":    Fn([]string{}, "float", "Returns a pseudo-random float in [0, 1).").Or("random.Generator rng"),
			"bool":     Fn([]string{}, "bool", "Returns a pseudo-random bool.").Or("random.Generator rng"),
			"choice":   Fn([]string{"list<any> items"}, "any", "Returns a random element.").Or("random.Generator rng", "list<any> items"),
			"shuffle":  Fn([]string{"list<any> items"}, "list<any>", "Returns a shuffled copy.").Or("random.Generator rng", "list<any> items"),
		}, Classes: map[string]string{"Generator": "Stateful PRNG handle."}}
	}),
	"deque": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"Deque": "Double-ended queue with amortised O(1) push / pop at both ends (1.6.0). Ring-buffer-backed with capacity doubling.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Deque": {
				"pushFront": Fn([]string{"T value"}, "void", "Inserts at the front. Amortised O(1)."),
				"pushBack":  Fn([]string{"T value"}, "void", "Inserts at the back. Amortised O(1)."),
				"popFront":  Fn([]string{}, "T", "Removes and returns the front element. Throws ValueError on empty. O(1)."),
				"popBack":   Fn([]string{}, "T", "Removes and returns the back element. Throws ValueError on empty. O(1)."),
				"peekFront": Fn([]string{}, "T", "Returns the front element without removing it. Throws ValueError on empty. O(1)."),
				"peekBack":  Fn([]string{}, "T", "Returns the back element without removing it. Throws ValueError on empty. O(1)."),
				"get":       Fn([]string{"int i"}, "T", "Returns the element at logical position i (0 = front; negative = from back). Throws ValueError on out-of-range. O(1)."),
				"length":    Fn([]string{}, "int", "Number of elements currently in the deque."),
				"isEmpty":   Fn([]string{}, "bool", "True when the deque holds no elements."),
				"clear":     Fn([]string{}, "void", "Discards every element. O(cap)."),
				"toList":    Fn([]string{}, "list<T>", "Returns a list snapshot in front-to-back order. O(n)."),
			},
		}}
	}),
	"seq": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"stream": Fn([]string{"any source"}, "Stream<any>", "Wraps any iterable (list, set, range, generator) in a lazy fluent Stream (1.9.0)."),
		}, Classes: map[string]string{
			"Stream": "A lazy, single-use fluent pipeline over any iterable. Intermediate ops build a generator chain; a terminal op pulls values through once, materialising no intermediate lists (1.9.0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Stream": {
				"map":       Fn([]string{"func fn"}, "Stream<any>", "Transforms each element through fn (lazy)."),
				"filter":    Fn([]string{"func fn"}, "Stream<any>", "Keeps elements for which fn is true (lazy)."),
				"flatMap":   Fn([]string{"func fn"}, "Stream<any>", "Maps each element to an iterable and flattens (lazy)."),
				"take":      Fn([]string{"int n"}, "Stream<any>", "Yields at most the first n elements (lazy)."),
				"drop":      Fn([]string{"int n"}, "Stream<any>", "Skips the first n elements (lazy)."),
				"takeWhile": Fn([]string{"func fn"}, "Stream<any>", "Yields until fn first returns false (lazy)."),
				"dropWhile": Fn([]string{"func fn"}, "Stream<any>", "Skips the leading run where fn is true, then yields the rest (lazy)."),
				"distinct":  Fn([]string{}, "Stream<any>", "Yields only the first occurrence of each element (lazy)."),
				"peek":      Fn([]string{"func fn"}, "Stream<any>", "Runs fn on each element as it passes, unchanged (lazy)."),
				"sorted":    Fn([]string{"?callable compare = null"}, "Stream<any>", "Buffers and yields in sorted order; callback is a less-than predicate or three-way comparator."),
				"sortedBy":  Fn([]string{"func keySelector", "bool descending = false"}, "Stream<any>", "Buffers and yields sorted by a key."),
				"toList":    Fn([]string{}, "list<any>", "Collects the remaining elements into a list (terminal)."),
				"toSet":     Fn([]string{}, "set<any>", "Collects the remaining elements into a set (terminal)."),
				"forEach":   Fn([]string{"func fn"}, "void", "Runs fn for each remaining element (terminal)."),
				"count":     Fn([]string{}, "int", "Number of remaining elements (terminal)."),
				"reduce":    Fn([]string{"any initial", "func fn"}, "any", "Folds with fn(acc, element) from initial (terminal)."),
				"first":     Fn([]string{}, "any", "First element, or null if empty (terminal)."),
				"firstOr":   Fn([]string{"any fallback"}, "any", "First element, or fallback if empty (terminal)."),
				"find":      Fn([]string{"func fn"}, "any", "First element matching fn, or null (terminal)."),
				"any":       Fn([]string{"func fn"}, "bool", "True if any element matches fn (terminal)."),
				"all":       Fn([]string{"func fn"}, "bool", "True if every element matches fn (terminal)."),
				"none":      Fn([]string{"func fn"}, "bool", "True if no element matches fn (terminal)."),
				"sum":       Fn([]string{}, "any", "Sum of the elements, 0 if empty (terminal)."),
				"min":       Fn([]string{"?callable compare = null"}, "any", "Smallest element, or null if empty (terminal)."),
				"max":       Fn([]string{"?callable compare = null"}, "any", "Largest element, or null if empty (terminal)."),
				"join":      Fn([]string{"string separator"}, "string", "Joins the elements into a string (terminal)."),
			},
		}}
	}),
	"hnsw": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"new":    Fn([]string{"string metric", "int m", "int efSearch"}, "HnswIndex", "Creates an in-memory HNSW index handle (metric cosine/dot/euclidean; m and efSearch tune the graph) (1.10.0)."),
			"add":    Fn([]string{"HnswIndex handle", "string id", "list<number>|bytes vector"}, "void", "Adds or replaces a vector (a number list or float32 blob) by id."),
			"get":    Fn([]string{"HnswIndex handle", "string id"}, "?list<float>", "Returns the stored vector for id, or null."),
			"delete": Fn([]string{"HnswIndex handle", "string id"}, "bool", "Removes id; true if it existed."),
			"count":  Fn([]string{"HnswIndex handle"}, "int", "Number of indexed vectors."),
			"clear":  Fn([]string{"HnswIndex handle"}, "void", "Removes all vectors."),
			"search": Fn([]string{"HnswIndex handle", "list<number>|bytes query", "int k"}, "list<dict<string, string|float|list<float>>>", "Approximate top-k as {id, score, vector}, ranked by descending similarity."),
		}, Classes: map[string]string{"HnswIndex": "Approximate nearest-neighbour index; nameable as hnsw.HnswIndex."}}
	}),
	"vecmath": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"score":          Fn([]string{"string metric", "list<number>|bytes a", "list<number>|bytes b"}, "float", "Similarity score (higher = closer) for metric cosine/dot/euclidean over two vectors (list or float32 blob) (1.9.0)."),
			"topK":           Fn([]string{"list<any> vectors", "list<number>|bytes query", "int k", "string metric"}, "list<dict<string, int|float>>", "Top-k most similar vectors as {index, score}, ranked descending; vectors are lists or float32 blobs (1.9.0)."),
			"normalize":      Fn([]string{"list<any>|bytes vector"}, "list<float>|list<list<float>>", "L2-normalized copy of a vector, or of each vector when given a list of vectors (1.24.0)."),
			"semanticSearch": Fn([]string{"list<any> queries", "list<any> corpus", "int k", "string metric = \"cosine\""}, "list<list<dict<string, int|float>>>", "For each query vector, the top-k corpus matches as {index, score} (1.24.0)."),
		}}
	}),
	"transformers": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"tokenize": Fn([]string{"string tokenizerJson", "list<string> texts", "dict<string, any> opts = {}"}, "dict<string, list<list<int>>>", "WordPiece-tokenizes texts with a HuggingFace tokenizer.json; returns {input_ids, attention_mask, token_type_ids} as padded int lists. opts: maxLength, addSpecialTokens, padding (1.24.0)."),
			"pool":     Fn([]string{"ndarray.NDArray hidden", "ndarray.NDArray attentionMask", "dict<string, any> opts = {}"}, "ndarray.NDArray", "Pools a [batch, seq, dim] hidden state + [batch, seq] mask into [batch, dim] sentence embeddings. opts: pooling (mean/cls/max), normalize (default true) (1.24.0)."),
		}}
	}),
	"onnx": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"session": Fn([]string{"string modelPath", "dict<string, any> opts = {}"}, "Session", "Loads an ONNX model for local inference (experimental; requires --allow-onnx). opts: libPath, intraOpThreads (1.24.0)."),
		}, Classes: map[string]string{
			"Session": "A loaded ONNX model for local inference (1.24.0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Session": {
				"run":         Fn([]string{"dict<string, any> inputs"}, "dict<string, ndarray.NDArray>", "Runs the model; inputs maps tensor name to an int64 ndarray, returns name to a float64 ndarray."),
				"inputNames":  Fn([]string{}, "list<string>", "The model's input tensor names."),
				"outputNames": Fn([]string{}, "list<string>", "The model's output tensor names."),
				"close":       Fn([]string{}, "void", "Releases the session and ONNX Runtime resources."),
			},
		}}
	}),
	"browser": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"launch":        Fn([]string{"dict<string, any> opts = {}"}, "Browser", "Launches a headless Chrome for automation (experimental; requires --allow-browser). opts: executable, headless, args, timeoutMs (1.25.0), viewport {width, height, deviceScaleFactor, mobile} (1.38.0)."),
			"compareImages": Fn([]string{"string|bytes a", "string|bytes b", "dict<string, any> opts = {}"}, "dict<string, any>", "Compares two PNG/JPEG/WebP images (paths or bytes) pixel by pixel; returns {diffPixels, ratio, width, height, sameSize}. opts: threshold (0 to 1, default 0.1), diffPath (1.38.0)."),
		}, Classes: map[string]string{
			"Browser": "A launched headless browser (1.25.0).",
			"Context": "An isolated browser context with its own cookies and storage (1.38.0).",
			"Page":    "A browser page/tab (1.25.0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Browser": {
				"newPage":    Fn([]string{}, "Page", "Opens a new page/tab."),
				"newContext": Fn([]string{"dict<string, any> opts = {}"}, "Context", "Creates an isolated context. opts: viewport, userAgent, locale, timezone (1.38.0)."),
				"pages":      Fn([]string{}, "list<Page>", "All open pages/tabs."),
				"version":    Fn([]string{}, "string", "The browser product version string."),
				"close":      Fn([]string{}, "void", "Closes the browser and terminates the process."),
			},
			"Context": {
				"newPage":      Fn([]string{}, "Page", "Opens a page in this context (1.38.0)."),
				"pages":        Fn([]string{}, "list<Page>", "This context's open pages (1.38.0)."),
				"cookies":      Fn([]string{}, "list<dict<string, any>>", "This context's cookies (1.38.0)."),
				"setCookie":    Fn([]string{"dict<string, any> cookie"}, "void", "Sets a cookie in this context (1.38.0)."),
				"clearCookies": Fn([]string{}, "void", "Clears this context's cookies (1.38.0)."),
				"close":        Fn([]string{}, "void", "Closes the context and its pages (1.38.0)."),
			},
			"Page": {
				"goto":              Fn([]string{"string url", "dict<string, any> opts = {}"}, "?dict<string, any>", "Navigates to url and returns the document's {url, status, headers} after redirects, or null when nothing was requested. opts: waitUntil (load, domcontentloaded, networkidle), timeoutMs."),
				"reload":            Fn([]string{"dict<string, any> opts = {}"}, "void", "Reloads the page. opts: waitUntil, timeoutMs."),
				"goBack":            Fn([]string{"dict<string, any> opts = {}"}, "bool", "Goes back in history; false when there is no earlier entry (1.38.0)."),
				"goForward":         Fn([]string{"dict<string, any> opts = {}"}, "bool", "Goes forward in history; false when there is no later entry (1.38.0)."),
				"waitForNavigation": Fn([]string{"dict<string, any> opts = {}"}, "void", "Waits for the next navigation not already waited for. opts: waitUntil, timeoutMs (1.38.0)."),
				"setContent":        Fn([]string{"string html"}, "void", "Replaces the document with html (1.38.0)."),
				"addInitScript":     Fn([]string{"string script"}, "void", "Runs script before any page script on every later navigation (1.38.0)."),
				"bringToFront":      Fn([]string{}, "void", "Activates the page's tab (1.38.0)."),
				"evaluate":          Fn([]string{"string jsExpression"}, "any", "Runs JavaScript in the page and returns the JSON-serializable result."),
				"waitFor":           Fn([]string{"string selector", "int|dict<string, any> timeoutOrOpts = 30000"}, "void", "Waits for a selector; opts: state (attached, detached, visible, hidden), timeoutMs. Raises TimeoutError."),
				"waitForFunction":   Fn([]string{"string jsExpression", "dict<string, any> opts = {}"}, "any", "Waits until the expression is truthy and returns its value. opts: timeoutMs, pollMs (1.38.0)."),
				"waitForRequest":    Fn([]string{"string urlPattern", "dict<string, any> opts = {}"}, "dict<string, any>", "Waits for a matching request (1.38.0)."),
				"waitForResponse":   Fn([]string{"string urlPattern", "dict<string, any> opts = {}"}, "dict<string, any>", "Waits for a matching response to finish; includes status, headers and body (1.38.0)."),
				"requests":          Fn([]string{}, "list<dict<string, any>>", "The page's network requests, oldest first (1.38.0)."),
				"consoleMessages":   Fn([]string{}, "list<dict<string, any>>", "Console calls: type, text, url, line, column (1.38.0)."),
				"pageErrors":        Fn([]string{}, "list<dict<string, any>>", "Uncaught exceptions: message, url, line, column (1.38.0)."),
				"clearConsole":      Fn([]string{}, "void", "Forgets recorded console messages and page errors (1.38.0)."),
				"onDialog":          Fn([]string{"string action", "string promptText = \"\""}, "void", "Answers later dialogs: accept or dismiss (the default) (1.38.0)."),
				"dialogs":           Fn([]string{}, "list<dict<string, any>>", "Dialogs the page opened: type, message, defaultPrompt, accepted (1.38.0)."),
				"setDownloadPath":   Fn([]string{"string dir"}, "void", "Saves downloads into dir (1.38.0)."),
				"waitForDownload":   Fn([]string{"dict<string, any> opts = {}"}, "dict<string, string>", "Waits for a download to finish: path, suggestedName, url (1.38.0)."),
				"click":             Fn([]string{"string selector", "dict<string, any> opts = {}"}, "void", "Clicks the element with real mouse events. opts: button, clickCount, position {x, y}."),
				"dblclick":          Fn([]string{"string selector"}, "void", "Double-clicks the element (1.38.0)."),
				"hover":             Fn([]string{"string selector"}, "void", "Moves the mouse over the element (1.38.0)."),
				"focus":             Fn([]string{"string selector"}, "void", "Focuses the element (1.38.0)."),
				"check":             Fn([]string{"string selector"}, "void", "Checks a checkbox or radio by clicking it (1.38.0)."),
				"uncheck":           Fn([]string{"string selector"}, "void", "Unchecks a checkbox by clicking it (1.38.0)."),
				"type":              Fn([]string{"string selector", "string text"}, "void", "Focuses the element and types text."),
				"fill":              Fn([]string{"string selector", "string value"}, "void", "Sets a form field's value and fires input/change."),
				"select":            Fn([]string{"string selector", "string value"}, "void", "Selects a dropdown option by value."),
				"setInputFiles":     Fn([]string{"string selector", "string|list<string> paths"}, "void", "Sets a file input's files (a path or list of paths) (1.38.0)."),
				"press":             Fn([]string{"string key"}, "void", "Presses a key or combination, e.g. \"Enter\", \"Shift+Tab\", \"Control+A\"."),
				"keyDown":           Fn([]string{"string key"}, "void", "Presses and holds a key (1.38.0)."),
				"keyUp":             Fn([]string{"string key"}, "void", "Releases a held key (1.38.0)."),
				"mouseMove":         Fn([]string{"float x", "float y", "dict<string, any> opts = {}"}, "void", "Moves the mouse to viewport coordinates. opts: steps (1.38.0)."),
				"mouseDown":         Fn([]string{"dict<string, any> opts = {}"}, "void", "Presses a mouse button at the pointer. opts: button, clickCount (1.38.0)."),
				"mouseUp":           Fn([]string{"dict<string, any> opts = {}"}, "void", "Releases a mouse button at the pointer. opts: button, clickCount (1.38.0)."),
				"mouseClick":        Fn([]string{"float x", "float y", "dict<string, any> opts = {}"}, "void", "Clicks at viewport coordinates. opts: button, clickCount (1.38.0)."),
				"drag":              Fn([]string{"float fromX", "float fromY", "float toX", "float toY", "dict<string, any> opts = {}"}, "void", "Drags with the left button. opts: steps (1.38.0)."),
				"wheel":             Fn([]string{"float deltaX", "float deltaY"}, "void", "Scrolls with the mouse wheel at the pointer (1.38.0)."),
				"text":              Fn([]string{"string selector"}, "?string", "The element's textContent, or null."),
				"texts":             Fn([]string{"string selector"}, "list<string>", "The textContent of every match (1.38.0)."),
				"attribute":         Fn([]string{"string selector", "string name"}, "?string", "An element attribute value, or null."),
				"innerHTML":         Fn([]string{"string selector"}, "?string", "The element's innerHTML, or null (1.38.0)."),
				"inputValue":        Fn([]string{"string selector"}, "string", "A form field's current value (1.38.0)."),
				"count":             Fn([]string{"string selector"}, "int", "How many elements match (1.38.0)."),
				"isVisible":         Fn([]string{"string selector"}, "bool", "Whether the element exists and is visible (1.38.0)."),
				"isEnabled":         Fn([]string{"string selector"}, "bool", "Whether the element is not disabled (1.38.0)."),
				"boundingBox":       Fn([]string{"string selector"}, "?dict<string, int|decimal>", "The element's viewport box {x, y, width, height}, or null (1.38.0)."),
				"content":           Fn([]string{}, "string", "The page's full HTML."),
				"title":             Fn([]string{}, "string", "The document title."),
				"url":               Fn([]string{}, "string", "The current URL."),
				"setViewport":       Fn([]string{"int width", "int height", "dict<string, any> opts = {}"}, "void", "Sets the viewport. opts: deviceScaleFactor, mobile (1.38.0)."),
				"setUserAgent":      Fn([]string{"string userAgent"}, "void", "Overrides the user agent (1.38.0)."),
				"emulateMedia":      Fn([]string{"dict<string, any> opts"}, "void", "Emulates media: media (screen, print), colorScheme, reducedMotion (1.38.0)."),
				"setTimezone":       Fn([]string{"string timezoneId"}, "void", "Overrides the time zone, e.g. \"Europe/Paris\" (1.38.0)."),
				"setLocale":         Fn([]string{"string locale"}, "void", "Overrides the locale, e.g. \"de-DE\" (1.38.0)."),
				"setOffline":        Fn([]string{"bool offline"}, "void", "Takes the page offline or back online (1.38.0)."),
				"setExtraHeaders":   Fn([]string{"dict<string, string> headers"}, "void", "Sends these headers with every request (1.38.0)."),
				"emulateFocus":      Fn([]string{"bool enabled"}, "void", "Makes the page behave as focused even when it is not (1.38.0)."),
				"screenshot":        Fn([]string{"string path", "dict<string, any> opts = {}"}, "void", "Writes a screenshot. opts: selector, clip, fullPage, format (png, jpeg, webp), quality, omitBackground."),
				"screenshotBytes":   Fn([]string{"dict<string, any> opts = {}"}, "bytes", "Takes a screenshot and returns the image bytes (1.38.0)."),
				"matchScreenshot":   Fn([]string{"string baselinePath", "dict<string, any> opts = {}"}, "dict<string, any>", "Compares a screenshot with a baseline PNG, creating it when missing. opts: maxDiffRatio, threshold, update, diffPath, actualPath and the screenshot area options (1.38.0)."),
				"pdf":               Fn([]string{"string path", "dict<string, any> opts = {}"}, "void", "Writes the page as a PDF. opts: landscape, printBackground, scale, paperWidth, paperHeight, margins, pageRanges, preferCSSPageSize."),
				"startScreencast":   Fn([]string{"string dir", "dict<string, any> opts = {}"}, "void", "Writes numbered frames into dir. opts: format (jpeg, png), quality, everyNthFrame (1.38.0)."),
				"stopScreencast":    Fn([]string{}, "int", "Stops the screencast and returns the frame count (1.38.0)."),
				"cookies":           Fn([]string{}, "list<dict<string, any>>", "The page's cookies."),
				"setCookie":         Fn([]string{"dict<string, any> cookie"}, "void", "Sets a cookie (name, value, and url or domain)."),
				"clearCookies":      Fn([]string{}, "void", "Clears all browser cookies."),
				"route":             Fn([]string{"string urlPattern", "func handler"}, "void", "Intercepts matching requests; handler(request) returns null to continue, {abort:true} to block, or {status,headers,body} to fulfill a mock response."),
				"close":             Fn([]string{}, "void", "Closes the page."),
			},
		}}
	}),
	"vectorstore": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"score": Fn([]string{"string metric", "list<any> a", "list<any> b"}, "float", "Similarity score (higher = closer) for metric cosine/dot/euclidean (1.9.0)."),
		}, Classes: map[string]string{
			"VectorStore":       "Interface for an id-keyed vector store with nearest-neighbour search (1.9.0).",
			"VectorRecord":      "A stored item: id, vector (list<any>), and metadata dict (1.9.0).",
			"SearchHit":         "A search result: the record plus its similarity score (1.9.0).",
			"MemoryVectorStore": "Brute-force in-memory vector store, mutex-guarded. Metric cosine (default) / dot / euclidean (1.9.0).",
			"SqliteVectorStore": "Persistent vector store backed by a db Connection; float32-blob vectors, auto-created table, upsert by id (1.9.0).",
			"PgVectorStore":     "Postgres + pgvector store: typed vector(D) column, metric-matched HNSW index, jsonb metadata, index-using ANN queries with server-side filter pushdown (1.10.0).",
			"HnswVectorStore":   "In-process approximate-nearest-neighbour store backed by a native HNSW index; sublinear search, no external service. Tune recall with m / efSearch (1.10.0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"MemoryVectorStore": {
				"add":          Fn([]string{"string id", "list<any> vector", "dict<string, any> metadata"}, "void", "Adds or replaces a vector by id."),
				"addAll":       Fn([]string{"list<VectorRecord> records"}, "void", "Adds or replaces many records."),
				"get":          Fn([]string{"string id"}, "?VectorRecord", "Record for id, or null."),
				"delete":       Fn([]string{"string id"}, "bool", "Removes id; true if it existed."),
				"search":       Fn([]string{"list<any> query", "int k"}, "list<SearchHit>", "Top k most similar records."),
				"searchWhere":  Fn([]string{"list<any> query", "int k", "func filter"}, "list<SearchHit>", "Top k among records passing the callable filter."),
				"searchFilter": Fn([]string{"list<any> query", "int k", "dict<string, any> criteria"}, "list<SearchHit>", "Top k among records matching the dict criteria ({field: value} eq; {field: {gte: x}} for gt/gte/lt/lte/ne/in) (1.10.0)."),
				"count":        Fn([]string{}, "int", "Number of stored records."),
				"clear":        Fn([]string{}, "void", "Removes all records."),
			},
			"SqliteVectorStore": {
				"add":          Fn([]string{"string id", "list<any> vector", "dict<string, any> metadata"}, "void", "Upserts a vector by id."),
				"addAll":       Fn([]string{"list<VectorRecord> records"}, "void", "Upserts many records."),
				"get":          Fn([]string{"string id"}, "?VectorRecord", "Record for id, or null."),
				"delete":       Fn([]string{"string id"}, "bool", "Removes id; true if a row was deleted."),
				"search":       Fn([]string{"list<any> query", "int k"}, "list<SearchHit>", "Top k most similar records."),
				"searchWhere":  Fn([]string{"list<any> query", "int k", "func filter"}, "list<SearchHit>", "Top k among records passing the callable filter."),
				"searchFilter": Fn([]string{"list<any> query", "int k", "dict<string, any> criteria"}, "list<SearchHit>", "Top k among records matching the dict criteria (1.10.0)."),
				"count":        Fn([]string{}, "int", "Number of stored records."),
				"clear":        Fn([]string{}, "void", "Removes all records."),
			},
			"PgVectorStore": {
				"add":          Fn([]string{"string id", "list<any> vector", "dict<string, any> metadata"}, "void", "Upserts a vector by id (ON CONFLICT)."),
				"addAll":       Fn([]string{"list<VectorRecord> records"}, "void", "Upserts many records."),
				"get":          Fn([]string{"string id"}, "?VectorRecord", "Record for id, or null."),
				"delete":       Fn([]string{"string id"}, "bool", "Removes id; true if a row was deleted."),
				"search":       Fn([]string{"list<any> query", "int k"}, "list<SearchHit>", "Top k via the HNSW index."),
				"searchWhere":  Fn([]string{"list<any> query", "int k", "func filter"}, "list<SearchHit>", "Top k filtered client-side (prefer searchFilter for pushdown)."),
				"searchFilter": Fn([]string{"list<any> query", "int k", "dict<string, any> criteria"}, "list<SearchHit>", "Top k with the dict criteria pushed down to SQL as jsonb predicates (1.10.0)."),
				"count":        Fn([]string{}, "int", "Number of stored records."),
				"clear":        Fn([]string{}, "void", "Removes all records."),
			},
			"HnswVectorStore": {
				"add":          Fn([]string{"string id", "list<any> vector", "dict<string, any> metadata"}, "void", "Upserts a vector by id."),
				"addAll":       Fn([]string{"list<VectorRecord> records"}, "void", "Upserts many records."),
				"get":          Fn([]string{"string id"}, "?VectorRecord", "Record for id, or null."),
				"delete":       Fn([]string{"string id"}, "bool", "Removes id; true if it existed."),
				"search":       Fn([]string{"list<any> query", "int k"}, "list<SearchHit>", "Approximate top k via the HNSW index."),
				"searchWhere":  Fn([]string{"list<any> query", "int k", "func filter"}, "list<SearchHit>", "Over-fetches then keeps the first k passing the callable filter."),
				"searchFilter": Fn([]string{"list<any> query", "int k", "dict<string, any> criteria"}, "list<SearchHit>", "Over-fetches then keeps the first k matching the dict criteria (1.10.0)."),
				"count":        Fn([]string{}, "int", "Number of stored records."),
				"clear":        Fn([]string{}, "void", "Removes all records."),
			},
		}}
	}),
	"rag": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"chunk":    Fn([]string{"string text", "dict<string, any> opts"}, "list<string>", "Splits text into overlapping chunks. opts: by words/chars/paragraphs, size, overlap (1.9.0)."),
			"index":    Fn([]string{"VectorStore store", "Embedder embedder", "string docId", "string text", "dict<string, any> metadata", "dict<string, any> opts"}, "int", "Chunks, embeds, and stores a document; returns the chunk count (1.9.0)."),
			"retrieve": Fn([]string{"VectorStore store", "Embedder embedder", "string query", "int k"}, "list<SearchHit>", "Embeds the query and returns the k most similar chunks (1.9.0)."),
			"context":  Fn([]string{"list<SearchHit> hits", "dict<string, any> opts"}, "string", "Assembles hits into a prompt block. opts: withSources, separator (1.9.0)."),
		}, Classes: map[string]string{
			"Embedder":      "Interface turning text into an embedding vector (1.9.0).",
			"LlmEmbedder":   "Embedder backed by an llm client; opts carries the embedding model (1.9.0).",
			"LocalEmbedder": "Embedder backed by a local ONNX sentence-transformer model directory; offline, requires --allow-onnx (1.24.0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"LlmEmbedder": {
				"embed": Fn([]string{"string text"}, "list<any>", "Returns the embedding vector for text via the wrapped llm client."),
			},
			"LocalEmbedder": {
				"embed": Fn([]string{"string text"}, "list<any>", "Returns the embedding vector for text from the local ONNX model."),
				"close": Fn([]string{}, "void", "Releases the underlying ONNX session."),
			},
		}}
	}),
	"async.sync": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"mutexNew":            Fn([]string{}, "AsyncMutex", "Low-level handle API: returns a new mutex handle. The `async.sync.Mutex` class wraps it."),
			"mutexLock":           Fn([]string{"AsyncMutex h"}, "void", "Acquires the mutex; a blocked task wait raises CancelledError on cancellation."),
			"mutexUnlock":         Fn([]string{"AsyncMutex h"}, "void", "Releases the mutex handle."),
			"mutexTryLock":        Fn([]string{"AsyncMutex h"}, "bool", "Acquires the mutex handle without blocking; returns false on contention."),
			"rwmutexNew":          Fn([]string{}, "AsyncRWMutex", "Low-level handle API: returns a new reader/writer lock handle. The `async.sync.RWMutex` class wraps it."),
			"rwmutexLock":         Fn([]string{"AsyncRWMutex h"}, "void", "Acquires the write lock; a blocked task wait raises CancelledError on cancellation."),
			"rwmutexUnlock":       Fn([]string{"AsyncRWMutex h"}, "void", "Releases the write lock."),
			"rwmutexTryLock":      Fn([]string{"AsyncRWMutex h"}, "bool", "Acquires the write lock without blocking; returns false on contention."),
			"rwmutexRLock":        Fn([]string{"AsyncRWMutex h"}, "void", "Acquires a shared read lock; a blocked task wait raises CancelledError on cancellation."),
			"rwmutexRUnlock":      Fn([]string{"AsyncRWMutex h"}, "void", "Releases a shared read lock."),
			"rwmutexTryRLock":     Fn([]string{"AsyncRWMutex h"}, "bool", "Acquires a shared read lock without blocking; returns false on contention."),
			"semaphoreNew":        Fn([]string{"int permits"}, "AsyncSemaphore", "Low-level handle API: returns a new semaphore handle with `permits` permits. The `async.sync.Semaphore` class wraps it."),
			"semaphoreAcquire":    Fn([]string{"AsyncSemaphore h"}, "void", "Takes a permit, blocking until one is free; a cancelled task stops waiting."),
			"semaphoreRelease":    Fn([]string{"AsyncSemaphore h"}, "void", "Returns a permit."),
			"semaphoreTryAcquire": Fn([]string{"AsyncSemaphore h"}, "bool", "Takes a permit without blocking; returns false when none is free."),
			"waitgroupNew":        Fn([]string{}, "AsyncWaitGroup", "Low-level handle API: returns a new wait-group handle. The `async.sync.WaitGroup` class wraps it."),
			"waitgroupAdd":        Fn([]string{"AsyncWaitGroup h", "int delta"}, "void", "Adds `delta` to the wait-group counter."),
			"waitgroupDone":       Fn([]string{"AsyncWaitGroup h"}, "void", "Decrements the wait-group counter by one."),
			"waitgroupWait":       Fn([]string{"AsyncWaitGroup h"}, "void", "Waits until the counter reaches zero; task cancellation raises CancelledError without changing the counter."),
		}, Classes: map[string]string{
			"Mutex":     "Mutual-exclusion lock. Use with `with` for scoped locking.",
			"RWMutex":   "Reader/writer lock allowing many readers or one writer.",
			"Semaphore": "Counting semaphore limiting concurrent access to N permits.",
			"WaitGroup": "Waits for a set of concurrent tasks to finish.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Mutex": {
				"lock":    Fn([]string{}, "void", "Acquires the lock."),
				"tryLock": Fn([]string{}, "bool", "Acquires the lock without blocking; returns false on contention."),
				"unlock":  Fn([]string{}, "void", "Releases the lock."),
			},
			"RWMutex": {
				"lock":     Fn([]string{}, "void", "Acquires the write lock."),
				"rLock":    Fn([]string{}, "void", "Acquires a shared read lock."),
				"rUnlock":  Fn([]string{}, "void", "Releases a shared read lock."),
				"tryLock":  Fn([]string{}, "bool", "Acquires the lock without blocking; returns false on contention."),
				"tryRLock": Fn([]string{}, "bool", "Acquires a shared read lock without blocking; returns false on contention."),
				"unlock":   Fn([]string{}, "void", "Releases the lock."),
			},
			"Semaphore": {
				"acquire":    Fn([]string{}, "void", "Blocks until a permit is available, then takes it."),
				"release":    Fn([]string{}, "void", "Returns a permit."),
				"tryAcquire": Fn([]string{}, "bool", "Takes a permit without blocking; returns false when none free."),
			},
			"WaitGroup": {
				"add":  Fn([]string{"int delta"}, "void", "Increments the counter by `delta` (typically before a task starts)."),
				"done": Fn([]string{}, "void", "Decrements the counter by one (typically when a task finishes)."),
				"wait": Fn([]string{}, "void", "Blocks until the counter reaches zero."),
			},
		}}
	}),
	"async.channel": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"make":     Fn([]string{"int buffer"}, "AsyncChannel", "Low-level handle API: returns a new channel handle with `buffer` slots. The `async.channel.Channel<T>` class wraps it."),
			"send":     Fn([]string{"AsyncChannel h", "any value"}, "void", "Sends a value on the channel handle, blocking while the buffer is full; raises CancelledError in a cancelled task."),
			"recv":     Fn([]string{"AsyncChannel h"}, "any", "Receives the next value, blocking until one arrives; null once the channel is closed and empty; raises CancelledError in a cancelled task."),
			"tryRecv":  Fn([]string{"AsyncChannel h"}, "any", "Receives without blocking; returns null when nothing is ready."),
			"trySend":  Fn([]string{"AsyncChannel h", "any value"}, "bool", "Sends without blocking; returns false when the buffer is full."),
			"close":    Fn([]string{"AsyncChannel h"}, "void", "Closes the channel handle; receivers drain buffered values, then get null."),
			"isClosed": Fn([]string{"AsyncChannel h"}, "bool", "True when the channel handle has been closed."),
		}, Classes: map[string]string{
			"Channel": "Typed CSP channel for passing values between tasks.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Channel": {
				"close":    Fn([]string{}, "void", "Closes the channel; receivers drain buffered values, then get null."),
				"isClosed": Fn([]string{}, "bool", "True when the channel has been closed."),
				"recv":     Fn([]string{}, "?T", "Receives the next value, blocking until one is available; null once the channel is closed and empty; raises CancelledError in a cancelled task."),
				"send":     Fn([]string{"T value"}, "void", "Sends a value, blocking when the buffer is full; raises CancelledError in a cancelled task."),
				"tryRecv":  Fn([]string{}, "?T", "Receives without blocking; returns null when empty."),
				"trySend":  Fn([]string{"T value"}, "bool", "Sends without blocking; returns false when full."),
			},
		}}
	}),
	"async.atomic": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"intNew":             Fn([]string{"int initial"}, "AsyncAtomicInt", "Low-level handle API: returns a new atomic integer handle. The `async.atomic.AtomicInt` class wraps it."),
			"intLoad":            Fn([]string{"AsyncAtomicInt h"}, "int", "Returns the atomic integer's current value."),
			"intStore":           Fn([]string{"AsyncAtomicInt h", "int value"}, "void", "Replaces the atomic integer's value."),
			"intAdd":             Fn([]string{"AsyncAtomicInt h", "int delta"}, "int", "Adds `delta` atomically and returns the new value."),
			"intCompareAndSwap":  Fn([]string{"AsyncAtomicInt h", "int old", "int new"}, "bool", "Sets the value to `new` only if it equals `old`; returns whether it swapped."),
			"boolNew":            Fn([]string{"bool initial"}, "AsyncAtomicBool", "Low-level handle API: returns a new atomic boolean handle. The `async.atomic.AtomicBool` class wraps it."),
			"boolLoad":           Fn([]string{"AsyncAtomicBool h"}, "bool", "Returns the atomic boolean's current value."),
			"boolStore":          Fn([]string{"AsyncAtomicBool h", "bool value"}, "void", "Replaces the atomic boolean's value."),
			"boolCompareAndSwap": Fn([]string{"AsyncAtomicBool h", "bool old", "bool new"}, "bool", "Sets the value to `new` only if it equals `old`; returns whether it swapped."),
		}, Classes: map[string]string{
			"AtomicBool": "Atomically updated boolean.",
			"AtomicInt":  "Atomically updated integer.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"AtomicBool": {
				"compareAndSwap": Fn([]string{"bool old", "bool next"}, "bool", "Atomically swaps the value when it equals old; returns whether it swapped."),
				"load":           Fn([]string{}, "bool", "Returns the current value."),
				"store":          Fn([]string{"bool value"}, "void", "Replaces the current value."),
			},
			"AtomicInt": {
				"add":            Fn([]string{"int delta"}, "int", "Adds the delta and returns the new value."),
				"compareAndSwap": Fn([]string{"int old", "int next"}, "bool", "Atomically swaps the value when it equals old; returns whether it swapped."),
				"load":           Fn([]string{}, "int", "Returns the current value."),
				"store":          Fn([]string{"int value"}, "void", "Replaces the current value."),
			},
		}}
	}),
	"store": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"_cacheNew":     Fn([]string{"int capacity"}, "MemoryCache", "Internal shared backing for MemoryCacheStore."),
			"_cacheGet":     Fn([]string{"MemoryCache handle", "string key"}, "?string", "Internal cache payload lookup."),
			"_cacheSet":     Fn([]string{"MemoryCache handle", "string key", "string payload", "int expiresAt"}, "void", "Internal cache payload publication; expiresAt is a time.monotonic() deadline in milliseconds."),
			"_cacheDelete":  Fn([]string{"MemoryCache handle", "string key"}, "bool", "Internal cache payload deletion."),
			"new":           Fn([]string{}, "any", "Internal: returns a new thread-safe store handle for the store.* functions. Prefer the `store.Store` class wrapper (1.8.0)."),
			"get":           Fn([]string{"Store h", "any key"}, "any", "Internal."),
			"set":           Fn([]string{"Store h", "any key", "any value"}, "void", "Internal."),
			"has":           Fn([]string{"Store h", "any key"}, "bool", "Internal."),
			"delete":        Fn([]string{"Store h", "any key"}, "bool", "Internal."),
			"clear":         Fn([]string{"Store h"}, "void", "Internal."),
			"len":           Fn([]string{"Store h"}, "int", "Internal."),
			"keys":          Fn([]string{"Store h"}, "list<any>", "Internal."),
			"values":        Fn([]string{"Store h"}, "list<any>", "Internal."),
			"incr":          Fn([]string{"Store h", "any key", "int delta"}, "int", "Internal."),
			"getOrSet":      Fn([]string{"Store h", "any key", "any value"}, "any", "Internal."),
			"compareAndSet": Fn([]string{"Store h", "any key", "any expected", "any next"}, "bool", "Internal."),
		}, Classes: map[string]string{
			"Store": "Thread-safe in-memory key/value store.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Store": {
				"clear":         Fn([]string{}, "void", "Removes all entries."),
				"compareAndSet": Fn([]string{"any key", "any expected", "any next"}, "bool", "Atomically sets the value when it equals expected; returns whether it set."),
				"delete":        Fn([]string{"any key"}, "bool", "Removes the entry for the key."),
				"get":           Fn([]string{"any key"}, "any", "Returns the stored value for the key, or null when absent."),
				"getOrSet":      Fn([]string{"any key", "any value"}, "any", "Returns the existing value or stores and returns the default."),
				"has":           Fn([]string{"any key"}, "bool", "Reports whether the key is present."),
				"incr":          Fn([]string{"any key", "int delta = 1"}, "int", "Atomically adds the delta to the integer at the key and returns the result."),
				"keys":          Fn([]string{}, "list<any>", "Returns all keys."),
				"len":           Fn([]string{}, "int", "Returns the number of entries."),
				"set":           Fn([]string{"any key", "any value"}, "void", "Stores a value under the key."),
				"update":        Fn([]string{"any key", "callable fn"}, "any", "Atomically updates the value at the key via the function and returns the result."),
				"values":        Fn([]string{}, "list<any>", "Returns all values."),
			},
		}}
	}),
	"jobs": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"migrateLegacy": Fn([]string{"db.Connection conn", "dict<string, any> opts = {}"}, "MigrationReport", "Validates or explicitly migrates a stopped legacy queue, preserving its source table."),
			"migrationCli":  Fn([]string{"db.Connection conn", "dict<string, any> opts", "list<string> args"}, "int", "Runs a dry-run or explicit --apply --stopped maintenance migration."),
			"cli":           Fn([]string{"Worker worker", "?Scheduler scheduler", "list<string> args"}, "int", "Runs workers or queue operator commands using explicit application configuration."),
		}, Classes: map[string]string{
			"Queue": "Durable SQL job queue, isolated by namespace.", "Job": "Execution context with cooperative cancellation.",
			"MigrationReport": "Legacy migration counts and validation errors.", "JobSnapshot": "Persisted job state and payload.", "QueueStats": "Queue state counts and ready age.",
			"Worker": "Bounded worker with renewable, fenced claims.", "WorkerHandle": "Owned background worker or scheduler task.",
			"WorkerResult": "Execution counts and drain status.", "Scheduler": "Durable UTC schedule-to-job publisher.",
			"JobError": "Job infrastructure error.", "ConflictError": "Dedupe or schedule definition conflict.", "TimeoutError": "Cooperative execution cancellation.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Queue": {
				"attempts":  Fn([]string{"string id", "dict<string, any> opts = {}"}, "list<dict<string, any>>", "Lists bounded attempt history after afterSequence, scoped to this namespace."),
				"register":  Fn([]string{"string name", "callable handler", "dict<string, any> opts = {}"}, "void", "Registers a named job handler before workers start."),
				"enqueue":   Fn([]string{"string name", "dict<string, any> payload", "dict<string, any> opts = {}"}, "string", "Publishes a JSON job, optionally delayed or deduplicated."),
				"enqueueIn": Fn([]string{"db.Transaction tx", "string name", "dict<string, any> payload", "dict<string, any> opts = {}"}, "string", "Publishes inside the queue connection's caller-owned transaction."),
				"get":       Fn([]string{"string id"}, "?JobSnapshot", "Reads a job in this namespace."),
				"stats":     Fn([]string{}, "QueueStats", "Returns state counts and oldest ready age."),
				"failed":    Fn([]string{"dict<string, any> opts = {}"}, "list<JobSnapshot>", "Lists failed jobs with bounded ID-based pagination."),
				"retry":     Fn([]string{"string id"}, "bool", "Starts a new retry cycle, retaining history and rejecting active dedupe conflicts."),
				"cancel":    Fn([]string{"string id"}, "bool", "Cancels a waiting job or asks a running one to stop; false when it is unknown or finished (1.58.0)."),
				"cancelIn":  Fn([]string{"db.Transaction tx", "string id"}, "bool", "Cancels inside the queue connection's caller-owned transaction (1.58.0)."),
				"purge":     Fn([]string{"string id"}, "bool", "Deletes a terminal job; active jobs are preserved."),
				"prune":     Fn([]string{"dict<string, any> opts"}, "int", "Prunes a bounded batch of terminal jobs and attempts before beforeMs."),
			},
			"Job": {
				"isCancellationRequested": Fn([]string{}, "bool", "Reports cancellation by Queue.cancel, timeout, shutdown or a lost lease."),
				"throwIfCancelled":        Fn([]string{}, "void", "Throws TimeoutError when cancellation is requested."),
			},
			"Worker": {
				"start": Fn([]string{}, "WorkerHandle", "Starts an owned background worker."),
				"run":   Fn([]string{}, "WorkerResult", "Runs until finite completion or cooperative stop, joining owned tasks."),
			},
			"WorkerHandle": {
				"status":      Fn([]string{}, "dict<string, any>", "Returns concurrency-safe worker health and approximate lifecycle counters."),
				"requestStop": Fn([]string{}, "void", "Stops admission without joining the caller's own task."),
				"wait":        Fn([]string{"int timeoutMs"}, "WorkerResult", "Waits within a monotonic deadline and reports incomplete drain."),
			},
			"Scheduler": {
				"occurrences": Fn([]string{"string id", "dict<string, any> opts = {}"}, "list<dict<string, any>>", "Lists occurrence dispositions and half-open skipped ranges after afterMs with bounded pagination."),
				"inspect":     Fn([]string{"dict<string, any> opts = {}"}, "list<dict<string, any>>", "Lists schedule revisions, cursors and lag with bounded pagination."),
				"add":         Fn([]string{"string id", "string expression", "string jobName", "dict<string, any> payload", "dict<string, any> opts = {}"}, "void", "Registers a stable UTC schedule, rejecting conflicting definitions."),
				"update":      Fn([]string{"string id", "string expression", "string jobName", "dict<string, any> payload", "dict<string, any> opts"}, "void", "Explicitly replaces the expected schedule revision."),
				"disable":     Fn([]string{"string id"}, "bool", "Disables a persisted schedule without deleting history."),
				"revision":    Fn([]string{"string id"}, "?string", "Returns the stored schedule revision, or null when absent."),
				"tick":        Fn([]string{}, "int", "Atomically publishes due occurrences and advances cursors."),
				"start":       Fn([]string{}, "WorkerHandle", "Starts an independently managed schedule publisher."),
			},
		}}
	}),
	"semver": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"compare":   Fn([]string{"string a", "string b"}, "int", "Compares two versions: -1 when a is older than b, 0 when equal, 1 when newer. Accepts a leading v and missing parts (\"1.54\" is 1.54.0); a pre-release sorts before its release. Raises ValueError on an invalid version (1.54.0)."),
			"satisfies": Fn([]string{"string version", "string range"}, "bool", "Reports whether version meets every condition in range, separated by spaces, such as \">=1.50 <2.0\". Operators: = != < <= > >=. Raises ValueError on an invalid version or range (1.54.0)."),
			"isValid":   Fn([]string{"string version"}, "bool", "Reports whether version can be compared (1.54.0)."),
		}}
	}),
	"cron": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":     Fn([]string{"string spec"}, "dict<string, any>", "Parses a standard 5-field cron spec (minute hour day-of-month month day-of-week) or a `@hourly / @daily / @weekly / @monthly / @yearly / @annually / @midnight` shortcut. Returns {spec, special, minute, hour, dayOfMonth, month, dayOfWeek}; each field is a sorted list of valid integers. Throws on malformed input. `@reboot` is intentionally rejected (1.6.0)."),
			"isValid":   Fn([]string{"string spec"}, "bool", "Cheap parse check; returns false instead of throwing on malformed input (1.6.0)."),
			"nextAfter": Fn([]string{"string spec", "int unixSeconds", "dict<string, any> opts = {}"}, "int", "Returns the next UTC firing time; opts.dayMatch selects or (default) or and for restricted day fields."),
			"nextN":     Fn([]string{"string spec", "int unixSeconds", "int count", "dict<string, any> opts = {}"}, "list<int>", "Returns the next count UTC firing times; opts.dayMatch selects or (default) or and."),
		}}
	}),
	"unicode": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"normalize":    Fn([]string{"string s", "string form"}, "string", "Returns s normalised under the given Unicode normalisation form. form is one of \"NFC\", \"NFD\", \"NFKC\", \"NFKD\". Throws on unknown form. Backed by golang.org/x/text/unicode/norm (1.6.0)."),
			"isNormalized": Fn([]string{"string s", "string form"}, "bool", "Reports whether s is already in the given normalisation form without allocating a normalised copy. Cheap (1.6.0)."),
		}}
	}),
	"msgpack": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"encode":    Fn([]string{"any value"}, "bytes", "Serialises a Geblang value to MessagePack bytes. Decimal round-trips as a MessagePack string for portability; bytes round-trip as bin. Throws on unsupported types or int values outside int64 range (1.6.0)."),
			"decode":    Fn([]string{"bytes data"}, "any", "Parses MessagePack bytes into a Geblang value. Throws on malformed input or trailing bytes. Returns null / bool / int / float / string / bytes / list / dict (1.6.0)."),
			"tryDecode": Fn([]string{"bytes data"}, "?any", "Like decode but returns null instead of throwing on malformed input or trailing bytes (1.6.0)."),
			"validate":  Fn([]string{"bytes data"}, "bool", "Reports whether bytes parse as a single complete MessagePack value (no exceptions, no trailing bytes) (1.6.0)."),
		}}
	}),
	"lrucache": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"LruCache": "LRU (least-recently-used) cache with O(1) get / put / evict and optional TTL (1.6.0). Constructor: `LruCache<K, V>(capacity, ttlSeconds = 0)`. capacity must be >= 1; ttlSeconds = 0 disables expiry. get() returns null on miss.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"LruCache": {
				"get":      Fn([]string{"K key"}, "?V", "Returns the value for key and bumps it to most-recent. Returns null on miss or on a hit whose TTL has lapsed."),
				"put":      Fn([]string{"K key", "V value"}, "void", "Stores value under key. Updates and bumps if already present; evicts the least-recently-used entry if at capacity."),
				"delete":   Fn([]string{"K key"}, "bool", "Removes the entry. Returns true if a removal happened, false if the key was absent."),
				"has":      Fn([]string{"K key"}, "bool", "Reports whether key has a non-expired entry. Does NOT bump LRU order. Drops expired entries lazily."),
				"length":   Fn([]string{}, "int", "Number of entries currently held."),
				"capacity": Fn([]string{}, "int", "Configured maximum entry count."),
				"isEmpty":  Fn([]string{}, "bool", "True when the cache holds no entries."),
				"clear":    Fn([]string{}, "void", "Discards every entry. Stats counters are preserved."),
				"keys":     Fn([]string{}, "list<K>", "Returns keys in MRU-to-LRU order; does not affect access ordering. O(n)."),
				"values":   Fn([]string{}, "list<V>", "Returns values in MRU-to-LRU order; does not affect access ordering. O(n)."),
				"stats":    Fn([]string{}, "dict<string, int>", "Returns lifetime counters: {hits, misses, evictions, expirations}."),
			},
		}}
	}),
	"priorityq": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"PriorityQueue": "Binary min-heap-backed priority queue (1.6.0). Without a comparator, elements are ordered by Geblang's `<` operator (works for int, float, decimal, string). Pass a `func(T, T): int` comparator (< 0 / 0 / > 0) for custom types or reverse order.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"PriorityQueue": {
				"push":    Fn([]string{"T value"}, "void", "Inserts value. O(log n)."),
				"pop":     Fn([]string{}, "T", "Removes and returns the smallest-by-order element. Throws ValueError on empty. O(log n)."),
				"peek":    Fn([]string{}, "T", "Returns the smallest element without removing it. Throws ValueError on empty. O(1)."),
				"length":  Fn([]string{}, "int", "Number of elements currently in the queue."),
				"isEmpty": Fn([]string{}, "bool", "True when the queue holds no elements."),
				"pushPop": Fn([]string{"T value"}, "T", "Single-pass push-then-pop. Cheaper than separate push + pop. O(log n)."),
				"drain":   Fn([]string{}, "list<T>", "Pops every element in priority order and returns them as a sorted list, leaving the queue empty."),
				"clear":   Fn([]string{}, "void", "Discards all elements without yielding them. O(1)."),
			},
		}}
	}),
	"secureRandom": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"openSession":      Fn([]string{"dict<string, any> opts = {}"}, "secureRandom.SecureRandomSession", "Opens a provably-fair session with a fresh 32-byte seed. opts may set clientSeed (defaults to empty)."),
			"fromSeed":         Fn([]string{"string seedHex", "string clientSeed = \"\""}, "secureRandom.SecureRandomSession", "Opens a session with a caller-supplied 64-char hex seed (useful for tests/replay)."),
			"commitment":       Fn([]string{"secureRandom.SecureRandomSession s"}, "string", "Returns the SHA-256 commitment of the server seed (publish before drawing)."),
			"reveal":           Fn([]string{"secureRandom.SecureRandomSession s"}, "string", "Reveals the server seed and closes the session against further draws."),
			"auditLog":         Fn([]string{"secureRandom.SecureRandomSession s"}, "list<dict<string, any>>", "Returns the per-draw audit records {nonce, method, args, output}."),
			"auditLogJson":     Fn([]string{"secureRandom.SecureRandomSession s"}, "string", "Serialises the audit log as a JSON envelope with the commitment, clientSeed, draws and, once revealed, serverSeed."),
			"bytes":            Fn([]string{"secureRandom.SecureRandomSession s", "int n"}, "bytes", "Draws n provably-fair pseudo-random bytes."),
			"uintRange":        Fn([]string{"secureRandom.SecureRandomSession s", "int lo", "int hi"}, "int", "Returns an unbiased uniform int in [lo, hi)."),
			"randomBytes":      Fn([]string{"int n"}, "bytes", "Returns n cryptographically random bytes; pass a session first to draw them provably fair.").Or("secureRandom.SecureRandomSession s", "int n"),
			"randomInt":        Fn([]string{"int min", "int max"}, "int", "Returns a cryptographically random int in [min, max]; pass a session first to draw it provably fair.").Or("secureRandom.SecureRandomSession s", "int min", "int max"),
			"randomInts":       Fn([]string{"secureRandom.SecureRandomSession s", "int count", "int min", "int max"}, "list<int>", "Draws count unbiased ints in [min, max] as one audited draw (one nonce and one log entry), for a round that needs many values."),
			"float":            Fn([]string{"secureRandom.SecureRandomSession s"}, "float", "Returns a uniform float in [0, 1)."),
			"bool":             Fn([]string{}, "bool", "Returns an OS-backed fair coin flip; pass a session for an audited draw.").Or("secureRandom.SecureRandomSession s"),
			"choice":           Fn([]string{"list<any> items"}, "any", "Returns one element uniformly using OS randomness; pass a session for an audited draw.").Or("secureRandom.SecureRandomSession s", "list<any> items"),
			"shuffle":          Fn([]string{"secureRandom.SecureRandomSession s", "list<any> items"}, "list<any>", "Returns a Fisher-Yates shuffled copy."),
			"weightedChoice":   Fn([]string{"secureRandom.SecureRandomSession s", "list<any> items", "list<float> weights"}, "any", "Returns one element of items with probability proportional to weights."),
			"verifyCommitment": Fn([]string{"string commit", "string seedHex"}, "bool", "True if sha256(seed) == commit (revealed seed matches the published commitment)."),
			"replay":           Fn([]string{"string seedHex", "string clientSeed", "int nonce", "string method", "list<any> args"}, "any", "Reproduces a single draw outside the session; same inputs always yield the same output."),
		}, Classes: map[string]string{
			"SecureRandomSession": "Opaque handle for a provably-fair RNG session. Keep the commitment public, draw values, then reveal the seed so any party can audit and replay (1.6.0).",
		}}
	}),
	"file": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"open": Fn([]string{"string path", "string mode = \"r\""}, "File", "Opens a file and returns a File object (modes r, w, a, r+, w+, a+, x, x+)."),
		}, Classes: map[string]string{
			"File": "Object wrapper over an io file handle. Methods: read / readBytes / readAll / readLine / readLines / lines / write / writeln / writeBytes / seek / tell / truncate / atEnd / flush / sync / lock / tryLock / unlock / close / isClosed. Implements __enter / __exit (so `with` auto-closes) and __iter (line iteration).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"File": {
				"read":       Fn([]string{"int n"}, "string", "Reads up to n bytes; empty string at EOF."),
				"readBytes":  Fn([]string{"int n"}, "bytes", "Reads up to n bytes as a bytes value."),
				"readAll":    Fn([]string{}, "string", "Reads all remaining content."),
				"readLine":   Fn([]string{}, "?string", "Reads one line (newline stripped); null at EOF."),
				"readLines":  Fn([]string{}, "list<string>", "Reads all remaining lines."),
				"lines":      Fn([]string{}, "generator<string>", "Lazy generator yielding each line until EOF."),
				"write":      Fn([]string{"string text"}, "int", "Writes text; returns bytes written."),
				"writeln":    Fn([]string{"string text"}, "int", "Writes text and a newline; returns bytes written."),
				"writeBytes": Fn([]string{"bytes data"}, "int", "Writes bytes; returns bytes written."),
				"seek":       Fn([]string{"int offset", "string whence = \"start\""}, "int", "Repositions the handle; returns the new offset."),
				"tell":       Fn([]string{}, "int", "Current byte offset."),
				"truncate":   Fn([]string{"int size"}, "void", "Resizes the file to size bytes."),
				"atEnd":      Fn([]string{}, "bool", "Whether the handle is at end-of-file."),
				"flush":      Fn([]string{}, "void", "Flushes buffered data."),
				"sync":       Fn([]string{}, "void", "Flushes file data and metadata to storage."),
				"lock":       Fn([]string{"string mode = \"exclusive\""}, "void", "Acquires an advisory lock, blocking if needed; mode is \"exclusive\" or \"shared\"."),
				"tryLock":    Fn([]string{"string mode = \"exclusive\""}, "bool", "Attempts an advisory lock without blocking; mode is \"exclusive\" or \"shared\"."),
				"unlock":     Fn([]string{}, "void", "Releases an advisory lock."),
				"close":      Fn([]string{}, "void", "Closes the handle. Safe to call more than once."),
				"isClosed":   Fn([]string{}, "bool", "True after close() has been called."),
			},
		}}
	}),
	"streams": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"of":      Fn([]string{"any source"}, "Stream", "Wraps any iterable in a Stream for fluent chaining (1.0.6)."),
			"open":    Fn([]string{"string path", "string mode = \"r\""}, "IOStream", "Opens a file and wraps it in an IOStream (1.1.0)."),
			"memory":  Fn([]string{"string initial = \"\""}, "IOStream", "Returns an in-memory read/write IOStream, optionally seeded (1.1.0)."),
			"stdin":   Fn([]string{}, "IOStream", "Wraps stdin in an IOStream (1.1.0)."),
			"stdout":  Fn([]string{}, "IOStream", "Wraps stdout in an IOStream (1.1.0)."),
			"stderr":  Fn([]string{}, "IOStream", "Wraps stderr in an IOStream (1.1.0)."),
			"readAll": Fn([]string{"any src", "int chunk = 4096", "int maxBytes = 67108864"}, "string", "Reads everything from any value implementing __read(int) until EOF (1.1.0); more than maxBytes bytes raises IOError (0 = no limit)."),
			"copy":    Fn([]string{"any src", "any dst", "int chunk = 4096"}, "int", "Pipes from src.__read(chunk) into dst.__write(...) until EOF; returns bytes transferred (1.1.0)."),
			"copyN":   Fn([]string{"any src", "any dst", "int maxBytes", "int chunk = 8192"}, "int", "Copies at most maxBytes and retries short writes."),
			"limit":   Fn([]string{"any source", "int maxBytes", "bool closeUnderlying = true"}, "LimitedStream", "Bounds reads to maxBytes."),
			"buffer":  Fn([]string{"any source", "int size = 8192", "bool closeUnderlying = true"}, "BufferedStream", "Buffers reads and writes."),
			"tee":     Fn([]string{"any source", "any sink", "bool closeUnderlying = true"}, "TeeStream", "Copies successfully read bytes to sink."),
		}, Classes: map[string]string{
			"Stream":         "Lazy-by-default fluent pipeline over an iterable. Intermediate ops (map / filter / take) return a new Stream; terminal ops (toList / toSet / count / first / reduce / forEach / anyMatch / allMatch) drive iteration. Implements __iter() so a Stream is itself iterable.",
			"IOStream":       "Handle-backed stream wrapper. Methods: read/readBytes/readAll/readLine/lines/write/writeBytes/writeln/flush/close/isClosed. Memory-backed instances also expose toString(). Dunder protocol: __read / __write / __readBytes / __writeBytes / __close / __iter (yields lines).",
			"LimitedStream":  "Read-only byte-limited adapter.",
			"BufferedStream": "Buffered read/write adapter.",
			"TeeStream":      "Read-only adapter that copies bytes to a sink.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"LimitedStream": {
				"read":       Fn([]string{"int n"}, "string", "Reads up to n bytes as a string."),
				"readBytes":  Fn([]string{"int n"}, "bytes", "Reads up to n bytes."),
				"write":      Fn([]string{"string data"}, "int", "Raises because this adapter is read-only."),
				"writeBytes": Fn([]string{"bytes data"}, "int", "Raises because this adapter is read-only."),
				"flush":      Fn([]string{}, "void", "No-op."),
				"close":      Fn([]string{}, "void", "Closes the adapter and optionally its source."),
			},
			"BufferedStream": {
				"read":       Fn([]string{"int n"}, "string", "Reads up to n bytes as a string."),
				"readBytes":  Fn([]string{"int n"}, "bytes", "Reads up to n bytes."),
				"write":      Fn([]string{"string data"}, "int", "Buffers a string write."),
				"writeBytes": Fn([]string{"bytes data"}, "int", "Buffers a binary write."),
				"flush":      Fn([]string{}, "void", "Writes pending bytes and flushes the sink."),
				"close":      Fn([]string{}, "void", "Flushes and closes the adapter and optionally its source."),
			},
			"TeeStream": {
				"read":       Fn([]string{"int n"}, "string", "Reads and copies up to n bytes."),
				"readBytes":  Fn([]string{"int n"}, "bytes", "Reads and copies up to n bytes."),
				"write":      Fn([]string{"string data"}, "int", "Raises because this adapter is read-only."),
				"writeBytes": Fn([]string{"bytes data"}, "int", "Raises because this adapter is read-only."),
				"flush":      Fn([]string{}, "void", "Flushes the sink."),
				"close":      Fn([]string{}, "void", "Closes the adapter and optionally its source and sink."),
			},
			"IOStream": {
				"read":       Fn([]string{"int n"}, "string", "Reads up to n bytes; returns less at EOF."),
				"readBytes":  Fn([]string{"int n"}, "bytes", "Reads up to n bytes; returns empty bytes at EOF."),
				"readAll":    Fn([]string{"int maxBytes = -1"}, "string", "Reads to EOF; socket streams are capped at 64 MiB unless maxBytes is given (0 = no limit)."),
				"readLine":   Fn([]string{}, "?string", "Reads a single line including the newline, or null at EOF."),
				"lines":      Fn([]string{}, "generator<string>", "Lazily yields the remaining lines."),
				"write":      Fn([]string{"any buf"}, "int", "Writes bytes/string; returns bytes written."),
				"writeBytes": Fn([]string{"bytes data"}, "int", "Writes bytes; returns bytes written."),
				"writeln":    Fn([]string{"any buf"}, "int", "Writes buf + newline."),
				"seek":       Fn([]string{"int offset", "string whence = \"start\""}, "int", "Repositions a file-backed stream; returns the new offset."),
				"tell":       Fn([]string{}, "int", "Current offset of a file-backed stream."),
				"truncate":   Fn([]string{"int size"}, "void", "Resizes a file-backed stream to size bytes."),
				"atEnd":      Fn([]string{}, "bool", "Whether a file-backed stream is at end-of-file."),
				"flush":      Fn([]string{}, "void", "Flushes any buffered output."),
				"close":      Fn([]string{}, "void", "Closes the underlying handle."),
				"isClosed":   Fn([]string{}, "bool", "Reports whether the stream is closed."),
				"toString":   Fn([]string{}, "string", "Memory-backed streams: returns the buffer contents."),
			},
			"Stream": {
				"map":      Fn([]string{"callable fn"}, "Stream", "Lazy element transformation."),
				"filter":   Fn([]string{"callable fn"}, "Stream", "Lazy element filtering."),
				"take":     Fn([]string{"int n"}, "Stream", "Limits to the first n elements."),
				"toList":   Fn([]string{}, "list<any>", "Materialises every remaining element."),
				"toSet":    Fn([]string{}, "set<any>", "Materialises every element into a set."),
				"count":    Fn([]string{}, "int", "Counts the remaining elements."),
				"first":    Fn([]string{}, "?any", "Returns the first element or null."),
				"reduce":   Fn([]string{"any initial", "callable fn"}, "any", "Folds the stream."),
				"forEach":  Fn([]string{"callable fn"}, "void", "Iterates each element."),
				"anyMatch": Fn([]string{"callable fn"}, "bool", "True if any element satisfies fn."),
				"allMatch": Fn([]string{"callable fn"}, "bool", "True if every element satisfies fn."),
			},
		}}
	}),
	"locale": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"canonicalTag":   Fn([]string{"string tag"}, "string", "Parses and canonicalizes a supported BCP 47 locale tag."),
			"formatNumber":   Fn([]string{"int|decimal|float value", "string tag", "dict<string, any> opts = {}"}, "string", "Formats a number with locale grouping and decimal symbols."),
			"formatCurrency": Fn([]string{"int|decimal|float value", "string currency", "string tag", "dict<string, any> opts = {}"}, "string", "Formats an ISO 4217 currency amount."),
			"currencyInfo":   Fn([]string{"string code"}, "dict<string, any>", "Returns canonical currency code and standard fractionDigits from the currency data shared with formatCurrency."),
			"formatDate":     Fn([]string{"datetime.Instant instant", "string tag", "string style = \"medium\"", "string zone = \"UTC\""}, "string", "Formats a calendar date after converting to the requested time zone."),
			"compare":        Fn([]string{"string a", "string b", "string tag", "dict<string, any> opts = {}"}, "int", "Compares strings with locale collation rules."),
			"pluralCategory": Fn([]string{"int count", "string tag"}, "string", "Returns the CLDR cardinal plural category."),
		}}
	}),
	"i18n_native": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"interpolate": Fn([]string{"string message", "dict<string, any> args"}, "string", "Interpolates named plain-text placeholders."),
		}}
	}),
	"i18n": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"catalog": Fn([]string{"dict<string, any> messages", "string tag", "string fallback = \"en\""}, "Catalog", "Creates an immutable per-locale message catalog."),
		}, Classes: map[string]string{
			"Catalog": "Immutable message catalog with explicit locale selection and fallback.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Catalog": {
				"lookup": Fn([]string{"string key"}, "dict<string, any>", "Returns a message and its source locale after fallback."),
				"text":   Fn([]string{"string key", "dict<string, any> args = {}"}, "string", "Looks up and interpolates a text message."),
				"plural": Fn([]string{"string key", "int count", "dict<string, any> args = {}"}, "string", "Selects a CLDR plural form and interpolates count."),
			},
		}}
	}),
	"resources_native": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"root":   Fn([]string{"string root"}, "string", "Resolves and validates a resource root directory."),
			"path":   Fn([]string{"string root", "string name", "string mode"}, "string", "Returns a declared resource path after containment and readability checks."),
			"exists": Fn([]string{"string root", "string name", "string mode"}, "bool", "Tests a declared resource after containment and readability checks."),
		}}
	}),
	"resources": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"withRoot":  Fn([]string{"string root"}, "ResourceRoot", "Creates an explicit resource root for scripts without a manifest."),
			"path":      Fn([]string{"string name"}, "string", "Returns an absolute declared resource path."),
			"exists":    Fn([]string{"string name"}, "bool", "Tests whether a declared resource exists."),
			"readText":  Fn([]string{"string name"}, "string", "Reads a declared resource as text."),
			"readBytes": Fn([]string{"string name"}, "bytes", "Reads a declared resource as bytes."),
			"open":      Fn([]string{"string name"}, "file.File", "Opens a declared resource for reading."),
		}, Classes: map[string]string{
			"ResourceRoot": "Resource lookup rooted in a bundle, package manifest, or explicit directory.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"ResourceRoot": {
				"path":      Fn([]string{"string name"}, "string", "Returns an absolute resource path."),
				"exists":    Fn([]string{"string name"}, "bool", "Tests whether a resource exists."),
				"readText":  Fn([]string{"string name"}, "string", "Reads a resource as text."),
				"readBytes": Fn([]string{"string name"}, "bytes", "Reads a resource as bytes."),
				"open":      Fn([]string{"string name"}, "file.File", "Opens a resource for reading."),
			},
		}}
	}),
	"jsonl": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"reader":    Fn([]string{"any source", "dict<string, any> opts = {}"}, "Reader", "Opens a lazy JSON Lines reader over content or a binary stream."),
			"readAll":   Fn([]string{"any source", "dict<string, any> opts = {}"}, "list<any>", "Reads all JSON Lines records."),
			"writer":    Fn([]string{"any sink"}, "Writer", "Opens a JSON Lines writer over a writable stream."),
			"stringify": Fn([]string{"any values"}, "string", "Serializes an iterable as newline-terminated JSON records."),
		}, Classes: map[string]string{
			"Reader": "Lazy JSON Lines reader. Use hasNext() before next(); null is a valid record. Close without closing caller streams.",
			"Writer": "JSON Lines writer with partial-write handling. Close flushes but does not close the caller sink.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Reader": {
				"hasNext": Fn([]string{}, "bool", "Reports whether another JSON record is available."),
				"next":    Fn([]string{}, "any", "Returns the next JSON record, or raises at EOF."),
				"close":   Fn([]string{}, "void", "Closes the reader without closing its caller stream."),
			},
			"Writer": {
				"write": Fn([]string{"any value"}, "void", "Writes one compact JSON value and newline."),
				"flush": Fn([]string{}, "void", "Flushes the underlying sink."),
				"close": Fn([]string{}, "void", "Flushes and closes the writer, leaving the sink open."),
			},
		}}
	}),
	"watch": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"snapshot": Fn([]string{"string path"}, "dict<string, any>", "Capture the current state of a file or directory for polling-based change detection."),
			"wait":     Fn([]string{"string path", "int timeoutMs = 30000", "int intervalMs = 250"}, "dict<string, any>", "Snapshot the path, then block until it changes or the timeout expires; returns {changed, before, after}. A negative timeoutMs or an intervalMs below 1 raises ValueError."),
			"start":    Fn([]string{"string path", "func callback", "dict<string, any> options = {}"}, "WatcherHandle", "Register an fsnotify watcher; fires callback({path, type}) for each event. Options: {recursive: bool} (1.1.0)."),
			"stop":     Fn([]string{"WatcherHandle handle"}, "void", "Stop a watcher and wait for in-flight callbacks to finish (1.1.0)."),
		}}
	}),
	"proc": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"spawn": Fn([]string{"string command", "list<string> args = []", "dict<string, any> opts = {}"}, "Process", "Spawn a child process and return a Process. Options: {pty: bool, cwd: string, env: dict<string, string>} (1.1.0 F4)."),
		}, Classes: map[string]string{
			"Process": "Running child process (1.1.0 F4). Fields: pid, handle, stdin (IOStream), stdout (IOStream), stderr (IOStream or null in pty mode). Methods: wait() returns the exit code, kill() sends SIGKILL, signal(name) sends a named signal.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Process": {
				"wait":   Fn([]string{}, "int", "Waits for the process to exit and returns the exit code."),
				"kill":   Fn([]string{}, "void", "Sends SIGKILL."),
				"signal": Fn([]string{"string name"}, "void", "Sends a named signal (e.g. \"SIGTERM\", \"SIGHUP\")."),
			},
		}}
	}),
	"image": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"load":          Fn([]string{"string path", "dict<string, any> opts = {}"}, "Image", "Loads and decodes an image file (PNG / JPEG / GIF / WebP). Images over opts.maxPixels (default 50000000) raise ValueError."),
			"loadBytes":     Fn([]string{"bytes data", "dict<string, any> opts = {}"}, "Image", "Decodes an image from raw bytes. Images over opts.maxPixels (default 50000000) raise ValueError."),
			"blank":         Fn([]string{"int w", "int h", "?string fill = null"}, "Image", "Creates a new image, transparent unless a fill color is given; more than 50000000 pixels raises ValueError."),
			"fromPixels":    Fn([]string{"int width", "int height", "string layout", "bytes data"}, "Image", "Creates an image from pixel bytes in rows from the top; layout is \"rgba\", \"rgb\", \"gray\" or \"alpha\". Data of the wrong length or more than 50000000 pixels raises ValueError (1.58.0)."),
			"loadFont":      Fn([]string{"string path"}, "Font", "Loads a TrueType / OpenType font file for the font option (1.42.0)."),
			"loadFontBytes": Fn([]string{"bytes data"}, "Font", "Loads a TrueType / OpenType font from bytes (1.42.0)."),
			"measureText":   Fn([]string{"string content", "dict<string, any> opts = {}"}, "dict<string, any>", "Returns the pixel width and height text would occupy; options font, size (1.42.0)."),
			"rgba":          Fn([]string{"int r", "int g", "int b", "int a = 255"}, "string", "Builds a #rrggbbaa color string from 0-255 channels (1.42.0)."),
		}, Classes: map[string]string{
			"Image": "Raster image handle. Transforms return a new Image; drawing methods modify it in place and return it for chaining. Encodes PNG / JPEG / GIF (decodes WebP too).",
			"Font":  "A loaded TrueType / OpenType font, passed as the font option of Image.text and measureText.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Image": {
				"width":    Fn([]string{}, "int", "Pixel width."),
				"height":   Fn([]string{}, "int", "Pixel height."),
				"resize":   Fn([]string{"int w", "int h"}, "Image", "Returns a new Image scaled to w x h; more than 50000000 pixels raises ValueError."),
				"crop":     Fn([]string{"int x", "int y", "int w", "int h"}, "Image", "Returns a new Image cropped to the rectangle."),
				"rotate":   Fn([]string{"int degrees"}, "Image", "Returns a new Image rotated by a multiple of 90 degrees."),
				"flipH":    Fn([]string{}, "Image", "Returns a new Image mirrored left-to-right (1.42.0)."),
				"flipV":    Fn([]string{}, "Image", "Returns a new Image mirrored top-to-bottom (1.42.0)."),
				"copy":     Fn([]string{}, "Image", "Returns an independent copy (1.42.0)."),
				"getPixel": Fn([]string{"int x", "int y"}, "string", "Returns the pixel as a #rrggbbaa string (1.42.0)."),
				"pixels":   Fn([]string{"string layout = \"rgba\""}, "bytes", "Every pixel as bytes, in rows from the top; layout is \"rgba\", \"rgb\", \"gray\" or \"alpha\". Colors are not multiplied by the alpha (1.58.0)."),
				"setPixel": Fn([]string{"int x", "int y", "string color"}, "Image", "Replaces one pixel in place (1.42.0)."),
				"fill":     Fn([]string{"string color"}, "Image", "Replaces every pixel with a color in place (1.42.0)."),
				"line":     Fn([]string{"any x1", "any y1", "any x2", "any y2", "dict<string, any> opts = {}"}, "Image", "Draws a line in place; options color, width (1.42.0)."),
				"rect":     Fn([]string{"any x", "any y", "any w", "any h", "dict<string, any> opts = {}"}, "Image", "Draws a rectangle in place; options color, fill, width (1.42.0)."),
				"circle":   Fn([]string{"any cx", "any cy", "any radius", "dict<string, any> opts = {}"}, "Image", "Draws a circle in place; options color, fill, width (1.42.0)."),
				"ellipse":  Fn([]string{"any cx", "any cy", "any rx", "any ry", "dict<string, any> opts = {}"}, "Image", "Draws an ellipse in place; options color, fill, width (1.42.0)."),
				"arc":      Fn([]string{"any cx", "any cy", "any radius", "any startDegrees", "any endDegrees", "dict<string, any> opts = {}"}, "Image", "Draws an arc clockwise from 3 o'clock in place; fill draws a pie slice (1.42.0)."),
				"polygon":  Fn([]string{"list<any> points", "dict<string, any> opts = {}"}, "Image", "Draws a polygon through [x, y] points in place; options color, fill, width, closed (1.42.0)."),
				"paste":    Fn([]string{"Image source", "int x", "int y", "dict<string, any> opts = {}"}, "Image", "Composites another image in place; option opacity (1.42.0)."),
				"text":     Fn([]string{"string content", "any x", "any y", "dict<string, any> opts = {}"}, "Image", "Draws text with its top-left at (x, y) in place; options font, size, color (1.42.0)."),
				"encode":   Fn([]string{"string format"}, "bytes", "Encodes to bytes (png, jpeg, gif)."),
				"save":     Fn([]string{"string path", "string format"}, "void", "Encodes and writes to path."),
				"close":    Fn([]string{}, "void", "Releases the native handle."),
			},
		}}
	}),
	"barcode": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"encode":  Fn([]string{"string data", "dict<string, any> opts = {}"}, "image.Image", "Encodes data as a barcode image; option format is required, plus scale, width, height, margin, color, background, level (1.42.0)."),
			"qr":      Fn([]string{"string data", "dict<string, any> opts = {}"}, "image.Image", "Encodes data as a QR code image; options scale, width, height, margin, color, background, level (1.42.0)."),
			"formats": Fn([]string{}, "list<string>", "Returns the supported barcode format names (1.42.0)."),
		}}
	}),
	"clib.zstd": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"compress":   Fn([]string{"bytes data", "int level = 3"}, "bytes", "Compresses data with zstd at the given level (1..22); returns a frame carrying its content size."),
			"decompress": Fn([]string{"bytes frame"}, "bytes", "Decompresses a zstd frame produced by compress."),
		}}
	}),
	"clib.systemd": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"notify":   Fn([]string{"string state"}, "bool", "Sends a raw sd_notify state string; true if delivered to the service manager."),
			"ready":    Fn([]string{}, "bool", "Signals service readiness (READY=1)."),
			"watchdog": Fn([]string{}, "bool", "Pings the systemd watchdog (WATCHDOG=1)."),
			"status":   Fn([]string{"string text"}, "bool", "Sets the systemctl status line (STATUS=text)."),
			"journal":  Fn([]string{"string message", "dict<string,string> fields = {}"}, "void", "Sends a structured journald entry."),
		}}
	}),
	"clib.magic": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"detect": Fn([]string{"string path"}, "string", "Returns a content description for the file at path (libmagic NONE flags)."),
			"mime":   Fn([]string{"string path"}, "string", "Returns the MIME type for the file at path (libmagic MIME_TYPE flags)."),
		}, Classes: map[string]string{
			"Magic": "libmagic handle opened with the given flags (NONE or MIME_TYPE). Calls are serialised internally for thread safety.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Magic": {
				"detect":       Fn([]string{"string path"}, "string", "Returns a content description for the file at path."),
				"detectBuffer": Fn([]string{"bytes data"}, "string", "Returns a content description for the given bytes."),
				"close":        Fn([]string{}, "void", "Closes the libmagic handle. Idempotent."),
			},
		}}
	}),
	"clib.curses": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"init":       Fn([]string{}, "void", "Initialises the curses screen (initscr + cbreak + noecho + keypad). Call once from a single task."),
			"end":        Fn([]string{}, "void", "Ends the curses session (endwin). Safe to call before init."),
			"addStr":     Fn([]string{"string s"}, "void", "Writes a string at the current cursor position."),
			"mvAddStr":   Fn([]string{"int y", "int x", "string s"}, "void", "Writes a string at position (y, x)."),
			"move":       Fn([]string{"int y", "int x"}, "void", "Moves the cursor to (y, x)."),
			"clear":      Fn([]string{}, "void", "Clears the screen."),
			"refresh":    Fn([]string{}, "void", "Refreshes the display."),
			"getCh":      Fn([]string{}, "int", "Reads a keystroke (blocking); returns the key code."),
			"maxY":       Fn([]string{}, "int", "Returns the number of rows in the terminal window."),
			"maxX":       Fn([]string{}, "int", "Returns the number of columns in the terminal window."),
			"startColor": Fn([]string{}, "void", "Enables colour support. Call before initPair."),
			"initPair":   Fn([]string{"int id", "int fg", "int bg"}, "void", "Defines colour pair id with foreground fg and background bg."),
			"attrOn":     Fn([]string{"int attrs"}, "void", "Enables the given attribute bits."),
			"attrOff":    Fn([]string{"int attrs"}, "void", "Disables the given attribute bits."),
			"colorPair":  Fn([]string{"int n"}, "int", "Returns the attribute value for colour pair n (COLOR_PAIR(n) = n * 256)."),
		}}
	}),
	"sockets": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"dial":  Fn([]string{"string host", "int port", "dict<string, any> opts = {}"}, "Socket", "Open a TCP (or TLS via opts.tls: true, or {verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion}; other keys raise ValueError) connection. Returns a Socket implementing the F3 stream protocol (1.2.0)."),
			"serve": Fn([]string{"string host", "int port", "func handler", "dict<string, any> opts = {}"}, "Listener", "Bind a listener and dispatch each accepted connection to handler(socket). opts: maxConcurrent / queueSize / onOverload, ipBlocklist, idleTimeoutMs (0 = off), maxConnections (default 10000; 0 = unlimited); other keys raise ValueError. Close the Listener to join the accept goroutine (1.2.0)."),
		}, Classes: map[string]string{
			"Socket":   "TCP / TLS connection wrapped in the F3 stream protocol (1.2.0). Methods: read(n) / readAll() / readLine() / lines() / write(buf) / writeln(buf) / close() / isClosed() / localAddr() / remoteAddr(). Dunders: __read / __write / __close / __iter.",
			"Listener": "TCP listener owning an accept-loop goroutine (1.2.0). close() stops accepting and joins; localAddr() returns the bound address (useful when port is 0).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Socket": {
				"read":       Fn([]string{"int n"}, "string", "Reads up to n bytes; less at peer close."),
				"readAll":    Fn([]string{"int maxBytes = -1"}, "string", "Reads until the peer closes; capped at 64 MiB unless maxBytes is given (0 = no limit)."),
				"readLine":   Fn([]string{}, "?string", "Reads a single line, or null at EOF."),
				"lines":      Fn([]string{}, "generator<string>", "Lazily yields the remaining lines."),
				"write":      Fn([]string{"any buf"}, "int", "Writes bytes/string."),
				"writeln":    Fn([]string{"any buf"}, "int", "Writes buf + newline."),
				"close":      Fn([]string{}, "void", "Closes the connection."),
				"isClosed":   Fn([]string{}, "bool", "Reports whether the socket is closed."),
				"localAddr":  Fn([]string{}, "string", "Local \"host:port\"."),
				"remoteAddr": Fn([]string{}, "string", "Remote \"host:port\"."),
			},
			"Listener": {
				"close":     Fn([]string{}, "void", "Stops accepting and joins the accept goroutine."),
				"localAddr": Fn([]string{}, "string", "Bound \"host:port\" (useful when port was 0)."),
				"isClosed":  Fn([]string{}, "bool", "Reports whether the listener is closed."),
			},
		}}
	}),
	"ssh": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"string target", "dict<string, any> opts = {}"}, "SSHClient", "Connect to an SSH server. Target is \"user@host\" or \"host\". Auth opts: password / privateKey / privateKeyFile / passphrase / agent. Host key opts: knownHostsFile / insecureSkipHostKey. Other: port, timeoutMs (1.2.0)."),
		}, Classes: map[string]string{
			"SSHClient":  "Connected SSH session (1.2.0). Methods: exec(cmd) returns ExecResult; spawn(cmd) returns SSHSession with IOStream pipes; upload / download / sftpList / sftpRemove / sftpMkdir / sftpOpen for SFTP; forwardLocal / forwardRemote return SSHTunnel; close() shuts the connection.",
			"SSHSession": "Long-running remote command (1.2.0). Fields: handle, stdin / stdout / stderr (IOStream). Methods: wait() returns exit code, kill() sends SIGKILL, signal(name) sends a named signal.",
			"SSHTunnel":  "Local or remote port forward (1.2.0). addr() returns the bound address; close() stops the accept loop and joins.",
			"ExecResult": "Result of SSHClient.exec(cmd) (1.2.0). Fields: stdout (string), stderr (string), exitCode (int).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"SSHClient": {
				"exec":          Fn([]string{"string command", "dict<string, any> opts = {}"}, "ExecResult", "Runs command remotely; returns stdout/stderr/exitCode. opts.maxOutputBytes (default 64 MiB per stream, 0 = none) raises IOError beyond; opts.timeoutMs (default 0 = none) raises TimeoutError."),
				"spawn":         Fn([]string{"string command"}, "SSHSession", "Starts command with streaming stdin/stdout/stderr pipes."),
				"upload":        Fn([]string{"string localPath", "string remotePath"}, "int", "SFTP upload; returns bytes transferred."),
				"download":      Fn([]string{"string remotePath", "string localPath"}, "int", "SFTP download; returns bytes transferred."),
				"sftpList":      Fn([]string{"string remotePath"}, "list<dict<string, any>>", "Lists a remote directory."),
				"sftpRemove":    Fn([]string{"string remotePath"}, "void", "Deletes a remote file."),
				"sftpMkdir":     Fn([]string{"string remotePath", "int mode = 0o755"}, "void", "Creates a remote directory with the given permission bits."),
				"sftpOpen":      Fn([]string{"string remotePath", "string mode = \"r\""}, "IOStream", "Opens a remote file as an IOStream."),
				"forwardLocal":  Fn([]string{"int localPort", "string remoteTarget"}, "SSHTunnel", "Local -> remote port forward."),
				"forwardRemote": Fn([]string{"int remotePort", "string localTarget"}, "SSHTunnel", "Remote -> local port forward."),
				"close":         Fn([]string{}, "void", "Closes the SSH connection."),
				"isClosed":      Fn([]string{}, "bool", "Reports whether the connection is closed."),
			},
			"SSHSession": {
				"wait":   Fn([]string{}, "int", "Waits for the remote command to finish; returns exit code."),
				"kill":   Fn([]string{}, "void", "Sends SIGKILL to the remote process."),
				"signal": Fn([]string{"string name"}, "void", "Sends a named signal to the remote process."),
			},
			"SSHTunnel": {
				"addr":     Fn([]string{}, "string", "Bound \"host:port\"."),
				"close":    Fn([]string{}, "void", "Stops the tunnel and joins the accept loop."),
				"isClosed": Fn([]string{}, "bool", "Reports whether the tunnel is closed."),
			},
		}}
	}),
	"string": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"fromCodePoint":  Fn([]string{"int code"}, "string", "Builds a string from a single Unicode code point."),
			"fromCodePoints": Fn([]string{"list<int> codes"}, "string", "Builds a string from a list of Unicode code points."),
			"compare":        Fn([]string{"string a", "string b"}, "int", "Lexical comparison; returns -1 / 0 / 1."),
			"equalsFold":     Fn([]string{"string a", "string b"}, "bool", "Case-insensitive equality under Unicode simple case folding."),
		}}
	}),
	"strings": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"StringBuilder": "Builder-backed string accumulator. Amortised O(n) append for tight-loop assembly; call dispose() to release the handle in long-running processes.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"StringBuilder": {
				"append":     Fn([]string{"string s"}, "StringBuilder", "Appends a fragment; returns the same handle."),
				"appendLine": Fn([]string{"string s"}, "StringBuilder", "Appends a fragment followed by a newline."),
				"build":      Fn([]string{}, "string", "Materialises the accumulated content."),
				"length":     Fn([]string{}, "int", "Current byte length."),
				"clear":      Fn([]string{}, "StringBuilder", "Resets the buffer to empty."),
				"dispose":    Fn([]string{}, "void", "Releases the handle."),
			},
		}}
	}),
	"strbuilder": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"new":        Fn([]string{"string initial = \"\""}, "strbuilder.StringBuilder", "Creates a new builder handle, optionally pre-seeded."),
			"append":     Fn([]string{"strbuilder.StringBuilder sb", "string s"}, "strbuilder.StringBuilder", "Appends a fragment; returns the same handle."),
			"appendLine": Fn([]string{"strbuilder.StringBuilder sb", "string s"}, "strbuilder.StringBuilder", "Appends a fragment followed by a newline."),
			"build":      Fn([]string{"strbuilder.StringBuilder sb"}, "string", "Materialises the accumulated content."),
			"length":     Fn([]string{"strbuilder.StringBuilder sb"}, "int", "Current byte length."),
			"clear":      Fn([]string{"strbuilder.StringBuilder sb"}, "strbuilder.StringBuilder", "Resets the buffer to empty."),
			"dispose":    Fn([]string{"strbuilder.StringBuilder sb"}, "void", "Releases the handle. Safe to call multiple times."),
		}, Classes: map[string]string{
			"StringBuilder": "Low-level builder handle for the strbuilder.* functions; strings.StringBuilder wraps it as an object. Amortised O(n) append; call dispose() to release the handle in long-running processes.",
		}}
	}),
	"path": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"join":  Fn([]string{"...string parts"}, "string", "Joins path segments using the platform separator."),
			"clean": Fn([]string{"string p"}, "string", "Lexically normalises a path."),
			"base":  Fn([]string{"string p"}, "string", "Returns the last segment."),
			"dir":   Fn([]string{"string p"}, "string", "Returns everything before the last segment."),
			"ext":   Fn([]string{"string p"}, "string", "Returns the file extension including the leading dot."),
			"abs":   Fn([]string{"string p"}, "string", "Returns the absolute path."),
			"real":  Fn([]string{"string p"}, "string", "Resolves symlinks (and junctions on Windows) and returns the canonical absolute path."),
			"rel":   Fn([]string{"string base", "string target"}, "string", "Returns a relative path from base to target."),
			"glob":  Fn([]string{"string pattern"}, "list<string>", "Expands a glob pattern. Supports `**` for recursive matches (Python-style)."),
		}}
	}),
	"csv": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":     Fn([]string{"string text", "dict<string, any> options = {}"}, "list<list<string>>", "Parses CSV text into a list of rows; each row is a list of cell strings. Options: delimiter (single char), trimSpace (bool)."),
			"parseDict": Fn([]string{"string text", "dict<string, any> options = {}"}, "list<dict<string, string>>", "Parses CSV text with the first row as headers; returns a list of dicts keyed by header name."),
			"stringify": Fn([]string{"list<list<any>>|list<dict<string,any>> rows", "dict<string, any> options = {}"}, "string", "Serialises a list of rows (list-of-lists or list-of-dicts) as CSV text. Options: delimiter."),
			"reader":    Fn([]string{"any source"}, "CsvReader", "Creates a CSV event reader from text, bytes, or an open I/O source. Use .hasNext(), .next(), and .close()."),
			"stream":    Fn([]string{"any source", "any handler"}, "int", "Parses text, bytes, or an open I/O source through a CsvStreamInterface handler object; returns the event count, including any error event."),
		}, Classes: map[string]string{
			"CsvReader": "Incremental CSV reader from csv.reader(source); nameable as csv.CsvReader.",
		}}
	}),
	"secrets": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"randomBytes":       Fn([]string{"int n"}, "bytes", "Cryptographically random N bytes."),
			"randomInt":         Fn([]string{"int min", "int max"}, "int", "Cryptographically random int in [min, max]."),
			"randomHex":         Fn([]string{"int n"}, "string", "Cryptographically random hex string (2N chars)."),
			"randomBase64":      Fn([]string{"int n"}, "string", "Cryptographically random URL-safe Base64."),
			"constantTimeEqual": Fn([]string{"string|bytes a", "string|bytes b"}, "bool", "Compares two strings or byte values in constant time; values of different lengths are unequal."),
			"getEnv":            Fn([]string{"string name"}, "?string", "Reads an environment variable, or null if unset."),
			"requireEnv":        Fn([]string{"string name"}, "string", "Reads an environment variable, raising if unset."),
			"readFile":          Fn([]string{"string path"}, "string", "Reads a secret file's contents (e.g. a mounted secret)."),
		}}
	}),
	"template": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"renderString": Fn([]string{"string template", "any data"}, "string", "Renders an inline template string against data."),
			"load":         Fn([]string{"string path"}, "Template", "Loads a template from disk."),
		}, Classes: map[string]string{
			"Template": "Compiled template.",
			"Engine":   "Template engine with reusable configuration.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Template": {
				"render":   Fn([]string{"any data"}, "string", "Renders the template against data."),
				"name":     Fn([]string{}, "string", "Returns the template name."),
				"path":     Fn([]string{}, "?string", "Returns the file path a template was loaded from, or null for an inline template."),
				"toString": Fn([]string{}, "string", "Returns the template source text."),
			},
			"Engine": {
				"load":   Fn([]string{"string name"}, "Template", "Loads a template relative to the engine directory; the name may not escape it."),
				"render": Fn([]string{"string name", "any data"}, "string", "Loads and renders a template relative to the engine directory."),
				"dir":    Fn([]string{}, "string", "Returns the engine's template directory."),
			},
		}}
	}),
	"time": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"now":          Fn([]string{}, "int", "Wall-clock timestamp in milliseconds since Unix epoch."),
			"elapsed":      Fn([]string{"int start"}, "int", "Milliseconds elapsed since start (from time.now)."),
			"sleep":        Fn([]string{"int milliseconds"}, "void", "Blocks the calling goroutine."),
			"monotonic":    Fn([]string{}, "int", "Monotonic milliseconds since process start; never decreases. Use for durations, timeouts, and TTLs (time.now/time.unix can jump backwards)."),
			"monotonicNs":  Fn([]string{}, "int", "Monotonic nanoseconds since process start; high-resolution duration source for sub-millisecond timing (never decreases)."),
			"unix":         Fn([]string{}, "int", "Whole seconds since Unix epoch (PHP time() / int(Python time.time()))."),
			"unixMilli":    Fn([]string{}, "int", "Milliseconds since Unix epoch (alias for time.now)."),
			"unixMicro":    Fn([]string{}, "int", "Microseconds since Unix epoch."),
			"unixNano":     Fn([]string{}, "int", "Nanoseconds since Unix epoch (Python time.time_ns())."),
			"unixFloat":    Fn([]string{}, "float", "Fractional seconds since Unix epoch (PHP microtime(true) / Python time.time())."),
			"unixDecimal":  Fn([]string{}, "decimal", "Lossless seconds since Unix epoch with full nanosecond precision."),
			"elapsedFloat": Fn([]string{"float start"}, "float", "Fractional seconds elapsed since start (from time.unixFloat)."),
			"humanize":     Fn([]string{"int milliseconds"}, "string", "Compact human-readable duration (e.g. \"45ms\", \"1.5s\", \"3m 4s\", \"2h 5m\")."),
		}}
	}),
	"toml": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":            Fn([]string{"string text"}, "dict<string, any>", "Parses a TOML document into a dict with keys in document order; throws on error."),
			"parseAs":          Fn([]string{"string text", "class target"}, "any", "Parses TOML into an instance of the target class; a decimal field reads the quoted decimal text toml.stringify writes."),
			"tryParse":         Fn([]string{"string text"}, "dict<string, any>", "Parses TOML without throwing; returns {ok, value, error}."),
			"stringify":        Fn([]string{"any value", "dict<string, any> opts = {}"}, "string", "Serialises a dict as TOML. Keys keep the dict's insertion order (TOML still places plain keys before tables); opts.sortKeys (bool) sorts them. A set is written as an array."),
			"validate":         Fn([]string{"string text"}, "bool", "Reports whether text is valid TOML."),
			"validateDetailed": Fn([]string{"string text"}, "dict<string, any>", "Detailed validation result."),
		}}
	}),
	"url": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":     Fn([]string{"string text"}, "dict<string, any>", "Parses a URL string into a plain dictionary of URL parts, with username and password only when the address has them."),
			"stringify": Fn([]string{"dict<string, any> parts"}, "string", "Serialises a dictionary of URL parts, including username and password. port may be an int; a part of the wrong type raises ValueError."),
			"encode":    Fn([]string{"string text"}, "string", "URL-encodes a string."),
			"decode":    Fn([]string{"string text"}, "string", "URL-decodes a string."),
			"joinPath":  Fn([]string{"string base", "...string parts"}, "string", "Joins URL path segments."),
		}, Classes: map[string]string{"URL": "Parsed URL value with scheme/host/path/query parts."}, ClassMethods: map[string]map[string]FunctionDoc{
			"URL": {
				"scheme":       Fn([]string{}, "string", "Returns the URL scheme."),
				"host":         Fn([]string{}, "string", "Returns the host without port."),
				"port":         Fn([]string{}, "string", "Returns the port (empty when default)."),
				"username":     Fn([]string{}, "?string", "Returns the decoded user name before the host, or null when there is none."),
				"password":     Fn([]string{}, "?string", "Returns the decoded password before the host, or null when there is none."),
				"path":         Fn([]string{}, "string", "Returns the path component."),
				"query":        Fn([]string{}, "dict<string, string>", "Returns the query parameters as a dict."),
				"fragment":     Fn([]string{}, "string", "Returns the fragment after #."),
				"toString":     Fn([]string{}, "string", "Returns the full URL as a string."),
				"toDict":       Fn([]string{}, "dict<string, any>", "Returns a dict with scheme/host/port/path/query/fragment keys, plus username and password when the address has them."),
				"withScheme":   Fn([]string{"string scheme"}, "URL", "Returns a new URL with the scheme replaced."),
				"withHost":     Fn([]string{"string host"}, "URL", "Returns a new URL with the host replaced."),
				"withPath":     Fn([]string{"string path"}, "URL", "Returns a new URL with the path replaced."),
				"withQuery":    Fn([]string{"dict<string, any>|string query"}, "URL", "Returns a new URL with the query replaced (dict or raw string)."),
				"withFragment": Fn([]string{"string fragment"}, "URL", "Returns a new URL with the fragment replaced."),
				"resolve":      Fn([]string{"URL|string ref"}, "URL", "Resolves a reference URL against this base."),
				"normalize":    Fn([]string{}, "URL", "Cleans the path, then sorts and re-encodes the query. A part that cannot be decoded is kept as written, at the end."),
			},
		}}
	}),
	"uuid": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"v1":            Fn([]string{}, "string", "Time-based UUIDv1 as a canonical UUID string."),
			"v4":            Fn([]string{}, "string", "Random UUIDv4 as a canonical UUID string."),
			"v7":            Fn([]string{}, "string", "Time-ordered UUIDv7 as a canonical UUID string."),
			"v3":            Fn([]string{"string namespace", "string name"}, "string", "MD5-namespaced UUIDv3; namespace is a UUID string."),
			"v5":            Fn([]string{"string namespace", "string name"}, "string", "SHA1-namespaced UUIDv5; namespace is a UUID string."),
			"parse":         Fn([]string{"string text"}, "string", "Parses a UUID string and returns its canonical lowercase hyphenated form; throws on invalid input."),
			"isValid":       Fn([]string{"string text"}, "bool", "Reports whether text is a valid UUID string."),
			"nil":           Fn([]string{}, "string", "The all-zero UUID string."),
			"toBytes":       Fn([]string{"string text"}, "bytes", "Converts a UUID string to its 16 bytes."),
			"fromBytes":     Fn([]string{"bytes data"}, "string", "Renders a UUID-byte value as a canonical UUID string."),
			"namespaceDNS":  Fn([]string{}, "string", "The DNS UUID namespace."),
			"namespaceURL":  Fn([]string{}, "string", "The URL UUID namespace."),
			"namespaceOID":  Fn([]string{}, "string", "The OID UUID namespace."),
			"namespaceX500": Fn([]string{}, "string", "The X.500 UUID namespace."),
			"ulid":          Fn([]string{}, "string", "Returns a ULID (sortable random 128-bit identifier)."),
		}}
	}),
	"xml": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse":            Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Parses XML into a root element dict {name, attributes, children, text}; throws on error. Nesting is limited to 512 levels and the element count to opts.maxNodes (default 1000000); use xml.reader or xml.stream for larger documents."),
			"parseAs":          Fn([]string{"string text", "class target"}, "any", "Parses XML into an instance of the target class: child elements and attributes fill same-named fields."),
			"tryParse":         Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Parses XML without throwing; returns {ok, value, error}. opts.maxNodes as for xml.parse."),
			"stringify":        Fn([]string{"any value"}, "string", "Serialises an element dict, or a class instance as one element per public field, as XML."),
			"validate":         Fn([]string{"string text"}, "bool", "Reports whether text is valid XML."),
			"validateDetailed": Fn([]string{"string text"}, "dict<string, any>", "Detailed validation result."),
			"reader":           Fn([]string{"any source"}, "XmlReader", "Creates an XML event reader from text, bytes, or an open I/O source. Use .hasNext(), .next(), and .close()."),
			"stream":           Fn([]string{"any source", "any handler"}, "int", "Parses text, bytes, or an open I/O source through an XmlStreamInterface handler object; returns the event count, including any error event."),
		}, Classes: map[string]string{
			"XmlReader": "Incremental XML reader from xml.reader(source); nameable as xml.XmlReader.",
		}}
	}),
	"yaml": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"reader":           Fn([]string{"any source", "dict<string, any> opts = {}"}, "YamlReader", "Creates a YAML event reader from text, bytes, or an open I/O source. Use .hasNext(), .next(), and .close(). opts.allowDuplicateKeys as for yaml.parse."),
			"stream":           Fn([]string{"any source", "any handler", "dict<string, any> opts = {}"}, "int", "Parses text, bytes, or an open I/O source through a YamlStreamInterface handler object; returns the event count, including any error event. opts.allowDuplicateKeys as for yaml.parse."),
			"parse":            Fn([]string{"string text", "dict<string, any> opts = {}"}, "any", "Parses YAML into a value; throws ParseError on error, including a key repeated within one mapping unless opts.allowDuplicateKeys (bool) is true, which keeps the last value. << merge keys are applied."),
			"parseAs":          Fn([]string{"string text", "class target", "dict<string, any> opts = {}"}, "any", "Parses YAML into an instance of the target class; a decimal field reads the quoted decimal text yaml.stringify writes. opts.allowDuplicateKeys as for yaml.parse."),
			"tryParse":         Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Parses YAML without throwing; returns {ok, value, error}. opts.allowDuplicateKeys as for yaml.parse."),
			"stringify":        Fn([]string{"any value", "dict<string, any> opts = {}"}, "string", "Serialises a value as YAML. Mapping keys keep the dict's insertion order; opts.sortKeys (bool) sorts them. A set is written as a sequence."),
			"validate":         Fn([]string{"string text", "dict<string, any> opts = {}"}, "bool", "Reports whether text is valid YAML; a key repeated within one mapping is invalid unless opts.allowDuplicateKeys is true."),
			"validateDetailed": Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "Detailed validation result; opts.allowDuplicateKeys as for yaml.parse."),
		}, Classes: map[string]string{
			"YamlReader": "Incremental YAML reader from yaml.reader(source); nameable as yaml.YamlReader.",
		}}
	}),
	"config": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"clone":    Fn([]string{"dict<string, any> data"}, "dict<string, any>", "Deep-copies a config dict."),
			"merge":    Fn([]string{"dict<string, any> base", "dict<string, any> overrides"}, "dict<string, any>", "Returns a new dict with overrides merged on top of base (deep merge)."),
			"defaults": Fn([]string{"dict<string, any> values", "dict<string, any> defaultValues"}, "dict<string, any>", "Fills missing keys in values from defaultValues."),
			"layer":    Fn([]string{"list<any> layers"}, "dict<string, any>", "Folds a list of dicts left-to-right with merge semantics."),
			"has":      Fn([]string{"dict<string, any> data", "string path"}, "bool", "Reports whether the dotted path resolves to a value."),
			"get":      Fn([]string{"dict<string, any> data", "string path"}, "any", "Reads the value at a dotted path; throws if absent."),
			"getOr":    Fn([]string{"dict<string, any> data", "string path", "any fallback"}, "any", "Reads the value at a dotted path, or returns the fallback."),
			"require":  Fn([]string{"dict<string, any> data", "string path"}, "any", "Reads the value at a dotted path; throws if absent."),
			"parse":    Fn([]string{"string format", "string text"}, "Config", "Parses a serde-supported document into a Config."),
			"load":     Fn([]string{"dict<string, any> options"}, "Config", "Loads and validates layered configuration from files, explicit environment bindings, and overrides."),
			"validate": Fn([]string{"dict<string, any> options"}, "dict<string, any>", "Loads configuration and returns validation errors with the Config."),
		}, Classes: map[string]string{
			"Config": "Read-only configuration value wrapping a dotted-path lookup over a backing dict.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Config": {
				"has":     Fn([]string{"string path"}, "bool", "Reports whether the dotted path resolves."),
				"require": Fn([]string{"string path"}, "any", "Reads the value or throws."),
				"get":     Fn([]string{"string path"}, "any", "Reads the value or throws if absent."),
				"getOr":   Fn([]string{"string path", "any fallback"}, "any", "Reads the value or returns the fallback."),
				"toDict":  Fn([]string{}, "dict<string, any>", "Returns a deep copy of the stored dict."),
			},
		}}
	}),
	"functools": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"pipe":    Fn([]string{"list<func> fns"}, "func", "Returns f(x) = fnN(...f2(f1(x))); left-to-right application."),
			"compose": Fn([]string{"list<func> fns"}, "func", "Returns f(x) = f1(f2(...fnN(x))); right-to-left application."),
			"partial": Fn([]string{"func fn", "...any bound"}, "func", "Returns a new function with the leading args pre-bound."),
			"memoize": Fn([]string{"func fn", "int max = 128"}, "func", "Returns a cached version of fn with a bounded LRU."),
		}}
	}),
	"mailparse_native": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse": Fn([]string{"bytes data", "int maxMessageBytes", "int maxParts", "int maxHeaderBytes", "int maxAttachmentBytes"}, "dict<string, any>", "Parses a bounded RFC 5322/MIME message for the mailparse source module."),
		}}
	}),
	"mailparse": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"parse": Fn([]string{"string|bytes|stream data", "dict<string, any> opts = {}"}, "Message", "Parses a bounded RFC 5322/MIME message."),
		}, Classes: map[string]string{
			"Message":    "Parsed MIME message with decoded headers, bodies, and attachments.",
			"Attachment": "Parsed attachment with filename, content type, disposition, content ID, and exact bytes.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Message": {
				"headers":     Fn([]string{}, "dict<string, list<string>>", "Returns repeated headers by lowercase name."),
				"header":      Fn([]string{"string name"}, "?string", "Returns the first value of a case-insensitive header."),
				"headerAll":   Fn([]string{"string name"}, "list<string>", "Returns all values of a case-insensitive header."),
				"subject":     Fn([]string{}, "string", "Returns the decoded subject."),
				"from":        Fn([]string{}, "list<string>", "Returns parsed sender mailboxes."),
				"to":          Fn([]string{}, "list<string>", "Returns parsed recipient mailboxes."),
				"cc":          Fn([]string{}, "list<string>", "Returns parsed copy recipient mailboxes."),
				"date":        Fn([]string{}, "?datetime.Instant", "Returns the parsed date or null."),
				"textBody":    Fn([]string{}, "?string", "Returns the decoded plain text body or null."),
				"htmlBody":    Fn([]string{}, "?string", "Returns the decoded HTML body or null."),
				"attachments": Fn([]string{}, "list<Attachment>", "Returns exact-byte attachments."),
			},
		}}
	}),
	"mailer": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"attachmentFromPath": Fn([]string{"string path", "string contentType"}, "Attachment", "Loads file contents from disk as an Attachment."),
			"smtpTransport":      Fn([]string{"string host", "int port", "string username", "string password"}, "SmtpTransport", "Builds an SMTP transport handle."),
			"smtpMailer":         Fn([]string{"string host", "int port", "string username", "string password"}, "Mailer", "One-call helper: transport + mailer in one."),
		}, Classes: map[string]string{
			"Attachment":    "File attachment for outgoing mail. Set via Message.attach.",
			"Message":       "Fluent builder for an outgoing mail message: subject, from/to/cc/bcc, headers, text/html bodies, attachments.",
			"SmtpTransport": "SMTP transport configuration: host, port, credentials, TLS mode, default sender.",
			"Mailer":        "Sends Message instances through a configured SmtpTransport.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Attachment": {
				"withContentType": Fn([]string{"string value"}, "Attachment", "Overrides the MIME content type."),
				"asInline":        Fn([]string{"string cid"}, "Attachment", "Marks the attachment as inline with the given Content-ID."),
				"toDict":          Fn([]string{}, "dict<string, any>", "Serialises the attachment to its dict form."),
			},
			"Message": {
				"fromAddress": Fn([]string{"string value"}, "Message", "Sets the From header."),
				"toAddress":   Fn([]string{"string value"}, "Message", "Adds a To recipient."),
				"ccAddress":   Fn([]string{"string value"}, "Message", "Adds a Cc recipient."),
				"bccAddress":  Fn([]string{"string value"}, "Message", "Adds a Bcc recipient."),
				"withReplyTo": Fn([]string{"string value"}, "Message", "Sets the Reply-To header."),
				"withText":    Fn([]string{"string value"}, "Message", "Sets the plain-text body."),
				"withHtml":    Fn([]string{"string value"}, "Message", "Sets the HTML body."),
				"withHeader":  Fn([]string{"string name", "string value"}, "Message", "Adds an arbitrary header."),
				"attach":      Fn([]string{"Attachment attachment"}, "Message", "Adds an attachment."),
				"toDict":      Fn([]string{}, "dict<string, any>", "Serialises to dict form."),
				"render":      Fn([]string{}, "string", "Renders the full RFC 5322 wire form."),
			},
			"SmtpTransport": {
				"fromAddress":      Fn([]string{"string value"}, "SmtpTransport", "Sets the default From address."),
				"withStartTLS":     Fn([]string{"bool enabled"}, "SmtpTransport", "Toggles STARTTLS."),
				"withTLS":          Fn([]string{"bool enabled"}, "SmtpTransport", "Toggles implicit TLS."),
				"withRequireTLS":   Fn([]string{"bool enabled"}, "SmtpTransport", "Refuse to send unencrypted to a non-loopback host (default true)."),
				"withHello":        Fn([]string{"string value"}, "SmtpTransport", "Sets the EHLO/HELO name."),
				"allowInsecureTLS": Fn([]string{"bool enabled"}, "SmtpTransport", "Disables TLS verification (test only)."),
				"toDict":           Fn([]string{}, "dict<string, any>", "Serialises to dict form."),
			},
			"Mailer": {
				"send":   Fn([]string{"Message message"}, "dict<string, any>", "Sends the message; returns the transport response."),
				"render": Fn([]string{"Message message"}, "string", "Renders the message to its wire form without sending."),
			},
		}}
	}),
	"money": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"sum":       Fn([]string{"list<Money> values", "?string currency = null"}, "Money", "Totals minor units; mixed currencies fail and empty input requires a currency."),
			"fromMinor": Fn([]string{"int units", "string currency"}, "Money", "Creates an immutable currency amount from exact integer minor units."),
		}, Classes: map[string]string{
			"Money": "Immutable currency amount backed by arbitrary-size integer minorUnits. Construct Money(int|decimal|string amount, string currency, string rounding = \"unnecessary\"); floats are rejected.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Money": {
				"amount":   Fn([]string{}, "decimal", "Returns the exact amount in major units."),
				"add":      Fn([]string{"Money other"}, "Money", "Adds a same-currency amount without changing either operand."),
				"subtract": Fn([]string{"Money other"}, "Money", "Subtracts a same-currency amount."),
				"multiply": Fn([]string{"int|decimal factor", "string rounding = \"unnecessary\""}, "Money", "Multiplies by an exact scalar; fractional minor units require explicit rounding."),
				"divide":   Fn([]string{"int|decimal divisor", "string rounding = \"unnecessary\""}, "Money", "Divides by a nonzero exact scalar with explicit rounding when needed."),
				"compare":  Fn([]string{"Money other"}, "int", "Compares same-currency amounts, returning -1, 0 or 1."),
				"abs":      Fn([]string{}, "Money", "Returns the absolute amount."),
				"split":    Fn([]string{"int parts"}, "list<Money>", "Splits into equal shares preserving every minor unit; earlier shares win ties."),
				"allocate": Fn([]string{"list<int> weights"}, "list<Money>", "Allocates by nonnegative integer weights using largest remainders, preserving the total."),
				"format":   Fn([]string{"string tag = \"en\""}, "string", "Formats with locale currency rules."),
				"toString": Fn([]string{}, "string", "Returns locale-independent currency code and fixed-scale amount, for example GBP 12.34."),
			},
		}}
	}),
	"option": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"some":       Fn([]string{"T value"}, "Option<T>", "Wraps a present value."),
			"none":       Fn([]string{}, "Option<T>", "An empty option."),
			"ofNullable": Fn([]string{"?T value"}, "Option<T>", "Wraps the value if non-null, else none."),
		}, Classes: map[string]string{
			"Option": "Optional value: either some(value) or none(). Pattern-replaces explicit null checks.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Option": {
				"isSome":   Fn([]string{}, "bool", "True if the option holds a value."),
				"isNone":   Fn([]string{}, "bool", "True if the option is empty."),
				"unwrap":   Fn([]string{}, "T", "Returns the value; throws if none."),
				"unwrapOr": Fn([]string{"T fallback"}, "T", "Returns the value or the fallback."),
				"orNull":   Fn([]string{}, "?T", "Returns the value or null."),
			},
		}}
	}),
	"pathlib": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"of":   Fn([]string{"string raw"}, "Path", "Builds a Path from a raw string."),
			"join": Fn([]string{"...string parts"}, "Path", "Builds a Path by joining the parts."),
		}, Classes: map[string]string{
			"Path": "Fluent filesystem path: composition, normalisation, extension manipulation, on-disk checks.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Path": {
				"base":       Fn([]string{}, "string", "Final path component."),
				"dir":        Fn([]string{}, "Path", "Parent directory as a Path."),
				"ext":        Fn([]string{}, "string", "File extension including the leading dot, or empty."),
				"stem":       Fn([]string{}, "string", "File name without the extension."),
				"withExt":    Fn([]string{"string newExt"}, "Path", "Returns a new Path with the extension replaced."),
				"join":       Fn([]string{"...string parts"}, "Path", "Appends parts to the path."),
				"abs":        Fn([]string{}, "Path", "Returns the absolute form."),
				"parent":     Fn([]string{}, "Path", "Alias for dir()."),
				"toString":   Fn([]string{}, "string", "String form."),
				"exists":     Fn([]string{}, "bool", "Reports whether the path exists on disk."),
				"isDir":      Fn([]string{}, "bool", "Reports whether the path is a directory."),
				"isFile":     Fn([]string{}, "bool", "Reports whether the path is a regular file, following symlinks."),
				"isReadable": Fn([]string{}, "bool", "Reports whether the current process can read the path."),
				"isWritable": Fn([]string{}, "bool", "Reports whether the current process has write permission on the path."),
				"glob":       Fn([]string{"string pattern"}, "list<Path>", "Returns paths matching the glob under this path."),
			},
		}}
	}),
	"redis": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"string address", "dict<string, any> opts = {}"}, "Client", "Opens a Redis connection at host:port. opts: timeoutMs (connect and per-command deadline, default 5000, 0 = none); tls (true, or {verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion}); other keys, in opts or in tls, raise ValueError."),
		}, Classes: map[string]string{
			"Client":       "Redis connection handle. Covers core string / list / set / hash commands, pub/sub, and connection lifecycle.",
			"Subscription": "Pub/sub subscription on a dedicated Client connection; iterable, or poll with next(timeoutMs).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Client": {
				"command":    Fn([]string{"list<string> parts", "bool raw = false"}, "any", "Sends a raw command and returns the reply; raw keeps bulk strings as bytes."),
				"ping":       Fn([]string{}, "bool", "Pings the server."),
				"auth":       Fn([]string{"string password"}, "bool", "AUTH with the given password."),
				"select":     Fn([]string{"int database"}, "bool", "SELECT a logical database."),
				"get":        Fn([]string{"string key"}, "any", "GET a string value or null; raises on non-UTF-8 data."),
				"getBytes":   Fn([]string{"string key"}, "?bytes", "GET a value as raw bytes, or null for a missing key."),
				"set":        Fn([]string{"string key", "string value"}, "bool", "SET a string value."),
				"del":        Fn([]string{"string key"}, "int", "DEL a key; returns the count."),
				"exists":     Fn([]string{"string key"}, "bool", "EXISTS check."),
				"expire":     Fn([]string{"string key", "int seconds"}, "bool", "EXPIRE the key."),
				"incr":       Fn([]string{"string key"}, "int", "INCR the integer at key."),
				"ttl":        Fn([]string{"string key"}, "int", "TTL in seconds."),
				"lpush":      Fn([]string{"string key", "string value"}, "int", "LPUSH."),
				"rpush":      Fn([]string{"string key", "string value"}, "int", "RPUSH."),
				"lpop":       Fn([]string{"string key"}, "any", "LPOP."),
				"rpop":       Fn([]string{"string key"}, "any", "RPOP."),
				"lrange":     Fn([]string{"string key", "int start", "int stop"}, "list<any>", "LRANGE."),
				"sadd":       Fn([]string{"string key", "string member"}, "int", "SADD."),
				"srem":       Fn([]string{"string key", "string member"}, "int", "SREM."),
				"sismember":  Fn([]string{"string key", "string member"}, "bool", "SISMEMBER."),
				"smembers":   Fn([]string{"string key"}, "list<any>", "SMEMBERS."),
				"hset":       Fn([]string{"string key", "string field", "string value"}, "int", "HSET."),
				"hget":       Fn([]string{"string key", "string field"}, "any", "HGET."),
				"hdel":       Fn([]string{"string key", "string field"}, "int", "HDEL."),
				"hgetAll":    Fn([]string{"string key"}, "dict<string, any>", "HGETALL."),
				"setex":      Fn([]string{"string key", "int seconds", "string value"}, "bool", "SETEX: set key with expiry in seconds."),
				"eval":       Fn([]string{"string script", "list<string> keys", "list<string> args"}, "any", "EVAL: run a Lua script on the server."),
				"close":      Fn([]string{}, "void", "Closes the connection; safe to call twice."),
				"publish":    Fn([]string{"string channel", "string message"}, "int", "PUBLISH; returns the number of receiving subscribers."),
				"subscribe":  Fn([]string{"string ...channels"}, "Subscription", "Enters pub/sub mode subscribed to the channels; normal commands fail until the Subscription closes."),
				"psubscribe": Fn([]string{"string ...patterns"}, "Subscription", "Enters pub/sub mode subscribed to glob-style channel patterns."),
			},
			"Subscription": {
				"next":         Fn([]string{"int timeoutMs = 0"}, "?dict<string, any>", "Next {channel, pattern, message}; waits up to timeoutMs (0 = indefinitely); null on timeout or with nothing subscribed."),
				"consumeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Calls handler(message) for each message until shouldStop() is true or nothing is subscribed."),
				"subscribe":    Fn([]string{"string ...channels"}, "void", "Adds channels."),
				"psubscribe":   Fn([]string{"string ...patterns"}, "void", "Adds channel patterns."),
				"unsubscribe":  Fn([]string{"string ...channels"}, "void", "Removes channels; all channels when none are given."),
				"punsubscribe": Fn([]string{"string ...patterns"}, "void", "Removes patterns; all patterns when none are given."),
				"count":        Fn([]string{}, "int", "Number of channels plus patterns subscribed."),
				"isClosed":     Fn([]string{}, "bool", "Whether close() has run."),
				"close":        Fn([]string{}, "void", "Unsubscribes from everything and returns the Client to command mode."),
			},
		}}
	}),
	"result": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"ok":  Fn([]string{"T value"}, "Result<T, E>", "A successful result wrapping value."),
			"err": Fn([]string{"E error"}, "Result<T, E>", "A failed result wrapping error."),
		}, Classes: map[string]string{
			"Result": "Either-style success/error container. Pattern-replaces throw/catch flows for expected failure modes.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Result": {
				"isOk":      Fn([]string{}, "bool", "True for ok values."),
				"isErr":     Fn([]string{}, "bool", "True for err values."),
				"unwrap":    Fn([]string{}, "T", "Returns the ok value; throws on err."),
				"unwrapOr":  Fn([]string{"T fallback"}, "T", "Returns the ok value or the fallback."),
				"unwrapErr": Fn([]string{}, "E", "Returns the error; throws on ok."),
			},
		}}
	}),
	"schema": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"validate": Fn([]string{"any value", "dict<string, any> schemaDict"}, "dict<string, any>", "One-shot validation; returns the result dict (valid + errors)."),
		}}
	}),
	"ffi": module(func() ModuleDoc {
		return ModuleDoc{
			Functions: map[string]FunctionDoc{
				"dlopen":      Fn([]string{"string path"}, "ffi.Library", "Opens a shared library at path. Throws PermissionError when the active capability policy does not include the path."),
				"alloc":       Fn([]string{"int n"}, "int", "Allocates n bytes via libc malloc and returns the pointer. Caller must Free."),
				"free":        Fn([]string{"int ptr"}, "void", "Releases memory previously allocated by alloc. NULL-safe."),
				"readBytes":   Fn([]string{"int ptr", "int n"}, "bytes", "Copies n bytes from the C-side buffer at ptr into a fresh Geblang bytes value."),
				"writeBytes":  Fn([]string{"int ptr", "bytes data"}, "void", "Writes data into the C-side buffer at ptr."),
				"readCString": Fn([]string{"int ptr"}, "string", "Reads a null-terminated C string starting at ptr."),
				"cString":     Fn([]string{"string s"}, "int", "Allocates a null-terminated copy of s on the libc heap; returns the pointer. Caller must Free."),
				"errno":       Fn([]string{}, "int", "Returns the value of the C errno variable on the calling thread."),
				"StructOf":    Fn([]string{"list<list<any>> fields"}, "ffi.Struct", "Builds a C struct layout from [name, type] pairs in C declaration order. Field alignment follows standard C rules."),
				"callback":    Fn([]string{"callable fn", "list<int> argTypes", "int retType"}, "int", "Builds a C function pointer that dispatches into fn when C calls it. INT*, UINT*, PTR only in the signature; floats / strings / bytes are not supported. Callbacks live for process lifetime."),
				"sizeOf":      Fn([]string{"int elemType"}, "int", "Returns the byte size of the given FFI type code."),
				"writeArray":  Fn([]string{"int ptr", "int elemType", "list<any> values"}, "void", "Packs the typed list into a C-side buffer at ptr. The buffer must be at least values.length() * sizeOf(elemType) bytes."),
				"readArray":   Fn([]string{"int ptr", "int elemType", "int length"}, "list<any>", "Reads length elements of elemType from the C-side buffer at ptr into a Geblang list."),
				"bytesView":   Fn([]string{"int ptr", "int length"}, "bytes", "Zero-copy view of length bytes at ptr as a Geblang bytes value. The bytes ALIAS the C memory; the caller guarantees the buffer outlives every use of the value."),
			},
			Classes: map[string]string{
				"Library": "An opened shared library handle. Construct via ffi.dlopen.",
				"Struct":  "A C struct layout descriptor. Construct via ffi.StructOf. Exposes size, alloc, get, set.",
			},
			ClassMethods: map[string]map[string]FunctionDoc{
				"Library": {
					"symbol":   Fn([]string{"string name", "list<int> argTypes", "int retType"}, "callable", "Resolves a symbol and returns a Geblang callable bound to the C function. Invoking the callable dispatches into C through libffi-style trampolines."),
					"close":    Fn([]string{}, "void", "Releases the library handle. Idempotent."),
					"isClosed": Fn([]string{}, "bool", "True once close() has run."),
				},
				"Struct": {
					"alloc": Fn([]string{}, "int", "Allocates `size` bytes for one struct instance and returns the pointer. Caller frees via ffi.free."),
					"get":   Fn([]string{"int ptr", "string name"}, "any", "Reads the named field from the struct pointed at by ptr."),
					"set":   Fn([]string{"int ptr", "string name", "any value"}, "void", "Writes the named field of the struct pointed at by ptr."),
				},
			},
		}
	}),

	// Stdlib source modules (importable by their full dotted name).
	"cli.color": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"bgBlack":   Fn([]string{"string s"}, "string", "Wraps the string with an ANSI black background (honours NO_COLOR)."),
			"bgBlue":    Fn([]string{"string s"}, "string", "Wraps the string with an ANSI blue background (honours NO_COLOR)."),
			"bgCyan":    Fn([]string{"string s"}, "string", "Wraps the string with an ANSI cyan background (honours NO_COLOR)."),
			"bgGreen":   Fn([]string{"string s"}, "string", "Wraps the string with an ANSI green background (honours NO_COLOR)."),
			"bgMagenta": Fn([]string{"string s"}, "string", "Wraps the string with an ANSI magenta background (honours NO_COLOR)."),
			"bgRed":     Fn([]string{"string s"}, "string", "Wraps the string with an ANSI red background (honours NO_COLOR)."),
			"bgWhite":   Fn([]string{"string s"}, "string", "Wraps the string with an ANSI white background (honours NO_COLOR)."),
			"bgYellow":  Fn([]string{"string s"}, "string", "Wraps the string with an ANSI yellow background (honours NO_COLOR)."),
			"black":     Fn([]string{"string s"}, "string", "Wraps the string in ANSI black styling (honours NO_COLOR)."),
			"blue":      Fn([]string{"string s"}, "string", "Wraps the string in ANSI blue styling (honours NO_COLOR)."),
			"bold":      Fn([]string{"string s"}, "string", "Wraps the string in ANSI bold styling (honours NO_COLOR)."),
			"cyan":      Fn([]string{"string s"}, "string", "Wraps the string in ANSI cyan styling (honours NO_COLOR)."),
			"dim":       Fn([]string{"string s"}, "string", "Wraps the string in ANSI dim styling (honours NO_COLOR)."),
			"green":     Fn([]string{"string s"}, "string", "Wraps the string in ANSI green styling (honours NO_COLOR)."),
			"isEnabled": Fn([]string{}, "bool", "Returns true when color output is currently enabled (NO_COLOR unset or empty)."),
			"italic":    Fn([]string{"string s"}, "string", "Wraps the string in ANSI italic styling (honours NO_COLOR)."),
			"magenta":   Fn([]string{"string s"}, "string", "Wraps the string in ANSI magenta styling (honours NO_COLOR)."),
			"red":       Fn([]string{"string s"}, "string", "Wraps the string in ANSI red styling (honours NO_COLOR)."),
			"underline": Fn([]string{"string s"}, "string", "Wraps the string in ANSI underline styling (honours NO_COLOR)."),
			"white":     Fn([]string{"string s"}, "string", "Wraps the string in ANSI white styling (honours NO_COLOR)."),
			"yellow":    Fn([]string{"string s"}, "string", "Wraps the string in ANSI yellow styling (honours NO_COLOR)."),
		}}
	}),
	"cli.command": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"newCommand": Fn([]string{"string name", "string description"}, "Command", "Creates a command builder with a name and human-readable description."),
			"newOption":  Fn([]string{"string name", "string kind"}, "Option", "Creates a command option builder for the given long name and type."),
		}, Classes: map[string]string{
			"Command": "Describes a command with options, parsing, help text, and required-argument validation.",
			"Option":  "Describes a typed command-line option and converts it to cli.parseArgs schema data.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Command": {
				"help":          Fn([]string{}, "string", "Returns formatted help text."),
				"option":        Fn([]string{"Option option"}, "Command", "Adds an option to the command and returns the builder."),
				"parse":         Fn([]string{"list<string> argv"}, "dict<string, any>", "Parses argv and returns the parsed values."),
				"requireParsed": Fn([]string{"list<string> argv"}, "dict<string, any>", "Parses argv, exiting with usage on error."),
				"schema":        Fn([]string{}, "dict<string, any>", "Returns the parser schema for this builder."),
			},
			"Option": {
				"min":      Fn([]string{"any value"}, "Option", "Sets an inclusive numeric minimum."),
				"max":      Fn([]string{"any value"}, "Option", "Sets an inclusive numeric maximum."),
				"choices":  Fn([]string{"list<any> values"}, "Option", "Restricts the parsed value to permitted choices."),
				"validate": Fn([]string{"callable validator"}, "Option", "Adds a validator returning null or an error message."),
				"default":  Fn([]string{"any value"}, "Option", "Sets the option default and returns the builder."),
				"help":     Fn([]string{"string text"}, "Option", "Returns formatted help text."),
				"required": Fn([]string{}, "Option", "Marks the option required and returns the builder."),
				"short":    Fn([]string{"string name"}, "Option", "Sets the option short name and returns the builder."),
				"toSchema": Fn([]string{}, "dict<string, any>", "Returns the option as parser schema data."),
			},
		}}
	}),
	"async.rate": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"debounce": Fn([]string{"func fn", "int ms"}, "func", "Returns a wrapper that delays invocation until `ms` milliseconds have passed since the last call."),
			"throttle": Fn([]string{"func fn", "int ms"}, "func", "Returns a wrapper that invokes `fn` at most once per `ms` milliseconds."),
		}}
	}),
	"async.scope": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"scope": Fn([]string{"callable body"}, "any", "Runs the body within a structured-concurrency task scope."),
		}, Classes: map[string]string{
			"TaskGroup": "Structured-concurrency group that spawns and joins tasks.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"TaskGroup": {
				"cancel": Fn([]string{}, "void", "Cancels the operation."),
				"spawn":  Fn([]string{"callable fn"}, "any", "Spawns a task in the group."),
			},
		}}
	}),
	"async.tasks": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"map":      Fn([]string{"list<any> items", "callable fn", "?dict<string, any> opts = null"}, "list<any>", "Runs fn over each item concurrently, results in input order; opts.concurrency caps parallelism (default unbounded); fail-fast."),
			"forEach":  Fn([]string{"list<any> items", "callable fn", "?dict<string, any> opts = null"}, "void", "Like map, but for side effects; returns null."),
			"retry":    Fn([]string{"callable fn", "?dict<string, any> opts = null"}, "any", "Calls fn with exponential-backoff retry (opts: attempts, delayMs, factor, maxDelayMs, jitter, retryIf)."),
			"resolve":  Fn([]string{"any value"}, "any", "Waits for a task, and for a task it returns, giving the final value; any other value comes back unchanged."),
			"settle":   Fn([]string{"list<any> tasks"}, "list<any>", "Awaits every task without fail-fast; per task {ok, value} or {ok, error}."),
			"any":      Fn([]string{"list<any> tasks"}, "any", "Returns the first task, in list order, that succeeds; throws if all fail."),
			"parallel": Fn([]string{"any fns"}, "any", "Runs a list or dict of zero-arg callables concurrently; list gives ordered results, dict gives a same-keyed result dict."),
		}}
	}),
	"async.stream": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"csvReader":  Fn([]string{"any source"}, "Task<any>", "Creates a CSV streaming reader asynchronously."),
			"csvStream":  Fn([]string{"any source", "any handler"}, "Task<int>", "Streams CSV rows from a source through a handler asynchronously."),
			"jsonReader": Fn([]string{"any source"}, "Task<any>", "Creates a JSON streaming reader asynchronously."),
			"jsonStream": Fn([]string{"any source", "any handler"}, "Task<int>", "Streams JSON values from a source through a handler asynchronously."),
			"xmlReader":  Fn([]string{"any source"}, "Task<any>", "Creates an XML streaming reader asynchronously."),
			"xmlStream":  Fn([]string{"any source", "any handler"}, "Task<int>", "Streams XML values from a source through a handler asynchronously."),
			"yamlReader": Fn([]string{"any source"}, "Task<any>", "Creates a YAML streaming reader asynchronously."),
			"yamlStream": Fn([]string{"any source", "any handler"}, "Task<int>", "Streams YAML values from a source through a handler asynchronously."),
		}}
	}),
	"mcp": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"server":       Fn([]string{"dict<string, any> opts"}, "Server", "An MCP server; opts: name (required), version, title, instructions, ttlMs, cacheScope (1.51.0)."),
			"connectTo":    Fn([]string{"Server server", "dict<string, any> opts = {}"}, "Client", "A client connected to server in this process through JSON, for tests; opts.protocolVersion is \"auto\", \"2026-07-28\" or \"2025-11-25\" (1.51.0)."),
			"connect":      Fn([]string{"dict<string, any> opts"}, "Client", "A client for a server: {command, args, cwd, env, onStderr} runs it as a child process over stdio; {url, token, headers} speaks Streamable HTTP; name, version and protocolVersion as for connectTo (1.51.0)."),
			"connectWith":  Fn([]string{"Transport transport", "dict<string, any> opts = {}"}, "Client", "A client over a custom Transport (1.51.0)."),
			"result":       Fn([]string{"list<dict<string, any>> content", "dict<string, any> opts = {}"}, "ToolResult", "A tool result with explicit content blocks; opts: structuredContent, isError (1.51.0)."),
			"text":         Fn([]string{"string value"}, "dict<string, any>", "A text content block (1.51.0)."),
			"image":        Fn([]string{"bytes data", "string mimeType"}, "dict<string, any>", "An image content block, base64-encoded (1.51.0)."),
			"resourceLink": Fn([]string{"string uri", "string name", "dict<string, any> opts = {}"}, "dict<string, any>", "A resource_link content block; opts: title, description, mimeType (1.51.0)."),
		}, Classes: mcpClasses, ClassMethods: mcpClassMethods}
	}),
	"mcp.server": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"Server":     mcpClasses["Server"],
			"ToolResult": mcpClasses["ToolResult"],
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Server":     mcpClassMethods["Server"],
			"ToolResult": mcpClassMethods["ToolResult"],
		}}
	}),
	"mcp.session": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"Context": mcpClasses["Context"],
			"Session": mcpClasses["Session"],
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Context": mcpClassMethods["Context"],
			"Session": mcpClassMethods["Session"],
		}}
	}),
	"mcp.streamable": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"handler": Fn([]string{"func handle", "dict<string, any> opts = {}"}, "func", "A Streamable HTTP request handler around handle(message, session, emit); see Server.httpHandler for opts (1.51.0)."),
		}}
	}),
	"mcp.transports": module(func() ModuleDoc {
		transportMethods := func(closeDoc string) map[string]FunctionDoc {
			return map[string]FunctionDoc{
				"send":  Fn([]string{"dict<string, any> message", "?func(dict<string, any>): void onNotification"}, "?dict<string, any>", "Sends one message and returns the response, or null for a notification; onNotification receives the request's notifications."),
				"close": Fn([]string{}, "void", closeDoc),
			}
		}
		return ModuleDoc{Classes: map[string]string{
			"StdioTransport": "Runs a server as a child process (command, args, opts with cwd, env and onStderr) and speaks newline-delimited JSON-RPC over its stdin and stdout.",
			"HttpTransport":  "Speaks Streamable HTTP to a url (opts: token, headers), reading SSE notifications as they arrive.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"StdioTransport": transportMethods("Closes the server's stdin and waits for it to exit."),
			"HttpTransport":  transportMethods("Ends a legacy session."),
		}}
	}),
	"mcp.stdio": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"serve": Fn([]string{"func handler", "dict<string, any> opts = {}"}, "void", "Serves newline-delimited JSON-RPC to handler(message, session, emit) until the input ends; opts: input, output (default stdin/stdout). Requests run concurrently; with the default output the program's stdout goes to stderr (1.51.0)."),
		}}
	}),
	"mcp.client": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"Client":          mcpClasses["Client"],
			"MemoryTransport": "A Transport that runs a server in this process through JSON; see mcp.connectTo.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Client": mcpClassMethods["Client"],
			"MemoryTransport": {
				"send":  Fn([]string{"dict<string, any> message", "?func(dict<string, any>): void onNotification"}, "?dict<string, any>", "Sends one message and returns the response, or null for a notification."),
				"close": Fn([]string{}, "void", "Does nothing; an in-process server needs no shutdown."),
			},
		}}
	}),
	"mcp.uritemplate": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"UriTemplate": "A URI template of {name} (one segment) and {+name} (may contain /) variables.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"UriTemplate": {
				"match": Fn([]string{"string uri"}, "?dict<string, string>", "The decoded variables in uri, or null when it does not match."),
			},
		}}
	}),
	"mcp.protocol": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"McpError": mcpClasses["McpError"],
		}}
	}),
	"llm.agent": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"tools": Fn([]string{"list<any> entries"}, "list<dict<string, any>>", "Tool definitions from functions and tool dicts; see llm.tools."),
		}, Classes: map[string]string{
			"Conversation": "A conversation that runs tools; see llm.conversation.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Conversation": conversationMethods,
		}}
	}),
	"llm.scripted": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"textTurn": Fn([]string{"string text", "dict<string, any> opts = {}"}, "dict<string, any>", "A scripted text reply; see llm.textTurn."),
			"toolTurn": Fn([]string{"string name", "dict<string, any> arguments", "dict<string, any> opts = {}"}, "dict<string, any>", "A scripted tool-calling reply; see llm.toolTurn.").Or("list<dict<string, any>> calls", "dict<string, any> opts = {}"),
		}, Classes: map[string]string{
			"FakeClient": "A scripted Client for tests; see llm.fake.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"FakeClient": fakeClientMethods,
		}}
	}),
	"llm.anthropic": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "AnthropicClient", "Connects using the given options and returns a client."),
		}, Classes: map[string]string{
			"AnthropicClient": "Client for the Anthropic LLM API.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"AnthropicClient": {
				"countTokens":   Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "int", "Returns the exact input token count for a chat request (count_tokens)."),
				"submitBatch":   Fn([]string{"list<dict<string, any>> requests"}, "dict<string, any>", "Submits {id, messages, opts} requests as a Message Batch, each translated like chat; returns the batch status."),
				"batchStatus":   Fn([]string{"string id"}, "dict<string, any>", "Returns a batch's {id, status, counts, createdAt, endedAt, expiresAt}."),
				"cancelBatch":   Fn([]string{"string id"}, "dict<string, any>", "Cancels a batch and returns its status."),
				"batchResults":  Fn([]string{"string id"}, "list<dict<string, any>>", "Returns an ended batch's results as [{id, status, result | error}], results in chat's shape."),
				"uploadFile":    Fn([]string{"bytes data", "string filename", "string mimeType", "dict<string, any> opts = {}"}, "dict<string, any>", "Uploads a file for use in messages; opts.expiresInSeconds sets an expiry. Returns its metadata."),
				"fileInfo":      Fn([]string{"string id"}, "dict<string, any>", "Returns a file's {id, filename, mimeType, sizeBytes, createdAt, expiresAt, downloadable}."),
				"listFiles":     Fn([]string{}, "list<dict<string, any>>", "Lists every uploaded file's metadata, following pages."),
				"deleteFile":    Fn([]string{"string id"}, "void", "Deletes a file."),
				"downloadFile":  Fn([]string{"string id"}, "bytes", "Downloads a file the API created, such as code execution output."),
				"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with each typed event; returns the same result as chat."),
				"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Returns an embedding for the text."),
				"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Generates an image from a prompt and returns the response."),
				"post":          Fn([]string{"string path", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends a POST request with retries and returns the parsed response. callOpts may set headers and timeoutMs."),
				"models":        Fn([]string{}, "list<dict<string, any>>", "Lists the models available to the account."),
				"embedBatch":    Fn([]string{"list<string> texts", "dict<string, any> opts"}, "dict<string, any>", "Throws; Anthropic has no embeddings API."),
				"get":           Fn([]string{"string path"}, "dict<string, any>", "Sends a GET request and returns the response."),
				"runMessages":   Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a message exchange and returns the response."),
			},
		}}
	}),
	"llm.bedrock": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "BedrockClient", "Connects using the given options and returns a client."),
		}, Classes: map[string]string{
			"BedrockClient": "Client for the AWS Bedrock LLM API.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"BedrockClient": {
				"analyzeImage":           Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"chat":                   Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":             Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with each typed event; returns the same result as chat."),
				"embed":                  Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Returns an embedding for the text."),
				"embedCohere":            Fn([]string{"string text", "string model", "dict<string, any> opts"}, "dict<string, any>", "Returns a Cohere embedding for the text."),
				"embedTitan":             Fn([]string{"string text", "string model"}, "dict<string, any>", "Returns a Titan embedding for the text."),
				"generateImage":          Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Generates an image from a prompt and returns the response."),
				"generateImageStability": Fn([]string{"string prompt", "string model", "dict<string, any> opts"}, "dict<string, any>", "Generates an image with a Stability model."),
				"generateImageTitan":     Fn([]string{"string prompt", "string model", "dict<string, any> opts"}, "dict<string, any>", "Generates an image with a Titan model."),
				"invoke":                 Fn([]string{"string model", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Invokes the model with retries and returns the response. callOpts may set headers (signed) and timeoutMs."),
				"request":                Fn([]string{"string method", "string path", "string body", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends a signed request with retries and returns the response. callOpts may set headers (signed) and timeoutMs."),
				"models":                 Fn([]string{}, "list<dict<string, any>>", "Lists the foundation models available in the region (bare model ids)."),
				"embedBatch":             Fn([]string{"list<string> texts", "dict<string, any> opts"}, "dict<string, any>", "Embeds several texts (one call per text); returns {vectors, model, usage}."),
				"controlRequest":         Fn([]string{"string method", "string path", "string query = \"\""}, "dict<string, any>", "Sends a signed request to the bedrock control plane."),
				"runMessages":            Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat through InvokeModel in the Anthropic Messages schema (Claude models)."),
				"runConverse":            Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat through the Converse API (any Bedrock chat model)."),
				"countTokens":            Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "int", "Returns the exact input token count for a Claude chat request (Bedrock CountTokens)."),
				"inferenceProfiles":      Fn([]string{}, "list<dict<string, any>>", "Lists inference profiles as {id, name, arn, type, status, models}; current models are called by profile id."),
			},
		}}
	}),
	"llm.openai": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "OpenaiClient", "Connects using the given options and returns a client."),
		}, Classes: map[string]string{
			"OpenaiClient": "Client for the OpenAI LLM API.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"OpenaiClient": {
				"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with each typed event; returns the same result as chat."),
				"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Returns an embedding for the text."),
				"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Generates an image from a prompt and returns the response."),
				"post":          Fn([]string{"string path", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends a POST request with retries and returns the parsed response. callOpts may set headers and timeoutMs."),
				"models":        Fn([]string{}, "list<dict<string, any>>", "Lists the models available to the account."),
				"embedBatch":    Fn([]string{"list<string> texts", "dict<string, any> opts"}, "dict<string, any>", "Embeds several texts in one call; returns {vectors, model, usage}."),
				"get":           Fn([]string{"string path"}, "dict<string, any>", "Sends a GET request and returns the response."),
			},
		}}
	}),
	"llm.azure": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "AzureClient", "Connects to an Azure OpenAI resource (v1 API, or deployment paths with opts.apiVersion) and returns a client (1.51.0)."),
		}, Classes: map[string]string{
			"AzureClient": "Client for Azure OpenAI; the OpenaiClient surface with Azure URLs and api-key or Entra ID token auth.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"AzureClient": {
				"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with typed events; returns the assembled result."),
				"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Returns an embedding for the text; opts.model is the deployment name."),
				"embedBatch":    Fn([]string{"list<string> texts", "dict<string, any> opts"}, "dict<string, any>", "Embeds several texts in one call; returns {vectors, model, usage}."),
				"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Generates an image from a prompt and returns the response."),
				"models":        Fn([]string{}, "list<dict<string, any>>", "Lists the models available to the resource."),
				"post":          Fn([]string{"string path", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends a POST request with retries and returns the parsed response. callOpts may set headers and timeoutMs."),
				"get":           Fn([]string{"string path"}, "dict<string, any>", "Sends a GET request and returns the response."),
			},
		}}
	}),
	"llm.gemini": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "GeminiClient", "Connects to the Gemini API with opts.apiKey, GEMINI_API_KEY or GOOGLE_API_KEY and returns a client (1.51.0)."),
		}, Classes: map[string]string{
			"GeminiClient": "Client for the Gemini API (generateContent, embeddings, models).",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"GeminiClient": {
				"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with typed events; returns the assembled result."),
				"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Returns an embedding for the text; opts may set taskType and dimensions."),
				"embedBatch":    Fn([]string{"list<string> texts", "dict<string, any> opts"}, "dict<string, any>", "Embeds several texts in one call; returns {vectors, model, usage}."),
				"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Throws; image generation is not supported."),
				"models":        Fn([]string{}, "list<dict<string, any>>", "Lists models with contextWindow and maxOutputTokens, following pages."),
				"post":          Fn([]string{"string path", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends a POST request with retries and returns the parsed response. callOpts may set headers and timeoutMs."),
				"get":           Fn([]string{"string path"}, "dict<string, any>", "Sends a GET request and returns the response."),
			},
		}}
	}),
	"llm.vertex": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "VertexClient", "Connects to Vertex AI with Application Default Credentials and returns a client (1.51.0)."),
		}, Classes: map[string]string{
			"VertexClient": "Client for Google Vertex AI: Claude models via rawPredict, other models via generateContent.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"VertexClient": {
				"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Runs a chat completion and returns the response."),
				"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Streams a chat completion, invoking callback with each text delta and opts.onEvent with typed events; returns the assembled result."),
				"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Analyzes an image with a prompt and returns the response."),
				"countTokens":   Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "int", "Returns the exact input token count for a Claude chat request."),
				"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Throws; use the gemini provider for embeddings."),
				"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Throws; image generation is not supported."),
				"post":          Fn([]string{"string url", "dict<string, any> payload", "dict<string, any> callOpts = {}"}, "dict<string, any>", "Sends an authenticated POST with retries and returns the parsed response. callOpts may set headers and timeoutMs."),
			},
		}}
	}),
	"messaging.kafka": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "KafkaQueue", "Connects using the given options and returns a client."),
			"topic":   Fn([]string{"dict<string, any> opts"}, "KafkaTopic", "Connects to a topic using the given options."),
		}, Classes: map[string]string{
			"KafkaQueue": "Kafka-backed work queue.",
			"KafkaTopic": "Kafka-backed publish/subscribe topic.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"KafkaQueue": {
				"consumeUntil":  Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"ack":           Fn([]string{"any messageId"}, "void", "Acknowledges a received message by id."),
				"nack":          Fn([]string{"any message", "bool requeue = true"}, "void", "Rejects a message: requeue false commits past it; requeue true raises NotSupportedError."),
				"settledHandle": Fn([]string{}, "any", "Returns the handle the last ack or nack settled, or null."),
				"clearSettled":  Fn([]string{}, "void", "Forgets the last settled handle; consume loops call it before each message."),
				"close":         Fn([]string{}, "void", "Closes the connection and releases resources."),
				"consume":       Fn([]string{"callable handler"}, "void", "Consumes messages with a handler."),
				"publish":       Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"receive":       Fn([]string{"int timeoutMs"}, "?dict<string, any>", "Receives the next message, or null on timeout."),
			},
			"KafkaTopic": {
				"subscribeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"close":          Fn([]string{}, "void", "Closes the connection and releases resources."),
				"publish":        Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"subscribe":      Fn([]string{"callable handler"}, "void", "Subscribes a handler to incoming messages."),
			},
		}}
	}),
	"messaging.rabbitmq": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "RabbitQueue", "Connects using the given options and returns a client."),
			"topic":   Fn([]string{"dict<string, any> opts"}, "RabbitTopic", "Connects to a topic using the given options."),
		}, Classes: map[string]string{
			"RabbitQueue": "RabbitMQ-backed work queue.",
			"RabbitTopic": "RabbitMQ-backed publish/subscribe topic.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"RabbitQueue": {
				"consumeUntil":  Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"ack":           Fn([]string{"any messageId"}, "void", "Acknowledges a received message by id."),
				"nack":          Fn([]string{"any message", "bool requeue = true"}, "void", "Rejects a message: requeue true redelivers it; false dead-letters it when the queue has a dead-letter exchange, else drops it."),
				"settledHandle": Fn([]string{}, "any", "Returns the handle the last ack or nack settled, or null."),
				"clearSettled":  Fn([]string{}, "void", "Forgets the last settled handle; consume loops call it before each message."),
				"close":         Fn([]string{}, "void", "Closes the connection and releases resources."),
				"consume":       Fn([]string{"callable handler"}, "void", "Consumes messages with a handler."),
				"publish":       Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"receive":       Fn([]string{"int timeoutMs"}, "?dict<string, any>", "Receives the next message, or null on timeout."),
			},
			"RabbitTopic": {
				"subscribeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"close":          Fn([]string{}, "void", "Closes the connection and releases resources."),
				"publish":        Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"subscribe":      Fn([]string{"callable handler"}, "void", "Subscribes a handler to incoming messages."),
			},
		}}
	}),
	"messaging.managed": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"consume": Fn([]string{"any queue", "callable handler", "callable shouldStop", "?callable interrupt = null"}, "void", "Owns a serial reader, dispatches before acknowledgement, joins and closes on cooperative stop."),
			"requeue": Fn([]string{"any queue", "dict<string, any> message"}, "void", "Nacks message with requeue, ignoring a failed or unsupported nack."),
			"handle":  Fn([]string{"any queue", "callable handler", "dict<string, any> message"}, "void", "Runs handler on one message, then acks it unless the handler already acked or nacked it; a throwing handler's message is requeued."),
		}}
	}),
	"messaging.sns": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "SnsTopic", "Connects using the given options and returns a client."),
		}, Classes: map[string]string{
			"SnsTopic": "AWS SNS publish/subscribe topic.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"SnsTopic": {
				"subscribeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"close":          Fn([]string{}, "void", "Closes the connection and releases resources."),
				"publish":        Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"request":        Fn([]string{"string method", "string params"}, "http.Response", "Sends a request and returns the response."),
				"subscribe":      Fn([]string{"callable handler"}, "void", "Subscribes a handler to incoming messages."),
			},
		}}
	}),
	"messaging.sqs": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "SqsQueue", "Connects using the given options and returns a client."),
		}, Classes: map[string]string{
			"SqsQueue": "AWS SQS-backed work queue.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"SqsQueue": {
				"consumeUntil":  Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"ack":           Fn([]string{"any messageId"}, "void", "Acknowledges a received message by id."),
				"nack":          Fn([]string{"any message", "bool requeue = true"}, "void", "Rejects a message: requeue true makes it visible again at once; false deletes it."),
				"settledHandle": Fn([]string{}, "any", "Returns the handle the last ack or nack settled, or null."),
				"clearSettled":  Fn([]string{}, "void", "Forgets the last settled handle; consume loops call it before each message."),
				"close":         Fn([]string{}, "void", "Closes the connection and releases resources."),
				"consume":       Fn([]string{"callable handler"}, "void", "Consumes messages with a handler."),
				"publish":       Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"receive":       Fn([]string{"int timeoutMs"}, "?dict<string, any>", "Receives the next message, or null on timeout."),
				"request":       Fn([]string{"string method", "string params", "int timeoutMs = 30000"}, "http.Response", "Sends a request and returns the response; timeoutMs bounds the wait."),
			},
		}}
	}),
	"messaging.stomp": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"connect": Fn([]string{"dict<string, any> opts"}, "StompQueue", "Connects using the given options and returns a client. timeoutMs (default 30000) bounds connecting and reading a frame; maxFrameBytes (default 16 MiB) caps a frame. Unknown keys raise ValueError."),
			"topic":   Fn([]string{"dict<string, any> opts"}, "StompTopic", "Connects to a topic using the given options; unknown keys raise ValueError."),
		}, Classes: map[string]string{
			"StompQueue": "STOMP-backed work queue.",
			"StompTopic": "STOMP-backed publish/subscribe topic.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"StompQueue": {
				"consumeUntil":  Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"ack":           Fn([]string{"any messageId"}, "void", "Acknowledges a received message by id."),
				"nack":          Fn([]string{"any message", "bool requeue = true"}, "void", "Sends NACK; requeue false adds requeue:false, honoured by RabbitMQ; other brokers apply their redelivery policy."),
				"settledHandle": Fn([]string{}, "any", "Returns the handle the last ack or nack settled, or null."),
				"clearSettled":  Fn([]string{}, "void", "Forgets the last settled handle; consume loops call it before each message."),
				"close":         Fn([]string{}, "void", "Closes the connection and releases resources."),
				"consume":       Fn([]string{"callable handler"}, "void", "Consumes messages with a handler."),
				"publish":       Fn([]string{"any payload"}, "void", "Publishes a payload with a random message id."),
				"publishWithId": Fn([]string{"any payload", "string messageId"}, "void", "Publishes a payload with the given message id, which received messages report as id; ValueError if it is empty or contains a newline, colon or backslash."),
				"receive":       Fn([]string{"int timeoutMs"}, "?dict<string, any>", "Receives the next message, or null on timeout."),
			},
			"StompTopic": {
				"subscribeUntil": Fn([]string{"callable handler", "callable shouldStop"}, "void", "Runs managed serial dispatch until cooperative stop, then closes after acknowledgement."),
				"close":          Fn([]string{}, "void", "Closes the connection and releases resources."),
				"publish":        Fn([]string{"any payload"}, "void", "Publishes a payload."),
				"subscribe":      Fn([]string{"callable handler"}, "void", "Subscribes a handler to incoming messages."),
			},
		}}
	}),
	"schema.validator": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"of":       Fn([]string{"dict<string, any> schemaDict"}, "Validator", "Returns a Validator wrapping the given schema dict."),
			"validate": Fn([]string{"any value", "dict<string, any> schemaDict"}, "dict<string, any>", "Validates value directly and returns the result dict {valid, errors}."),
		}, Classes: map[string]string{
			"Validator": "Holds a schema definition and validates values against it.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Validator": {
				"errors":      Fn([]string{"any value"}, "list<string>", "Returns the list of error strings for a failed validation, or empty list."),
				"fieldErrors": Fn([]string{"any value", "string field"}, "list<string>", "Returns errors for a specific dotted-path prefix (e.g. \"$.name\")."),
				"isValid":     Fn([]string{"any value"}, "bool", "Returns true when value passes validation."),
				"validate":    Fn([]string{"any value"}, "dict<string, any>", "Validates value and returns a Result."),
			},
		}}
	}),
	"testing.assertions": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"contains":   Fn([]string{"string text", "string needle"}, "bool", "Returns true when text contains needle."),
			"endsWith":   Fn([]string{"string text", "string suffix"}, "bool", "Returns true when text ends with suffix."),
			"isBlank":    Fn([]string{"string text"}, "bool", "Returns true when text is empty after trimming whitespace."),
			"startsWith": Fn([]string{"string text", "string prefix"}, "bool", "Returns true when text starts with prefix."),
		}}
	}),
	"time.scheduler": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"setInterval": Fn([]string{"int ms", "func fn"}, "Ticker", "Helper: run `fn` every `ms` milliseconds."),
			"setTimeout":  Fn([]string{"int ms", "func fn"}, "Timer", "Helper: run `fn` once after `ms` milliseconds."),
		}, Classes: map[string]string{
			"Interval": "Convenience: like `Ticker(ms, fn)` but also runs `fn` once immediately, before starting the interval timer.",
			"Ticker":   "A repeating ticker that runs `fn` every `ms` milliseconds.",
			"Timer":    "A one-shot timer that runs `fn` once after `ms` milliseconds.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Interval": {
				"stop":  Fn([]string{}, "void", "Stops the interval."),
				"ticks": Fn([]string{}, "int", "Returns how many times the callback has run."),
				"wait":  Fn([]string{}, "Task<any>", "Returns a task that resolves when the operation completes."),
			},
			"Ticker": {
				"stop":  Fn([]string{}, "void", "Stops the ticker."),
				"ticks": Fn([]string{}, "int", "How many times the callback has run so far."),
				"wait":  Fn([]string{}, "Task<any>", "Returns a Task that resolves once the ticker is stopped."),
			},
			"Timer": {
				"cancel":  Fn([]string{}, "void", "Cancels the timer."),
				"didFire": Fn([]string{}, "bool", "True once the callback has run (false if cancelled before firing)."),
				"wait":    Fn([]string{}, "Task<any>", "Returns a Task that resolves once the timer fires or is cancelled."),
			},
		}}
	}),
	"time.stopwatch": module(func() ModuleDoc {
		return ModuleDoc{Classes: map[string]string{
			"Stopwatch": "A monotonic stopwatch for measuring elapsed durations.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Stopwatch": {
				"elapsed":      Fn([]string{}, "int", "Milliseconds since creation or the last `reset()`."),
				"elapsedFloat": Fn([]string{}, "float", "Fractional seconds since creation or the last `reset()`."),
				"lap":          Fn([]string{}, "int", "Milliseconds since the previous lap (or creation), advancing the lap marker."),
				"reset":        Fn([]string{}, "void", "Restarts the stopwatch from zero."),
			},
		}}
	}),
	"clib.loader": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"guard": Fn([]string{}, "sync.Mutex", "Internal to the clib.* bindings: returns a new Mutex for serialising calls on a non-thread-safe native handle."),
			"load":  Fn([]string{"string name", "list<string> candidates"}, "ffi.Library", "Internal to the clib.* bindings: opens the first loadable candidate path, cached per library name."),
		}}
	}),
	"http.server": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"handle":  Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Handles a request and returns a response."),
			"handler": Fn([]string{"string root"}, "callable", "Returns a request handler serving files under root; symlinks resolving outside root are not served."),
			"main":    Fn([]string{"list<string> args"}, "int", "Program entry point."),
		}}
	}),
	"web.auth": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"clearCsrf":         Fn([]string{"dict<string, any> response"}, "dict<string, any>", "Clears the CSRF cookie."),
			"csrfToken":         Fn([]string{"string secret", "int ttl = 7200", "string binding = \"\""}, "string", "Creates a signed CSRF token that expires after ttl seconds, optionally bound to a session value."),
			"currentUser":       Fn([]string{"any sessionStore", "dict<string, any> request"}, "dict<string, any>", "Loads the current user dictionary from the supplied session store."),
			"isAuthenticated":   Fn([]string{"any sessionStore", "dict<string, any> request"}, "bool", "Returns true when the request has an authenticated user in the supplied session store."),
			"login":             Fn([]string{"any sessionStore", "dict<string, any> response", "dict<string, any> user", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves a user dictionary under a new session id, deleting the request's pre-login session record."),
			"logout":            Fn([]string{"any sessionStore", "dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the current session record and clears its cookie, so the next save starts a new session id."),
			"requireAuth":       Fn([]string{"any sessionStore"}, "callable", "Returns middleware that requires any authenticated user."),
			"requireLogin":      Fn([]string{"any sessionStore", "string loginPath"}, "callable", "Returns middleware that redirects anonymous users to the supplied login path."),
			"requirePermission": Fn([]string{"any sessionStore", "string permission"}, "callable", "Returns middleware that requires an authenticated user with the supplied permission."),
			"requireRole":       Fn([]string{"any sessionStore", "string role"}, "callable", "Returns middleware that requires an authenticated user with the supplied role."),
			"userHasPermission": Fn([]string{"dict<string, any> user", "string permission"}, "bool", "Returns true when a user dictionary contains a permission or permissions list entry."),
			"userHasRole":       Fn([]string{"dict<string, any> user", "string role"}, "bool", "Returns true when a user dictionary contains a role or roles list entry."),
			"verifyCsrf":        Fn([]string{"dict<string, any> request", "string secret", "string cookieName = \"geb_csrf\"", "string binding = \"\""}, "bool", "Verifies an unexpired CSRF cookie against a submitted header or form token and the binding it was issued for."),
			"withCsrf":          Fn([]string{"dict<string, any> response", "string secret", "dict<string, any> options", "int ttl = 7200", "string binding = \"\"", "string token = \"\""}, "dict<string, any>", "Writes a CSRF token cookie to a response; the cookie's Max-Age defaults to ttl. A token from csrfToken is stored as given."),
		}, Classes: map[string]string{
			"AuthGuard": "Callable middleware enforcing authentication, role, or permission.",
		}}
	}),
	"web.cache": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"databaseCacheStore": Fn([]string{"any conn", "string table", "int ttl"}, "DatabaseCacheStore", "Creates a database-backed cache store; call install() to create its table."),
			"fileCacheStore":     Fn([]string{"string directory", "int ttl"}, "FileCacheStore", "Creates a file-backed cache store."),
			"memoryCacheStore":   Fn([]string{"int ttl", "int capacity = 10000"}, "MemoryCacheStore", "Creates an in-process (in-memory) cache store holding at most capacity entries (0 = unlimited)."),
			"redisCacheStore":    Fn([]string{"any client", "string prefix", "int ttl"}, "RedisCacheStore", "Creates a Redis-backed cache store."),
		}, Classes: map[string]string{
			"DatabaseCacheStore": "Cache store backed by a database table with cache_key, data, and expiry columns.",
			"FileCacheStore":     "Cache store backed by JSON files in a directory.",
			"MemoryCacheStore":   "Shared memory cache. Constructor: MemoryCacheStore(ttl, capacity = 10000); positive capacity enables LRU eviction and expiry reclamation, 0 is unlimited. Values are isolated JSON snapshots.",
			"RedisCacheStore":    "Cache store backed by Redis keys with JSON payloads and TTL expiry.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"DatabaseCacheStore": {
				"delete":  Fn([]string{"string name"}, "bool", "Removes the entry for the key."),
				"get":     Fn([]string{"string name"}, "any", "Returns the stored value for the key, or null when absent."),
				"has":     Fn([]string{"string name"}, "bool", "Reports whether the key is present."),
				"install": Fn([]string{}, "DatabaseCacheStore", "Creates the backing table if absent and returns the store."),
				"set":     Fn([]string{"string name", "any value"}, "bool", "Stores a value under the key."),
			},
			"FileCacheStore": {
				"delete": Fn([]string{"string name"}, "bool", "Removes the entry for the key."),
				"get":    Fn([]string{"string name"}, "any", "Returns the stored value for the key, or null when absent."),
				"has":    Fn([]string{"string name"}, "bool", "Reports whether the key is present."),
				"path":   Fn([]string{"string name"}, "string", "Returns the on-disk path for the entry."),
				"set":    Fn([]string{"string name", "any value"}, "bool", "Stores a value under the key."),
			},
			"MemoryCacheStore": {
				"delete": Fn([]string{"string name"}, "bool", "Removes the entry for the key."),
				"get":    Fn([]string{"string name"}, "any", "Returns the stored value for the key, or null when absent."),
				"has":    Fn([]string{"string name"}, "bool", "Reports whether the key is present."),
				"set":    Fn([]string{"string name", "any value"}, "bool", "Stores a value under the key."),
			},
			"RedisCacheStore": {
				"delete":       Fn([]string{"string name"}, "bool", "Removes the entry for the key."),
				"get":          Fn([]string{"string name"}, "any", "Returns the stored value for the key, or null when absent."),
				"has":          Fn([]string{"string name"}, "bool", "Reports whether the key is present."),
				"key":          Fn([]string{"string name"}, "string", "Returns the backend key for the entry."),
				"set":          Fn([]string{"string name", "any value"}, "bool", "Stores a value under the key."),
				"supportsTags": Fn([]string{}, "bool", "Reports that this store provides cross-process (distributed) cache tags."),
				"tagGen":       Fn([]string{"string tag"}, "int", "Returns a tag's current shared generation (0 when never invalidated)."),
				"addTagKey":    Fn([]string{"string tag", "string name"}, "void", "Records a cached key under a tag for later invalidation."),
				"bumpTag":      Fn([]string{"string tag"}, "int", "Invalidates a tag across all instances and returns the number of entries deleted."),
			},
		}}
	}),
	"web.forms": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"bind":              Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Parses URL-encoded form data from a request body."),
			"csrfField":         Fn([]string{"string token"}, "string", "Builds an HTML hidden input for a CSRF token value."),
			"data":              Fn([]string{"dict<string, any> result"}, "dict<string, any>", "Returns parsed form data from a validation result."),
			"fieldErrors":       Fn([]string{"dict<string, any> result", "string field"}, "list<any>", "Returns all validation errors for a field."),
			"firstFieldError":   Fn([]string{"dict<string, any> result", "string field"}, "string", "Returns the first validation error for a field, or an empty string."),
			"hasFieldError":     Fn([]string{"dict<string, any> result", "string field"}, "bool", "Returns true when a field has validation errors."),
			"isValid":           Fn([]string{"dict<string, any> result"}, "bool", "Returns true when a form validation result is valid."),
			"redirectError":     Fn([]string{"any sessionStore", "dict<string, any> request", "string location", "string message", "dict<string, any> options"}, "dict<string, any>", "Creates a redirect response with an error flash message."),
			"redirectSuccess":   Fn([]string{"any sessionStore", "dict<string, any> request", "string location", "string message", "dict<string, any> options"}, "dict<string, any>", "Creates a redirect response with a success flash message."),
			"redirectWithFlash": Fn([]string{"any sessionStore", "dict<string, any> request", "string location", "string category", "string message", "dict<string, any> options"}, "dict<string, any>", "Creates a redirect response with a flash message saved to the session store."),
			"validate":          Fn([]string{"dict<string, any> request", "dict<string, any> rules"}, "dict<string, any>", "Validates request form data and returns a result with valid, errors, and data keys."),
			"verifyCsrf":        Fn([]string{"dict<string, any> request", "string secret", "string cookieName = \"geb_csrf\"", "string binding = \"\""}, "bool", "Returns true when a request passes web.auth CSRF verification."),
			"withCsrf":          Fn([]string{"dict<string, any> response", "string secret", "dict<string, any> options", "int ttl = 7200", "string binding = \"\"", "string token = \"\""}, "dict<string, any>", "Adds a CSRF cookie to a response using web.auth; pass token to store a token already rendered into the form."),
		}}
	}),
	"web.http": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"badRequest":        Fn([]string{"any body"}, "dict<string, any>", "Creates a 400 Bad Request response."),
			"body":              Fn([]string{"dict<string, any> response"}, "any", "Returns the body from a response dictionary, defaulting to an empty string."),
			"context":           Fn([]string{"dict<string, any> request"}, "Context", "Wraps a request dictionary in a Context object."),
			"created":           Fn([]string{"any body"}, "dict<string, any>", "Creates a 201 Created response."),
			"deleteCookie":      Fn([]string{"dict<string, any> response", "string name"}, "dict<string, any>", "Adds an expired Set-Cookie header for the named cookie."),
			"forbidden":         Fn([]string{"any body"}, "dict<string, any>", "Creates a 403 Forbidden response."),
			"hasHeader":         Fn([]string{"dict<string, any> response", "string name"}, "bool", "Returns true when a response header is present using case-insensitive lookup."),
			"header":            Fn([]string{"dict<string, any> response", "string name"}, "string", "Returns the first value of a response header using case-insensitive lookup."),
			"headerValues":      Fn([]string{"dict<string, any> response", "string name"}, "list<string>", "Returns every value of a response header, such as each Set-Cookie line."),
			"headers":           Fn([]string{"dict<string, any> response"}, "dict<string, any>", "Returns response headers, defaulting to an empty dictionary."),
			"html":              Fn([]string{"any body"}, "dict<string, any>", "Creates an HTML response with status 200 and text/html content type."),
			"htmlStatus":        Fn([]string{"any body", "int status"}, "dict<string, any>", "Creates an HTML response with an explicit status code."),
			"jsonCreated":       Fn([]string{"any body"}, "dict<string, any>", "Creates a JSON response with status 201."),
			"jsonError":         Fn([]string{"string message", "int status"}, "dict<string, any>", "Creates a JSON error response with an error message and status code."),
			"jsonResponse":      Fn([]string{"any body"}, "dict<string, any>", "Creates a JSON response with status 200 and application/json content type."),
			"jsonStatus":        Fn([]string{"any body", "int status"}, "dict<string, any>", "Creates a JSON response with an explicit status code."),
			"noContent":         Fn([]string{}, "dict<string, any>", "Creates a 204 No Content response."),
			"normalize":         Fn([]string{"any value"}, "dict<string, any>", "Normalizes strings, null, and response dictionaries into a response dictionary."),
			"notFound":          Fn([]string{"any body"}, "dict<string, any>", "Creates a 404 Not Found response."),
			"redirect":          Fn([]string{"string location"}, "dict<string, any>", "Creates a 302 redirect response with a Location header."),
			"redirectStatus":    Fn([]string{"string location", "int status"}, "dict<string, any>", "Creates a redirect response with an explicit status code."),
			"render":            Fn([]string{"string source", "dict<string, any> data"}, "dict<string, any>", "Renders a template string with data into an HTML response."),
			"request":           Fn([]string{"string method", "string path"}, "dict<string, any>", "Builds a minimal request dictionary with method, path, parsed query parameters, and an empty body."),
			"requestObject":     Fn([]string{"dict<string, any> data"}, "Request", "Wraps a request dictionary in a Request object."),
			"requestWithBody":   Fn([]string{"string method", "string path", "any body"}, "dict<string, any>", "Builds a request dictionary with method, path, parsed query parameters, and body."),
			"response":          Fn([]string{"int status", "any body"}, "dict<string, any>", "Creates a response dictionary with explicit status and body."),
			"responseFrom":      Fn([]string{"dict<string, any> data"}, "Response", "Wraps an existing response dictionary in a Response object."),
			"serveFile":         Fn([]string{"string path", "?dict<string, any> opts = null"}, "dict<string, any>", "Builds a response that streams the file at path with server-handled HEAD, Range, If-None-Match/ETag, If-Modified-Since, and Content-Length; opts.root serves the file only when it resolves inside that directory. A missing file yields 404 at serve time."),
			"responseObject":    Fn([]string{"int status", "any body"}, "Response", "Creates a Response object with status and body."),
			"status":            Fn([]string{"int code"}, "dict<string, any>", "Creates an empty response dictionary with the supplied status code."),
			"statusCode":        Fn([]string{"dict<string, any> response"}, "int", "Returns the status code from a response dictionary, defaulting to 200."),
			"text":              Fn([]string{"any body"}, "dict<string, any>", "Creates a 200 response dictionary with the supplied body."),
			"unauthorized":      Fn([]string{"any body"}, "dict<string, any>", "Creates a 401 Unauthorized response."),
			"validate":          Fn([]string{"dict<string, any> request", "dict<string, any> rules"}, "dict<string, any>", "Validates a request JSON body against schema rules."),
			"validateForm":      Fn([]string{"dict<string, any> request", "dict<string, any> rules"}, "dict<string, any>", "Validates a request form body against schema rules."),
			"withCookie":        Fn([]string{"dict<string, any> response", "string name", "string value"}, "dict<string, any>", "Adds a Set-Cookie header with SameSite=Lax; throws ValueError for an invalid cookie name or value."),
			"withCookieOptions": Fn([]string{"dict<string, any> response", "string name", "string value", "dict<string, any> options"}, "dict<string, any>", "Adds a Set-Cookie header using path, domain, maxAge, sameSite (default Lax), secure, and httpOnly options."),
			"withHeader":        Fn([]string{"dict<string, any> response", "string name", "string value"}, "dict<string, any>", "Adds or replaces a response header, matching names case-insensitively; Set-Cookie adds a cookie, replacing only an earlier cookie of the same name."),
		}, Classes: map[string]string{
			"Context":  "Per-request convenience object combining Request accessors with common response builders.",
			"Request":  "Object wrapper for request dictionaries with query, form, JSON, header, parameter, and cookie helpers.",
			"Response": "Object wrapper for response dictionaries with fluent header and cookie mutation helpers.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Context": {
				"body":         Fn([]string{}, "any", "Returns the body."),
				"cookie":       Fn([]string{"string name"}, "string", "Returns the cookie value, or sets it and returns the wrapper."),
				"cookies":      Fn([]string{}, "dict<string, any>", "Returns all cookies."),
				"form":         Fn([]string{}, "dict<string, any>", "Returns parsed form values."),
				"formValue":    Fn([]string{"string name"}, "string", "Returns a single form field value."),
				"hasHeader":    Fn([]string{"string name"}, "bool", "Reports whether the header is present."),
				"hasParam":     Fn([]string{"string name"}, "bool", "Reports whether the route parameter is present."),
				"header":       Fn([]string{"string name"}, "string", "Returns the header value, or sets it and returns the wrapper."),
				"headerValues": Fn([]string{"string name"}, "list<string>", "Returns every value of the request header, in order."),
				"html":         Fn([]string{"any body"}, "dict<string, any>", "Returns an HTML response."),
				"json":         Fn([]string{"any body"}, "dict<string, any>", "Returns a JSON response."),
				"jsonBody":     Fn([]string{}, "dict<string, any>", "Returns the parsed JSON body."),
				"method":       Fn([]string{}, "string", "Returns the HTTP method."),
				"param":        Fn([]string{"string name"}, "string", "Returns a single route parameter value."),
				"paramDefault": Fn([]string{"string name", "string fallback"}, "string", "Returns a route parameter value or the fallback."),
				"params":       Fn([]string{}, "dict<string, any>", "Returns route parameters."),
				"path":         Fn([]string{}, "string", "Returns the request path."),
				"routePath":    Fn([]string{}, "string", "Returns the path the router matched: no trailing slash, except for /."),
				"rawPath":      Fn([]string{}, "string", "Returns the path as the client sent it, still percent-encoded; falls back to path()."),
				"query":        Fn([]string{}, "dict<string, any>", "Returns parsed query parameters."),
				"queryParam":   Fn([]string{"string name"}, "string", "Returns a single query parameter value."),
				"redirect":     Fn([]string{"string location"}, "dict<string, any>", "Returns a redirect response."),
				"render":       Fn([]string{"string source", "dict<string, any> data"}, "dict<string, any>", "Renders a template into an HTML response."),
				"status":       Fn([]string{"int code"}, "dict<string, any>", "Returns a response with the given status."),
				"text":         Fn([]string{"any body"}, "dict<string, any>", "Returns a plain-text response."),
				"validate":     Fn([]string{"dict<string, any> rules"}, "dict<string, any>", "Validates against the rules and returns the result."),
				"validateForm": Fn([]string{"dict<string, any> rules"}, "dict<string, any>", "Validates the form body against the rules."),
			},
			"Request": {
				"body":         Fn([]string{}, "any", "Returns the body."),
				"cookie":       Fn([]string{"string name"}, "string", "Returns the cookie value, or sets it and returns the wrapper."),
				"cookies":      Fn([]string{}, "dict<string, any>", "Returns all cookies."),
				"form":         Fn([]string{}, "dict<string, any>", "Returns parsed form values."),
				"formValue":    Fn([]string{"string name"}, "string", "Returns a single form field value."),
				"hasHeader":    Fn([]string{"string name"}, "bool", "Reports whether the header is present."),
				"hasParam":     Fn([]string{"string name"}, "bool", "Reports whether the route parameter is present."),
				"header":       Fn([]string{"string name"}, "string", "Returns the header value, or sets it and returns the wrapper."),
				"headerValues": Fn([]string{"string name"}, "list<string>", "Returns every value of the request header, in order."),
				"headers":      Fn([]string{}, "dict<string, any>", "Returns all headers."),
				"jsonBody":     Fn([]string{}, "dict<string, any>", "Returns the parsed JSON body."),
				"method":       Fn([]string{}, "string", "Returns the HTTP method."),
				"param":        Fn([]string{"string name"}, "string", "Returns a single route parameter value."),
				"paramDefault": Fn([]string{"string name", "string fallback"}, "string", "Returns a route parameter value or the fallback."),
				"params":       Fn([]string{}, "dict<string, any>", "Returns route parameters."),
				"path":         Fn([]string{}, "string", "Returns the request path."),
				"routePath":    Fn([]string{}, "string", "Returns the path the router matched: no trailing slash, except for /."),
				"rawPath":      Fn([]string{}, "string", "Returns the path as the client sent it, still percent-encoded; falls back to path()."),
				"query":        Fn([]string{}, "dict<string, any>", "Returns parsed query parameters."),
				"queryParam":   Fn([]string{"string name"}, "string", "Returns a single query parameter value."),
				"toDict":       Fn([]string{}, "dict<string, any>", "Returns the underlying dictionary."),
				"validate":     Fn([]string{"dict<string, any> rules"}, "dict<string, any>", "Validates against the rules and returns the result."),
				"validateForm": Fn([]string{"dict<string, any> rules"}, "dict<string, any>", "Validates the form body against the rules."),
			},
			"Response": {
				"body":          Fn([]string{}, "any", "Returns the body."),
				"cookie":        Fn([]string{"string name", "string value"}, "Response", "Adds a cookie (replacing an earlier cookie of the same name) and returns the wrapper."),
				"cookieOptions": Fn([]string{"string name", "string value", "dict<string, any> options"}, "Response", "Sets a cookie with options and returns the wrapper."),
				"hasHeader":     Fn([]string{"string name"}, "bool", "Reports whether the header is present."),
				"header":        Fn([]string{"string name", "string value"}, "Response", "Returns the header value, or sets it and returns the wrapper."),
				"headerValue":   Fn([]string{"string name"}, "string", "Returns the first value of the header."),
				"headerValues":  Fn([]string{"string name"}, "list<string>", "Returns every value of the header, such as each Set-Cookie line."),
				"headers":       Fn([]string{}, "dict<string, any>", "Returns all headers."),
				"statusCode":    Fn([]string{}, "int", "Returns the status code."),
				"toDict":        Fn([]string{}, "dict<string, any>", "Returns the underlying dictionary."),
			},
		}}
	}),
	"web.middleware": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"accessLog":       Fn([]string{"any logger"}, "callable", "Logs method, path, and status after a response is produced."),
			"cors":            Fn([]string{"string origin", "string methods", "string headers", "int maxAge = 0"}, "callable", "Adds CORS response headers and answers a preflight request with 204; maxAge > 0 adds Access-Control-Max-Age."),
			"corsCredentials": Fn([]string{"string origin", "string methods", "string headers", "int maxAge = 0"}, "callable", "Like cors but allows credentials; throws ValueError for origin \"*\"."),
			"headers":         Fn([]string{"dict<string, any> values"}, "callable", "Adds custom response headers."),
			"requestId":       Fn([]string{}, "callable", "Adds or propagates an X-Request-ID response header."),
			"requestIdHeader": Fn([]string{"string name"}, "callable", "Adds or propagates a response header for the supplied request ID header name."),
			"securityHeaders": Fn([]string{}, "callable", "Adds a conservative set of browser security response headers."),
		}, Classes: map[string]string{
			"AccessLogMiddleware":       "Callable middleware that logs each request.",
			"CorsMiddleware":            "Callable middleware that adds CORS headers.",
			"RequestIdMiddleware":       "Callable middleware that adds a request-id header.",
			"SecurityHeadersMiddleware": "Callable middleware that adds security headers.",
		}}
	}),
	"web.router": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"after":            Fn([]string{"dict<string, any> router", "callable middleware"}, "dict<string, any>", "Adds global response middleware."),
			"before":           Fn([]string{"dict<string, any> router", "callable middleware"}, "dict<string, any>", "Adds global before middleware."),
			"delete":           Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers a DELETE route handler."),
			"fromApp":          Fn([]string{"any app"}, "dict<string, any>", "Wraps an existing native web app as a router dictionary."),
			"get":              Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers a GET route handler."),
			"group":            Fn([]string{"dict<string, any> router", "string prefix"}, "dict<string, any>", "Creates a router group that prefixes all registered routes."),
			"handle":           Fn([]string{"dict<string, any> router", "dict<string, any> request"}, "dict<string, any>", "Dispatches a request through the router: a request dict returns the response dict, an http.Request returns an http.Response.").OrReturning("http.Response", "dict<string, any> router", "http.Request request"),
			"mount":            Fn([]string{"dict<string, any> router", "any controller"}, "dict<string, any>", "Mounts a decorator-driven controller without extra middleware or policy options."),
			"mountWithOptions": Fn([]string{"dict<string, any> router", "any controller", "dict<string, any> options"}, "dict<string, any>", "Mounts a controller by reading route, prefix, middleware, auth, and policy decorators."),
			"newRouter":        Fn([]string{}, "dict<string, any>", "Creates a new router dictionary around a native web app."),
			"options":          Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers an OPTIONS route handler."),
			"patch":            Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers a PATCH route handler."),
			"post":             Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers a POST route handler."),
			"put":              Fn([]string{"dict<string, any> router", "string path", "any handler"}, "dict<string, any>", "Registers a PUT route handler."),
			"raw":              Fn([]string{"dict<string, any> router"}, "any", "Returns the underlying native web app value for lower-level integrations."),
			"route":            Fn([]string{"dict<string, any> router", "string method", "string path", "any handler"}, "dict<string, any>", "Registers a route handler for an HTTP method and path."),
			"use":              Fn([]string{"dict<string, any> router", "callable middleware"}, "dict<string, any>", "Adds global response middleware."),
		}}
	}),
	"web.session": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"clearFlashes":         Fn([]string{"any sessionStore", "dict<string, any> response", "dict<string, any> request", "dict<string, any> options"}, "dict<string, any>", "Removes flash messages from the current session and saves it."),
			"clearSession":         Fn([]string{"dict<string, any> response"}, "dict<string, any>", "Clears the signed cookie-backed session cookie."),
			"cookieSessionStore":   Fn([]string{"any keys", "int ttl = 3600", "string cookieName = \"geb_sid\"", "int maxBytes = 4096"}, "CookieSessionStore", "Creates a store that keeps the session in an AES-256-GCM encrypted cookie; keys is one 32-byte key or a rotation list."),
			"databaseSessionStore": Fn([]string{"any conn", "string table", "int ttl", "string cookieName = \"geb_sid\""}, "DatabaseSessionStore", "Creates a database-backed session store; call install() to create its table."),
			"fileSessionStore":     Fn([]string{"string directory", "int ttl", "string cookieName = \"geb_sid\""}, "FileSessionStore", "Creates a file-backed session store."),
			"flashes":              Fn([]string{"any sessionStore", "dict<string, any> request"}, "list<any>", "Returns queued flash messages from a session store."),
			"memorySessionStore":   Fn([]string{"int ttl = 3600", "int maxSessions = 10000", "string cookieName = \"geb_sid\"", "int sweepIntervalSeconds = 60"}, "MemorySessionStore", "Creates a per-process memory session store with TTL sweeping and oldest-first eviction at maxSessions."),
			"redisSessionStore":    Fn([]string{"any client", "string prefix", "int ttl", "string cookieName = \"geb_sid\""}, "RedisSessionStore", "Creates a Redis-backed session store."),
			"regenerate":           Fn([]string{"any sessionStore", "dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves data under a new session id and deletes the previous record; use it whenever the signed-in identity changes."),
			"session":              Fn([]string{"dict<string, any> request", "string secret"}, "dict<string, any>", "Reads a signed cookie-backed session dictionary from a request; an expired or exp-less token reads as no session."),
			"storeFromConfig":      Fn([]string{"dict<string, any> config"}, "SessionStore", "Builds a session store from {driver: file|memory|redis|database|cookie, ...options}; the redis driver's address connection takes tls and timeoutMs. Rejects unknown drivers and options."),
			"withFlash":            Fn([]string{"any sessionStore", "dict<string, any> response", "dict<string, any> request", "string category", "string message", "dict<string, any> options"}, "dict<string, any>", "Appends a flash message to the current session and saves it."),
			"withSession":          Fn([]string{"dict<string, any> response", "dict<string, any> data", "string secret", "dict<string, any> options", "int ttl = 3600", "dict<string, any> request = {}"}, "dict<string, any>", "Writes a signed session cookie that expires after ttl seconds; HttpOnly, SameSite=Lax, and Secure on https requests by default."),
		}, Classes: map[string]string{
			"CookieSessionStore":   "Session store that keeps the whole session in an AES-256-GCM encrypted cookie.",
			"DatabaseSessionStore": "Session store backed by a database table with id, data, and expiry columns.",
			"FileSessionStore":     "Session store backed by JSON files in a directory.",
			"MemorySessionStore":   "Per-process session store with TTL expiry and a session cap; not shared across instances.",
			"RedisSessionStore":    "Session store backed by Redis keys and opaque session-id cookies.",
			"SessionStore":         "Interface every built-in session store implements: load, save, regenerate and clear.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"CookieSessionStore": {
				"clear":      Fn([]string{"dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the session cookie."),
				"load":       Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Decrypts the session cookie; a tampered, expired or unknown-key cookie loads as empty."),
				"save":       Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Encrypts data into the session cookie; raises ValueError when it exceeds maxBytes."),
				"regenerate": Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Writes a freshly encrypted cookie with a new nonce."),
			},
			"DatabaseSessionStore": {
				"clear":      Fn([]string{"dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the session record and clears its cookie."),
				"install":    Fn([]string{}, "DatabaseSessionStore", "Creates the backing table if absent and returns the store."),
				"load":       Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Loads the stored data for the request."),
				"save":       Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Overwrites the request's live session record in place, keeping its id; starts a new id when there is none."),
				"regenerate": Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves data under a new session id and deletes the previous record; use on login and other identity changes."),
			},
			"FileSessionStore": {
				"clear":      Fn([]string{"dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the session record and clears its cookie."),
				"load":       Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Loads the stored data for the request."),
				"path":       Fn([]string{"string id"}, "string", "Returns the on-disk path for the entry."),
				"save":       Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Overwrites the request's live session record in place, keeping its id; starts a new id when there is none."),
				"regenerate": Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves data under a new session id and deletes the previous record; use on login and other identity changes."),
			},
			"MemorySessionStore": {
				"clear":      Fn([]string{"dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the session record and clears its cookie."),
				"load":       Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Loads the stored data for the request."),
				"save":       Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Overwrites the request's live session record in place, keeping its id; starts a new id when there is none."),
				"regenerate": Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves data under a new session id and deletes the previous record; use on login and other identity changes."),
				"size":       Fn([]string{}, "int", "Number of sessions held, including expired ones not yet swept."),
				"sweep":      Fn([]string{}, "int", "Removes every expired session now and returns how many were removed."),
			},
			"RedisSessionStore": {
				"clear":      Fn([]string{"dict<string, any> response", "dict<string, any> request"}, "dict<string, any>", "Deletes the session record and clears its cookie."),
				"key":        Fn([]string{"string id"}, "string", "Returns the backend key for the entry."),
				"load":       Fn([]string{"dict<string, any> request"}, "dict<string, any>", "Loads the stored data for the request."),
				"save":       Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Overwrites the request's live session record in place, keeping its id; starts a new id when there is none."),
				"regenerate": Fn([]string{"dict<string, any> response", "dict<string, any> data", "dict<string, any> options", "dict<string, any> request = {}"}, "dict<string, any>", "Saves data under a new session id and deletes the previous record; use on login and other identity changes."),
			},
		}}
	}),
	"web.sse": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"close":        Fn([]string{"EventStream stream"}, "void", "Closes a live SSE stream."),
			"comment":      Fn([]string{"string text"}, "string", "Formats an SSE comment frame; each line of text becomes its own comment line."),
			"data":         Fn([]string{"string body"}, "string", "Formats a data-only SSE message; CRLF, CR and LF each start a new data line."),
			"event":        Fn([]string{"string name", "string body", "dict<string, any> options"}, "string", "Formats an SSE message with event, id, retry, and data fields; a name or id containing CR or LF throws ValueError."),
			"flush":        Fn([]string{"EventStream stream"}, "void", "Flushes a live SSE stream."),
			"named":        Fn([]string{"string name", "string body"}, "string", "Formats a named SSE event without extra options; a name containing CR or LF throws ValueError."),
			"response":     Fn([]string{"list<any> frames"}, "dict<string, any>", "Creates an SSE response from a list of frame strings."),
			"responseText": Fn([]string{"string body"}, "dict<string, any>", "Creates an SSE response from a preformatted body."),
			"retry":        Fn([]string{"int milliseconds"}, "string", "Formats an SSE retry frame in milliseconds."),
			"stream":       Fn([]string{"list<any> frames"}, "string", "Joins a list of SSE frame strings."),
			"streaming":    Fn([]string{"any handler"}, "dict<string, any>", "Creates a streaming SSE response."),
			"withHeaders":  Fn([]string{"dict<string, any> response"}, "dict<string, any>", "Adds SSE headers to a response dictionary."),
			"write":        Fn([]string{"EventStream stream", "string frame"}, "void", "Writes a formatted SSE frame to a live SSE stream."),
		}, Classes: map[string]string{
			"EventStream": "Source-level wrapper around a native HTTP stream handle for live SSE responses.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"EventStream": {
				"close": Fn([]string{}, "void", "Closes the connection and releases resources."),
				"flush": Fn([]string{}, "void", "Flushes buffered output to the live stream."),
				"write": Fn([]string{"string frame"}, "void", "Writes a frame to the live stream."),
			},
		}}
	}),
	"web.testing": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"client":    Fn([]string{"dict<string, any> app"}, "Client", "Creates a test client for a router dictionary."),
			"hasBody":   Fn([]string{"dict<string, any> response", "any body"}, "bool", "Returns true when a response body exactly matches a value."),
			"hasHeader": Fn([]string{"dict<string, any> response", "string name", "string value"}, "bool", "Returns true when a response header exactly matches a value."),
			"hasStatus": Fn([]string{"dict<string, any> response", "int status"}, "bool", "Returns true when a response has the expected status code."),
		}, Classes: map[string]string{
			"Client": "Small test client for dispatching request dictionaries through a router.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Client": {
				"get":             Fn([]string{"string path"}, "dict<string, any>", "Sends a GET request and returns the response."),
				"post":            Fn([]string{"string path", "any body"}, "dict<string, any>", "Sends a POST request and returns the response."),
				"request":         Fn([]string{"string method", "string path"}, "dict<string, any>", "Sends a request and returns the response."),
				"requestWithBody": Fn([]string{"string method", "string path", "any body"}, "dict<string, any>", "Dispatches a request with a body and returns the response."),
			},
		}}
	}),
	"web.validation": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"arrayOf":             Fn([]string{"dict<string, any> itemSchema"}, "dict<string, any>", "Builds an array/list field schema."),
			"boolField":           Fn([]string{}, "dict<string, any>", "Builds a boolean field schema."),
			"data":                Fn([]string{"dict<string, any> validation"}, "dict<string, any>", "Returns validated data from a validation result."),
			"enumOf":              Fn([]string{"list<any> values"}, "dict<string, any>", "Builds a field schema constrained to a fixed list of values."),
			"errorResponse":       Fn([]string{"dict<string, any> validation"}, "dict<string, any>", "Builds a JSON validation error response, defaulting to HTTP 422."),
			"errorResponseStatus": Fn([]string{"dict<string, any> validation", "int status"}, "dict<string, any>", "Builds a JSON validation error response with an explicit status."),
			"errors":              Fn([]string{"dict<string, any> validation"}, "list<any>", "Returns validation errors from a validation result."),
			"form":                Fn([]string{"dict<string, any> request", "dict<string, any> rules"}, "dict<string, any>", "Validates a request form body and includes parsed data in the result."),
			"intField":            Fn([]string{}, "dict<string, any>", "Builds an integer field schema."),
			"isValid":             Fn([]string{"dict<string, any> validation"}, "bool", "Returns true when a validation result is valid."),
			"json":                Fn([]string{"dict<string, any> request", "dict<string, any> rules"}, "dict<string, any>", "Validates a request JSON body and includes parsed data in the result."),
			"numberField":         Fn([]string{}, "dict<string, any>", "Builds a numeric field schema accepting int, decimal, or float."),
			"object":              Fn([]string{"dict<string, any> properties", "list<any> required"}, "dict<string, any>", "Builds an object schema from property rules and a required-field list."),
			"stringField":         Fn([]string{}, "dict<string, any>", "Builds a string field schema."),
			"validate":            Fn([]string{"dict<string, any> data", "dict<string, any> rules"}, "dict<string, any>", "Validates an arbitrary dictionary and includes the input data in the result."),
		}}
	}),
	"web.websocket": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"close":              Fn([]string{"Connection conn"}, "void", "Closes a WebSocket connection."),
			"connect":            Fn([]string{"string url", "dict<string, any> opts = {}"}, "Connection", "Connects to a WebSocket URL. opts: maxMessageBytes (default 1 MiB; 0 = unlimited), idleTimeoutMs (0 = off), writeTimeoutMs (default 10000), pingIntervalMs (0 = off)."),
			"connectWithHeaders": Fn([]string{"string url", "dict<string, any> headers", "dict<string, any> opts = {}"}, "Connection", "Connects to a WebSocket URL with request headers; opts as for connect."),
			"echoText":           Fn([]string{"Connection conn"}, "void", "Runs a simple text echo loop until the client closes."),
			"readBytes":          Fn([]string{"Connection conn"}, "bytes", "Reads bytes."),
			"readJson":           Fn([]string{"Connection conn"}, "dict<string, any>", "Reads a JSON text message as a dictionary."),
			"readText":           Fn([]string{"Connection conn"}, "string", "Reads a text message."),
			"sendBytes":          Fn([]string{"Connection conn", "bytes data"}, "void", "Sends bytes."),
			"sendJson":           Fn([]string{"Connection conn", "any value"}, "void", "Sends a value as JSON text."),
			"sendText":           Fn([]string{"Connection conn", "string message"}, "void", "Sends a text message."),
			"upgrade":            Fn([]string{"any handler"}, "dict<string, any>", "Creates a WebSocket upgrade response for a connection handler."),
			"upgradeWithHeaders": Fn([]string{"any handler", "dict<string, any> headers"}, "dict<string, any>", "Creates a WebSocket upgrade response with extra response headers."),
		}, Classes: map[string]string{
			"Connection": "Source-level wrapper around a native WebSocket connection handle.",
		}, ClassMethods: map[string]map[string]FunctionDoc{
			"Connection": {
				"close":     Fn([]string{}, "void", "Closes the connection and releases resources."),
				"echoText":  Fn([]string{}, "void", "Echoes incoming text frames until closed."),
				"readBytes": Fn([]string{}, "bytes", "Reads a binary frame."),
				"readJson":  Fn([]string{}, "dict<string, any>", "Reads a JSON text message as a dictionary."),
				"readText":  Fn([]string{}, "string", "Reads a text frame."),
				"sendBytes": Fn([]string{"bytes data"}, "void", "Sends a binary frame."),
				"sendJson":  Fn([]string{"any value"}, "void", "Sends a value as JSON text."),
				"sendText":  Fn([]string{"string message"}, "void", "Sends a text frame."),
			},
		}}
	}),
	"async.http": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"get":                Fn([]string{"string url"}, "Task<any>", "Starts an asynchronous HTTP GET request and resolves to the native HTTP response value."),
			"parseJson":          Fn([]string{"any response"}, "Task<any>", "Parses an HTTP response body as JSON asynchronously."),
			"post":               Fn([]string{"string url", "any body"}, "Task<any>", "Starts an asynchronous HTTP POST request with the given body."),
			"postJson":           Fn([]string{"string url", "any body"}, "Task<any>", "Starts an asynchronous JSON POST request, encoding the body as JSON."),
			"request":            Fn([]string{"string method", "string url", "any body"}, "Task<any>", "Starts an asynchronous HTTP request for the supplied method, URL, and body."),
			"requestWithOptions": Fn([]string{"dict<string, any> options"}, "Task<any>", "Starts an asynchronous HTTP request using the native HTTP options dictionary."),
		}}
	}),
	"async.io": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"appendBytes": Fn([]string{"string path", "bytes data"}, "Task<any>", "Appends bytes to a file asynchronously."),
			"appendText":  Fn([]string{"string path", "string text"}, "Task<any>", "Appends text to a file asynchronously."),
			"close":       Fn([]string{"any handle"}, "Task<any>", "Closes an open handle asynchronously."),
			"flush":       Fn([]string{"any handle"}, "Task<any>", "Flushes an open handle asynchronously when the handle supports flushing."),
			"listDir":     Fn([]string{"string path"}, "Task<any>", "Lists directory entries asynchronously."),
			"read":        Fn([]string{"any handle", "int size"}, "Task<any>", "Reads up to size units from an open handle asynchronously."),
			"readAll":     Fn([]string{"any handle"}, "Task<any>", "Reads all remaining data from an open handle asynchronously."),
			"readBytes":   Fn([]string{"string path"}, "Task<bytes>", "Reads a file as bytes asynchronously."),
			"readText":    Fn([]string{"string path"}, "Task<string>", "Reads a text file asynchronously and resolves to its full contents."),
			"stat":        Fn([]string{"string path"}, "Task<any>", "Reads filesystem metadata for a path asynchronously."),
			"write":       Fn([]string{"any handle", "any value"}, "Task<any>", "Writes a value to an open handle asynchronously."),
			"writeBytes":  Fn([]string{"string path", "bytes data"}, "Task<any>", "Writes bytes to a file asynchronously, replacing any existing contents."),
			"writeText":   Fn([]string{"string path", "string text"}, "Task<any>", "Writes text to a file asynchronously, replacing any existing contents."),
			"writeln":     Fn([]string{"any handle", "any value"}, "Task<any>", "Writes a value and newline to an open handle asynchronously."),
		}}
	}),
	"async.net": module(func() ModuleDoc {
		return ModuleDoc{Functions: map[string]FunctionDoc{
			"accept":     Fn([]string{"any listener"}, "Task<any>", "Accepts the next TCP connection from a listener asynchronously."),
			"close":      Fn([]string{"any handle"}, "Task<any>", "Closes a network listener or connection asynchronously."),
			"connectTcp": Fn([]string{"string address", "dict<string, any> opts = {}"}, "Task<any>", "Opens a TCP connection asynchronously. opts as net.connectTcp: tls (true, or {verify, caCerts, caCertsOnly, clientCert, clientKey, serverName, minVersion}; other keys raise ValueError) and timeoutMs."),
			"dialUdp":    Fn([]string{"string address"}, "Task<any>", "Opens a UDP connection asynchronously."),
			"listenTcp":  Fn([]string{"string address"}, "Task<any>", "Starts a TCP listener asynchronously."),
			"listenUdp":  Fn([]string{"string address"}, "Task<any>", "Starts a UDP listener asynchronously."),
			"lookupHost": Fn([]string{"string host"}, "Task<any>", "Resolves a host name asynchronously."),
			"read":       Fn([]string{"any conn", "int size"}, "Task<any>", "Reads from a network connection asynchronously."),
			"readFrom":   Fn([]string{"any conn", "int size"}, "Task<any>", "Reads a UDP datagram and sender address asynchronously."),
			"write":      Fn([]string{"any conn", "any data"}, "Task<any>", "Writes data to a network connection asynchronously."),
			"writeTo":    Fn([]string{"any conn", "any data", "string address"}, "Task<any>", "Writes a UDP datagram to an address asynchronously."),
		}}
	}),
}

// NativeParamNames returns a native function's catalogued parameter names (the last token of each "type name" param string).
// paramName extracts the name from a "type name [= default]" catalog param (token before "=", else the last token; the type itself may contain spaces like "dict<string, any>").
func paramName(param string) string {
	fields := strings.Fields(param)
	if len(fields) == 0 {
		return ""
	}
	for i, f := range fields {
		if f == "=" && i > 0 {
			return fields[i-1]
		}
	}
	return fields[len(fields)-1]
}

// ResultForArity returns the result shared by every signature argc selects; an unknown or unmatched arity consults them all.
func (f FunctionDoc) ResultForArity(argc int, arityKnown bool) (string, bool) {
	signatures := append([][]string{f.Params}, f.Alternates...)
	results := f.SignatureResults()
	if arityKnown {
		fitting := false
		for _, params := range signatures {
			fitting = fitting || ParamsAccept(params, argc)
		}
		arityKnown = fitting
	}
	result := ""
	for i, params := range signatures {
		if arityKnown && !ParamsAccept(params, argc) {
			continue
		}
		candidate := strings.TrimSpace(results[i])
		if result != "" && candidate != result {
			return "", false
		}
		result = candidate
	}
	return result, result != ""
}

// NativeArityFits reports whether argc positional arguments fit the native's signature or one of its alternates; ok is false when the native has no catalog entry.
func NativeArityFits(module, function string, argc int) (fits bool, ok bool) {
	doc, ok := nativeDoc(module, function)
	if !ok {
		return false, false
	}
	for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
		if ParamsAccept(params, argc) {
			return true, true
		}
	}
	return false, true
}

// PrimitiveCallForms renders a primitive method's accepted call shapes, e.g. "trim()" and "trim(chars)".
func PrimitiveCallForms(typeName, method string) []string {
	doc, ok := PrimitiveMethodDocs(typeName)[method]
	if !ok {
		return nil
	}
	var forms []string
	for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
		names := make([]string, len(params))
		for i, p := range params {
			names[i] = paramName(p)
			if strings.Contains(p, " = ") {
				names[i] = "[" + names[i] + "]"
			}
		}
		forms = append(forms, method+"("+strings.Join(names, ", ")+")")
	}
	return forms
}

// PrimitiveArityFits reports whether argc arguments fit a primitive method's catalog signature or an alternate; ok is false when it has no entry.
func PrimitiveArityFits(typeName, method string, argc int) (fits bool, ok bool) {
	doc, ok := PrimitiveMethodDocs(typeName)[method]
	if !ok {
		return false, false
	}
	return docArityFits(doc, argc), true
}

// TestBaseArityFits reports whether argc arguments fit a test.Test method's catalog signature; ok is false when it has no entry.
func TestBaseArityFits(method string, argc int) (fits bool, ok bool) {
	doc, ok := TestBaseMethods[method]
	if !ok {
		return false, false
	}
	return docArityFits(doc, argc), true
}

func docArityFits(doc FunctionDoc, argc int) bool {
	for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
		if ParamsAccept(params, argc) {
			return true
		}
	}
	return false
}

// ParamsAccept reports whether argc positional arguments fit a catalogued parameter list.
func ParamsAccept(params []string, argc int) bool {
	required := 0
	for i, p := range params {
		variadic := i == len(params)-1 && strings.HasPrefix(strings.TrimSpace(p), "...")
		if variadic {
			return argc >= required
		}
		if !strings.Contains(p, " = ") {
			required++
		}
	}
	return argc >= required && argc <= len(params)
}

// NativeParamLists returns a native's catalog parameter list followed by its alternates.
func NativeParamLists(module, function string) ([][]string, bool) {
	doc, ok := nativeDoc(module, function)
	if !ok {
		return nil, false
	}
	return append([][]string{doc.Params}, doc.Alternates...), true
}

func nativeParams(module, function string) ([]string, bool) {
	doc, ok := nativeDoc(module, function)
	if !ok {
		return nil, false
	}
	return doc.Params, true
}

func nativeDoc(module, function string) (FunctionDoc, bool) {
	mod, ok := StdlibModuleDoc(module)
	if !ok {
		return FunctionDoc{}, false
	}
	doc, ok := mod.Functions[function]
	if !ok {
		if cls, method, split := SplitQualifiedClass(function); split && mod.ClassMethods != nil {
			if methods, has := mod.ClassMethods[cls]; has {
				if d, hit := methods[method]; hit {
					doc, ok = d, true
				}
			}
		}
	}
	if !ok {
		return FunctionDoc{}, false
	}
	return doc, true
}

func NativeParamNames(module, function string) ([]string, bool) {
	params, ok := nativeParams(module, function)
	if !ok {
		return nil, false
	}
	names := make([]string, 0, len(params))
	for _, p := range params {
		if name := paramName(p); name != "" {
			names = append(names, name)
		}
	}
	return names, true
}

// ForwardsNamedArgs reports whether a native passes its named arguments through to the callee instead of binding them to its own parameters.
func ForwardsNamedArgs(module, function string) bool {
	return module == "ext" && (function == "call" || function == "callWithOptions") || module == "async" && function == "call"
}

// ForwardedArgOrder orders a forwarding native's arguments: its fixed parameters first (taken by name, else from the leading positional arguments), then the remaining arguments in source order. outNames is empty for the fixed parameters and keeps the forwarded names.
func ForwardedArgOrder(module, function string, names []string) (order []int, outNames []string, err error) {
	sig, _ := NativeSignature(module, function)
	fixed := sig.ParamNames
	if sig.Variadic && len(fixed) > 0 {
		fixed = fixed[:len(fixed)-1]
	}
	used := make([]bool, len(names))
	for _, param := range fixed {
		pick := -1
		for i, n := range names {
			if !used[i] && n == param {
				pick = i
				break
			}
		}
		if pick < 0 {
			for i, n := range names {
				if !used[i] && n == "" {
					pick = i
					break
				}
			}
		}
		if pick < 0 {
			return nil, nil, fmt.Errorf("%s.%s missing argument %s", module, function, param)
		}
		used[pick] = true
		order = append(order, pick)
		outNames = append(outNames, "")
	}
	for i, n := range names {
		if !used[i] {
			order = append(order, i)
			outNames = append(outNames, n)
		}
	}
	return order, outNames, nil
}

// NativeSignature builds the argument-binding signature (param names, defaults, variadic) for a native module function.
func NativeSignature(module, function string) (argbinding.Signature, bool) {
	params, ok := nativeParams(module, function)
	if !ok {
		return argbinding.Signature{}, false
	}
	return nativeSignature(function, params), true
}

// NativeCallSignature selects an overload using names and argument positions.
func NativeCallSignature(module, function string, args []argbinding.Arg) (argbinding.Signature, bool) {
	doc, ok := nativeDoc(module, function)
	if !ok {
		return argbinding.Signature{}, false
	}
	fallback := nativeSignature(function, doc.Params)
	hasFallback := false
	for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
		sig := nativeSignature(function, params)
		if _, err := bindParams(sig, params, args); err == nil {
			return sig, true
		}
		known := true
		for _, arg := range args {
			if arg.Name == "" {
				continue
			}
			found := false
			for _, name := range sig.ParamNames {
				if strings.EqualFold(name, arg.Name) {
					found = true
					break
				}
			}
			if !found {
				known = false
				break
			}
		}
		if known && !hasFallback {
			fallback, hasFallback = sig, true
		}
	}
	return fallback, true
}

func nativeSignature(function string, params []string) argbinding.Signature {
	sig := argbinding.Signature{FuncName: function}
	for i, p := range params {
		sig.ParamNames = append(sig.ParamNames, paramName(p))
		sig.HasDefault = append(sig.HasDefault, strings.Contains(p, " = "))
		if i == len(params)-1 && strings.HasPrefix(strings.TrimSpace(p), "...") {
			sig.Variadic = true
		}
	}
	return sig
}

var mcpClasses = map[string]string{
	"Server":     "An MCP server: register tools with tool(fn, opts), answer messages with handle.",
	"Context":    "Passed to a tool that declares a parameter of this type: progress, log, cancelled and the request meta.",
	"Session":    "One client connection's handshake state and requests in flight, safe to share between tasks; for custom transports.",
	"ToolResult": "A tool result with explicit content blocks; see mcp.result.",
	"Client":     "An MCP client: tools, callTool, request, llmTools; version, serverInfo, capabilities and instructions describe the server.",
	"McpError":   "A JSON-RPC error answer: code, message and data.",
}

var mcpClassMethods = map[string]map[string]FunctionDoc{
	"Server": {
		"tool":             Fn([]string{"callable fn", "dict<string, any> opts = {}"}, "Server", "Registers fn as a tool, its input schema derived from the typed parameters and doc comment; opts: name, title, description, annotations, icons, outputSchema."),
		"handle":           Fn([]string{"dict<string, any> message", "?Session session = null", "?func(dict<string, any>): void emit = null"}, "?dict<string, any>", "Answers one JSON-RPC message; emit receives progress and log notifications. Returns null for a notification."),
		"capabilities":     Fn([]string{}, "dict<string, any>", "The capabilities the server declares."),
		"httpHandler":      Fn([]string{"dict<string, any> opts = {}"}, "func", "A Streamable HTTP handler (request dict in, response dict out) to mount on a route; opts: allowedHosts (default loopback only; \"*\" allows any), allowedOrigins, authenticate (func(string token, dict request): any, null or false rejects with 401), resourceMetadata (served at the /.well-known/oauth-protected-resource paths), sessionTtlMs (default 3600000), maxSessions (default 10000)."),
		"serveHttp":        Fn([]string{"string addr", "dict<string, any> opts = {}"}, "void", "Serves Streamable HTTP on addr at opts.path (default \"/mcp\") until the process stops; opts.http goes to http.serve, the rest are the httpHandler options."),
		"serveStdio":       Fn([]string{"dict<string, any> opts = {}"}, "void", "Serves over stdin and stdout until stdin closes; requests run concurrently, and the program's own stdout goes to stderr meanwhile."),
		"resource":         Fn([]string{"string uri", "callable fn", "dict<string, any> opts = {}"}, "Server", "Registers a resource; fn returns text, bytes or a JSON value; opts: name, title, description, mimeType, annotations, icons."),
		"resourceTemplate": Fn([]string{"string uriTemplate", "callable fn", "dict<string, any> opts = {}"}, "Server", "Registers resources matching a {name} / {+name} URI template; fn takes one string parameter per variable."),
		"prompt":           Fn([]string{"callable fn", "dict<string, any> opts = {}"}, "Server", "Registers fn as a prompt; its string parameters are the arguments, and it returns one user message's text or a list of {role, content}."),
	},
	"Context": {
		"progress":  Fn([]string{"decimal | float | int done", "?decimal | float | int total = null", "?string message = null"}, "void", "Reports progress when the client asked for it; done must grow with each call."),
		"log":       Fn([]string{"string level", "any data", "?string logger = null"}, "void", "Sends a log message when the client asked for level or a less severe one."),
		"cancelled": Fn([]string{}, "bool", "Whether the client cancelled this request."),
	},
	"Session": {
		"cancel":        Fn([]string{"any id"}, "void", "Marks the request with id cancelled, if it is still running."),
		"takeCancelled": Fn([]string{"any id"}, "bool", "Whether the request with id was cancelled, forgetting it; its response should not be sent."),
		"legacyVersion": Fn([]string{}, "string", "The revision agreed by initialize, or an empty string before a legacy handshake."),
		"initialized":   Fn([]string{}, "bool", "Whether a legacy client sent notifications/initialized."),
	},
	"ToolResult": {
		"toDict": Fn([]string{}, "dict<string, any>", "The result as sent: content, structuredContent and isError."),
	},
	"Client": {
		"tools":             Fn([]string{}, "list<dict<string, any>>", "Every tool the server offers."),
		"callTool":          Fn([]string{"string name", "dict<string, any> arguments = {}", "dict<string, any> opts = {}"}, "dict<string, any>", "Calls a tool; opts: onProgress, onLog, logLevel. A failed call returns isError rather than throwing."),
		"request":           Fn([]string{"string method", "dict<string, any> params = {}", "dict<string, any> opts = {}"}, "dict<string, any>", "Sends a request and returns its result; throws McpError on an error answer."),
		"llmTools":          Fn([]string{}, "list<dict<string, any>>", "The server's tools as llm tool definitions whose handler calls the server."),
		"resources":         Fn([]string{}, "list<dict<string, any>>", "Every fixed resource the server lists."),
		"resourceTemplates": Fn([]string{}, "list<dict<string, any>>", "Every resource template the server lists."),
		"readResource":      Fn([]string{"string uri", "dict<string, any> opts = {}"}, "list<dict<string, any>>", "The contents of the resource at uri: {uri, mimeType, text} or {uri, mimeType, blob}."),
		"prompts":           Fn([]string{}, "list<dict<string, any>>", "Every prompt the server offers."),
		"getPrompt":         Fn([]string{"string name", "dict<string, string> arguments = {}", "dict<string, any> opts = {}"}, "dict<string, any>", "The prompt filled in with arguments: {description, messages}."),
		"close":             Fn([]string{}, "void", "Closes the transport."),
	},
}

var conversationMethods = map[string]FunctionDoc{
	"run": Fn([]string{"any input", "dict<string, any> runOpts = {}"}, "dict<string, any>", "Sends input (a string, message or list of messages) and runs requested tools until the model stops; runOpts: maxTurns (default 20), stopWhen(call), onEvent(event), price(usage) and maxCost. Returns {content, stopReason, turns, usage, messages} plus stoppedBy and cost when set."),
}

var fakeClientMethods = map[string]FunctionDoc{
	"chat":          Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts"}, "dict<string, any>", "Returns the next scripted turn and records the request."),
	"chatStream":    Fn([]string{"list<dict<string, any>> messages", "dict<string, any> opts", "callable callback"}, "dict<string, any>", "Returns the next scripted turn, passing its text to callback and opts.onEvent."),
	"embed":         Fn([]string{"string text", "dict<string, any> opts"}, "dict<string, any>", "Throws: not scripted."),
	"analyzeImage":  Fn([]string{"bytes image", "string prompt", "dict<string, any> opts"}, "dict<string, any>", "Throws: not scripted."),
	"generateImage": Fn([]string{"string prompt", "dict<string, any> opts"}, "dict<string, any>", "Throws: not scripted."),
	"remaining":     Fn([]string{}, "int", "Scripted turns not yet used."),
}
