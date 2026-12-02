package ast

import "strings"

// builtinTypeNames includes pseudo-types like `iterable` and `callable`.
var builtinTypeNames = map[string]struct{}{
	"string": {}, "int": {}, "float": {}, "decimal": {}, "bool": {},
	"bytes": {}, "list": {}, "dict": {}, "set": {}, "range": {},
	"void": {}, "any": {}, "null": {},
	"callable": {}, "func": {}, "function": {},
	"iterable": {}, "generator": {},
}

// IsBuiltinTypeName reports whether name, in any letter case, is a built-in type keyword.
func IsBuiltinTypeName(name string) bool {
	_, ok := builtinTypeNames[strings.ToLower(name)]
	return ok
}

// BuiltinTypeNames returns the built-in type keywords in lower case.
func BuiltinTypeNames() []string {
	names := make([]string, 0, len(builtinTypeNames))
	for name := range builtinTypeNames {
		names = append(names, name)
	}
	return names
}
