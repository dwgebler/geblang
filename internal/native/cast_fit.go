package native

import "slices"

// castSources lists, for each built-in cast target, the built-in types with at least one value that converts to it.
var castSources = map[string][]string{
	"int":     {"int", "decimal", "float", "bool", "string"},
	"decimal": {"int", "decimal", "float", "string"},
	"float":   {"int", "decimal", "float", "string"},
	"bool":    {"int", "decimal", "float", "bool", "string"},
	"bytes":   {"bytes", "string"},
	"list":    {"list", "set"},
	"set":     {"list", "set"},
	"dict":    {"dict"},
}

// CastNeverFits reports a cast between two built-in types that fails for every value; false when either type is not in the table.
func CastNeverFits(from, to string) bool {
	sources, ok := castSources[to]
	if !ok || slices.Contains(sources, from) {
		return false
	}
	_, known := castSources[from]
	return known || from == "string"
}
