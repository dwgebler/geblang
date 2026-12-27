package runtime

import (
	"maps"
	"slices"
	"strings"

	"geblang/internal/ast"
)

// typeScopes holds the type parameters of each class from an object's own upwards; objects share it, so it never changes.
type typeScopes struct {
	bindings []map[string]string
	// partial marks scopes whose ancestors do not know yet what the constructor inferred.
	partial bool
}

const (
	scopesUnknown = iota
	scopesShared
	scopesApart
)

// HasTypeScopes reports an object whose classes give one type name different meanings, so TypeBindings alone cannot serve them all.
func (v *Instance) HasTypeScopes() bool { return v.scopes != nil }

// BindingsIn is the type bindings that the code of class, v's own class or an ancestor, sees.
func (v *Instance) BindingsIn(class *Class) map[string]string {
	if v.scopes == nil || class == nil {
		return v.TypeBindings
	}
	depth := 0
	for current := v.Class; current != nil; current = current.Parent {
		if current == class {
			return v.scopes.at(depth)
		}
		depth++
	}
	return v.BindingsInClass(class.Module, class.Name)
}

// BindingsInClass is BindingsIn for the class that module declares as name.
func (v *Instance) BindingsInClass(module, name string) map[string]string {
	if v.scopes == nil {
		return v.TypeBindings
	}
	depth := 0
	for current := v.Class; current != nil; current = current.Parent {
		if current.Name == name && current.Module == module {
			return v.scopes.at(depth)
		}
		depth++
	}
	return v.TypeBindings
}

func (s *typeScopes) at(depth int) map[string]string {
	if depth < len(s.bindings) {
		return s.bindings[depth]
	}
	return nil
}

// BindTypeParameter records what the constructor of v's own class found param to be.
func (v *Instance) BindTypeParameter(param, bound string) {
	if v.TypeBindings == nil {
		v.TypeBindings = map[string]string{}
	}
	v.TypeBindings[param] = bound
	if v.scopes != nil {
		bindings := slices.Clone(v.scopes.bindings)
		bindings[0] = maps.Clone(bindings[0])
		bindings[0][param] = bound
		v.scopes = &typeScopes{bindings: bindings, partial: true}
	}
}

func (v *Instance) resolveTypeScopes() {
	if v.scopes == nil || !v.scopes.serve(v) {
		last := v.Class.lastScopes.Load()
		if last == nil || !last.serve(v) {
			last = v.findTypeScopes()
			v.Class.lastScopes.Store(last)
		}
		v.scopes = last
	}
	owned := append(make([]string, 0, 8), v.Class.TypeParameters...)
	for _, bindings := range v.scopes.bindings[1:] {
		for param, bound := range bindings {
			if isTypeParameter(owned, param) {
				continue
			}
			if v.TypeBindings == nil {
				v.TypeBindings = map[string]string{}
			}
			v.TypeBindings[param] = bound
			owned = append(owned, param)
		}
	}
}

// serve reports scopes that were resolved for the types v binds its own class's parameters to.
func (s *typeScopes) serve(v *Instance) bool {
	if s.partial {
		return false
	}
	for _, param := range v.Class.TypeParameters {
		if bound, _ := lookupBinding(v.TypeBindings, param); bound != s.bindings[0][param] {
			return false
		}
	}
	return true
}

func (v *Instance) findTypeScopes() *typeScopes {
	bindings := map[string]string{}
	for _, param := range v.Class.TypeParameters {
		if bound, ok := lookupBinding(v.TypeBindings, param); ok {
			bindings[param] = bound
		}
	}
	scopes := &typeScopes{bindings: []map[string]string{bindings}}
	for class := v.Class; class.Parent != nil; class = class.Parent {
		bindings = class.parentBindings(bindings)
		scopes.bindings = append(scopes.bindings, bindings)
	}
	return scopes
}

// typeNamesApart reports a chain in which a type parameter's name means something else in another class.
func (v *Class) typeNamesApart() bool {
	if v.Parent == nil {
		return false
	}
	state := v.scopeState.Load()
	if state == scopesUnknown {
		state = scopesShared
		if v.findTypeNamesApart() {
			state = scopesApart
		}
		v.scopeState.Store(state)
	}
	return state == scopesApart
}

func (v *Class) findTypeNamesApart() bool {
	meaning := map[string]string{}
	bindings := map[string]string{}
	for _, param := range v.TypeParameters {
		// The mark keeps a parameter of v apart from a type of the same name.
		meaning[strings.ToLower(param)] = "$" + param
		bindings[param] = "$" + param
	}
	for child := v; child.Parent != nil; child = child.Parent {
		next := child.parentBindings(bindings)
		for _, param := range child.Parent.TypeParameters {
			name := strings.ToLower(param)
			if known, claimed := meaning[name]; claimed && known != next[param] {
				return true
			}
			meaning[name] = next[param]
		}
		bindings = next
	}
	for class := v; class != nil; class = class.Parent {
		for other := v; other != nil; other = other.Parent {
			for _, param := range other.TypeParameters {
				if !isTypeParameter(class.TypeParameters, param) && class.namesType(param) {
					return true
				}
			}
		}
	}
	return false
}

func (v *Class) namesType(name string) bool {
	return v.TypeNamed != nil && (v.TypeNamed(name) || ast.IsBuiltinTypeName(name) || IsBuiltinErrorClass(name))
}

// HasTypeBindings reports an object with a bound type parameter in any class of its chain.
func (v *Instance) HasTypeBindings() bool { return len(v.TypeBindings) > 0 || v.scopes != nil }
