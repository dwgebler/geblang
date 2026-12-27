package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// WrittenTypeNames returns a rewrite that names types in a message through the import aliases program uses, unless the message also names a type of the module such an alias is mistaken for.
func WrittenTypeNames(program *ast.Program) func(message string) string {
	type spelling struct{ path, alias string }
	var spellings []spelling
	top, nested := program.Imports()
	for _, stmt := range slices.Concat(top, nested) {
		if imp, ok := stmt.(*ast.ImportStatement); ok && imp.TypeQualifier() != imp.ModuleName() {
			spellings = append(spellings, spelling{imp.TypeQualifier() + ".", imp.ModuleName() + "."})
		}
	}
	return func(message string) string {
		for _, s := range spellings {
			if len(qualifierStarts(message, s.path)) > 0 && len(qualifierStarts(message, s.alias)) == 0 {
				message = replaceQualifier(message, s.path, s.alias)
			}
		}
		return message
	}
}

func replaceQualifier(message, from, to string) string {
	var out strings.Builder
	last := 0
	for _, at := range qualifierStarts(message, from) {
		out.WriteString(message[last:at] + to)
		last = at + len(from)
	}
	return out.String() + message[last:]
}

// qualifierStarts finds where message uses qualifier as the whole prefix of a name.
func qualifierStarts(message, qualifier string) []int {
	var starts []int
	for from := 0; ; {
		at := strings.Index(message[from:], qualifier)
		if at < 0 {
			return starts
		}
		at += from
		from = at + len(qualifier)
		if at > 0 && (message[at-1] == '.' || message[at-1] == '_' || message[at-1] >= '0' && message[at-1] <= '9' || message[at-1]|0x20 >= 'a' && message[at-1]|0x20 <= 'z') {
			continue
		}
		starts = append(starts, at)
	}
}
