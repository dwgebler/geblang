package check

import (
	"fmt"
	"sort"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// AmbientTypeFix is one way to give an unimported native type its import.
type AmbientTypeFix struct {
	Module string
	// Import is the statement to add, or "" when the file already has it.
	Import string
	// Replacement is what to write in place of the bare name.
	Replacement string
}

// AmbientTypeFixes returns the fixes for name in program, one per module it could mean.
func AmbientTypeFixes(program *ast.Program, name string) []AmbientTypeFix {
	owners := native.AmbientTypeOwners()[name]
	if len(owners) == 0 || typeNamesDeclaredAnywhere(program)[name] {
		return nil
	}
	values := collectDeclaredNames(program)
	return ambientTypeFixes(name, owners, collectImportAliases(program), func(name string) bool { return values[name] })
}

func ambientTypeFixes(name string, owners []string, aliases map[string]importAlias, isValue func(string) bool) []AmbientTypeFix {
	imported := map[string]string{}
	for alias, target := range aliases {
		current, seen := imported[target.canonical]
		if !seen || alias == target.canonical || (current != target.canonical && alias < current) {
			imported[target.canonical] = alias
		}
	}
	var present, missing []AmbientTypeFix
	for _, module := range owners {
		if alias, ok := imported[module]; ok {
			present = append(present, AmbientTypeFix{Module: module, Replacement: alias + "." + name})
			continue
		}
		fix := AmbientTypeFix{Module: module, Import: fmt.Sprintf("import %s;", module), Replacement: module + "." + name}
		if _, taken := aliases[module]; taken || isValue(module) {
			fix.Import, fix.Replacement = fmt.Sprintf("from %s import %s;", module, name), name
		}
		missing = append(missing, fix)
	}
	fixes := present
	if len(fixes) == 0 {
		fixes = missing
	}
	sort.Slice(fixes, func(i, j int) bool { return fixes[i].Module < fixes[j].Module })
	return fixes
}
