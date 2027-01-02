package check

import "strings"

// unknownField reports that an instance of exactly className has no member spelled member and no hook to supply it; inSubclass reports that a subclass the program can reach may have one.
func (g *classGraph) unknownField(className, member, hook string) (unknown, inSubclass bool) {
	if g.maySupply(g.file, className, member, hook) {
		return false, false
	}
	if g.isEnum(className) {
		return true, false
	}
	return true, g.anySubclass(className, g.reachableScopes(), func(c scopedClass) bool {
		return g.maySupply(c.scope, c.decl.Name, member, hook)
	})
}

// maySupply reports that the class has member or hook, or that its surface is uncertain.
func (g *classGraph) maySupply(scope *moduleScope, className, member, hook string) bool {
	members, ok := g.surfaceIn(scope, className)
	if !ok {
		return true
	}
	if _, hooked := members[hook]; hooked {
		return true
	}
	isMethod, present := members[strings.ToLower(member)]
	return present && (isMethod || !g.fieldOfOtherCase(scope, className, member))
}

// fieldOfOtherCase reports that className's only members named like member are instance fields in another case, which a read does not find.
func (g *classGraph) fieldOfOtherCase(scope *moduleScope, className, member string) bool {
	lower := strings.ToLower(member)
	declared := false
	seen := map[classKey]bool{}
	for name := className; name != ""; {
		c, ok := g.lookupClass(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] {
			return false
		}
		seen[key] = true
		if _, exact := c.decl.Declared[member]; exact || c.decl.Methods[lower] {
			return false
		}
		if _, static := c.decl.Statics[lower]; static {
			return false
		}
		declared = declared || c.decl.Fields[lower]
		scope, name = c.scope, c.decl.Parent
	}
	return declared
}

// resultOverridden reports a reachable subclass of className whose methodLower may yield something other than the built-in type result.
func (g *classGraph) resultOverridden(className, methodLower, result string) bool {
	return g.anySubclass(className, g.reachableScopes(), func(c scopedClass) bool {
		if c.decl.Decorated {
			return true
		}
		for _, sig := range c.decl.MethodSigs[methodLower] {
			if sig.Return == nil || sig.Return.Name != result {
				return true
			}
		}
		return false
	})
}

// reachableScopes is the file and every source module its imports lead to.
func (g *classGraph) reachableScopes() []*moduleScope {
	scopes := []*moduleScope{g.file}
	seen := map[*moduleScope]bool{nil: true, g.file: true}
	for i := 0; i < len(scopes); i++ {
		add := func(canonical string) {
			if scope := g.module(canonical); !seen[scope] {
				seen[scope] = true
				scopes = append(scopes, scope)
			}
		}
		for _, canonical := range scopes[i].imports {
			add(canonical)
		}
		for _, ref := range scopes[i].from {
			add(ref[0])
		}
	}
	return scopes
}
