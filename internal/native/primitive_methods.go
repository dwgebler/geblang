package native

import "geblang/internal/runtime"

// PrimitiveMethods is the authoritative list of methods callable on each
// built-in type, used by `dir`, the LSP catalog, and the static
// unknown-method check. It is kept honest by a runtime guard test
// (TestPrimitiveMethodsAreCallable) that calls every name on a live
// value and fails on any that the engine does not recognise, so a stale
// or phantom entry cannot survive. Names are case-sensitive as written.
//
// Conversion helpers (toInt/toDecimal/toFloat/toBool) dispatch ahead of
// the per-type table and are recognised on every primitive; they are
// listed per type only where they are idiomatic (e.g. on string), and
// are otherwise handled via PrimitiveConversionMethods.
var PrimitiveMethods = map[string][]string{
	"string": {
		"byteLength", "chars", "codePointAt", "codePoints", "contains", "count", "endsWith", "format", "get",
		"graphemes", "graphemeLength", "truncateGraphemes",
		"indexOf", "isEmpty", "lastIndexOf", "length", "lower", "matchesRegex",
		"padEnd", "padStart", "repeat", "replace", "replaceRegex", "reverse",
		"search", "searchPattern", "slice", "split", "splitRegex", "startsWith", "substring", "toBool",
		"toDecimal", "toFloat", "toInt", "toIntOrNull", "toDecimalOrNull", "toFloatOrNull", "toString", "trim", "trimEnd",
		"trimStart", "upper",
		"capitalize", "title", "isBlank", "lines", "removePrefix", "removeSuffix",
		"equalsIgnoreCase", "containsIgnoreCase", "isInt", "isDecimal", "isNumeric",
		"isDigits", "isAlpha", "isAlphanumeric", "isLower", "isUpper", "isAscii",
		"isHex", "isUuid", "isEmail", "isUrl", "isUtf8",
		"words", "snakeCase", "camelCase", "kebabCase", "slugify", "center", "wrap",
	},
	"list": {
		"all", "any", "append", "averageBy", "binarySearch", "binarySearchBy", "bottomK", "chunk",
		"clear", "concat", "contains", "containsBy", "copy", "deepCopy", "count", "difference",
		"differenceBy", "extend", "fill", "filter", "find", "findLast", "first", "flatten",
		"frequencies", "get", "groupBy", "indexBy", "indexOf", "insert",
		"intersection", "intersectionBy", "isEmpty", "join", "last", "lastIndexOf", "length",
		"lowerBound", "map", "maxBy", "minBy", "mode", "partition", "pop",
		"prepend", "push", "reduce", "remove", "removeAt", "reverse", "reversed",
		"search", "searchPattern",
		"set", "shift", "slice", "sort", "sortBy", "sorted", "sumBy", "takeAt", "takeFirst", "takeLast", "toList", "topBy",
		"topK", "unique", "unshift", "upperBound", "zip", "zipWith",
		"flatMap", "uniqueBy", "takeWhile", "dropWhile", "windowed", "unzip", "scan",
		"enumerate", "toString",
	},
	"dict": {
		"bfs", "clear", "contains", "copy", "delete", "dfs", "entries", "get",
		"deepCopy", "hasKey", "insert", "isEmpty", "items", "keys", "length", "merge",
		"remove", "search", "searchPattern", "set", "shortestPath", "topologicalSort", "values",
		"filter", "mapValues", "any", "all", "pick", "omit", "invert", "toString",
	},
	"set": {
		"add", "contains", "copy", "deepCopy", "difference", "intersection", "isEmpty",
		"length", "remove", "toList", "union",
		"symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom", "filter", "map", "any", "all", "toString",
	},
	"bytes": {
		"contains", "endsWith", "get", "indexOf", "isEmpty", "isUtf8", "length", "slice", "startsWith", "toBase64",
		"toBase64Url", "toHex", "toList", "toString",
	},
	"range": {"contains", "first", "isEmpty", "last", "length", "toList", "toString"},
	"int": {
		"abs", "clamp", "isEven", "isNegative", "isOdd", "isPositive", "isZero",
		"sign", "toString", "isBetween", "gcd", "lcm", "digits", "isPowerOfTwo", "bitCount",
	},
	"decimal": {
		"abs", "ceil", "clamp", "floor", "format", "isBetween", "isInt", "isNegative", "isPositive",
		"isZero", "round", "sign", "toString", "truncate",
	},
	"float": {
		"abs", "ceil", "clamp", "floor", "isBetween", "isCloseTo", "isInf", "isInt", "isNaN", "isNegative",
		"isPositive", "isZero", "round", "sign", "toString", "truncate",
	},
	"bool": {"not", "toString"},
}

// IsInPlaceMethod reports whether a list, dict or set method changes its receiver.
func IsInPlaceMethod(name string) bool {
	switch name {
	case "add", "append", "clear", "delete", "extend", "fill", "insert", "pop", "prepend", "push",
		"remove", "removeAt", "reverse", "set", "shift", "sort", "sortBy", "takeAt", "takeFirst",
		"takeLast", "unshift":
		return true
	}
	return false
}

// PrimitiveFields are the read-only fields a primitive exposes without a call.
var PrimitiveFields = map[string][]string{
	"range": {"start", "end", "step"},
}

// PrimitiveConversionMethods are recognised on every primitive (the
// conversion helpers dispatch before the per-type table). Some fail at
// runtime for incompatible source types, but the name is always
// recognised, so it is never a typo.
var PrimitiveConversionMethods = []string{"toBool", "toDecimal", "toFloat", "toInt", "toString"}

// IsPrimitiveType reports whether name is a built-in type with a method
// table.
func IsPrimitiveType(name string) bool {
	_, ok := PrimitiveMethods[name]
	return ok
}

// IsPrimitiveMethod reports whether typeName has a method called name, including the shared conversion methods.
func IsPrimitiveMethod(typeName, name string) bool {
	for _, m := range PrimitiveMethods[typeName] {
		if m == name {
			return true
		}
	}
	if !IsPrimitiveType(typeName) {
		return false
	}
	for _, m := range PrimitiveConversionMethods {
		if m == name {
			return true
		}
	}
	return false
}

// UnknownPrimitiveMethod reports whether receiver is a primitive or Type value with no method called name.
func UnknownPrimitiveMethod(receiver runtime.Value, name string) bool {
	switch receiver.(type) {
	case runtime.Type:
		return true
	case *runtime.Instance:
		return false
	}
	typeName := receiver.TypeName()
	return IsPrimitiveType(typeName) && !IsPrimitiveMethod(typeName, name)
}
