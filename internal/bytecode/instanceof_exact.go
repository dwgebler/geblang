package bytecode

import (
	"geblang/internal/ast"
	"strings"
)

// Module-exact instanceof target is "\x00<module>\x00<name>"; empty module resolves to vm.moduleName.

func encodeExactInstanceofTarget(module, name string) string {
	return "\x00" + module + "\x00" + name
}

func parseExactInstanceofTarget(target string) (module, name string, ok bool) {
	if len(target) == 0 || target[0] != 0 {
		return "", "", false
	}
	rest := target[1:]
	sep := strings.IndexByte(rest, 0)
	if sep < 0 {
		return "", "", false
	}
	return rest[:sep], rest[sep+1:], true
}

// instanceofExactTarget resolves an instanceof RHS naming a user class/interface to a module-exact identity; other forms keep the legacy name-based path.
func (c *Compiler) instanceofExactTarget(rt *ast.TypeRef) (string, bool) {
	if rt == nil || rt.Operator != "" || rt.ListAlias || len(rt.Arguments) > 0 {
		return "", false
	}
	name := rt.Name
	if ast.IsBuiltinTypeName(name) && name == strings.ToLower(name) {
		return "", false
	}
	if prefix, member, ok := splitQualifiedClassName(name); ok {
		if canonical, isAlias := c.moduleAliases[prefix]; isAlias && !c.program.HiddenAliases[prefix] {
			return encodeExactInstanceofTarget(canonical, member), true
		}
		for _, canonical := range c.moduleAliases {
			if canonical == prefix {
				return encodeExactInstanceofTarget(canonical, member), true
			}
		}
		return "", false
	}
	if _, ok := c.classes[strings.ToLower(name)]; ok {
		return encodeExactInstanceofTarget("", name), true
	}
	if _, ok := c.interfaces[strings.ToLower(name)]; ok {
		return encodeExactInstanceofTarget("", name), true
	}
	if _, ok := c.enums[strings.ToLower(name)]; ok {
		return encodeExactInstanceofTarget("", name), true
	}
	if qual, ok := c.importedTypeName(name); ok {
		if module, member, ok := splitQualifiedClassName(qual); ok {
			return encodeExactInstanceofTarget(module, member), true
		}
	}
	return "", false
}
