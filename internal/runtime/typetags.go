package runtime

import (
	"strings"

	"geblang/internal/ast"
)

// ClassImplementsInterface walks the class parent chain and each
// class's interface graph for a name match.
func ClassImplementsInterface(class *Class, name string) bool {
	for current := class; current != nil; current = current.Parent {
		for _, iface := range current.Implements {
			if InterfaceMatches(iface, name) {
				return true
			}
		}
	}
	return false
}

// InterfaceMatches reports whether iface or any of its parents has name.
// The VM records an imported interface under its module-qualified name
// (shapes.Shape) while element tags and hierarchy leaves are bare (Shape),
// so a qualified side is compared by its bare name, as class names are.
func InterfaceMatches(iface *Interface, name string) bool {
	if iface == nil {
		return false
	}
	if strings.EqualFold(iface.Name, name) || strings.EqualFold(bareTypeName(iface.Name), bareTypeName(name)) {
		return true
	}
	for _, parent := range iface.Parents {
		if InterfaceMatches(parent, name) {
			return true
		}
	}
	return false
}

// ValueSatisfiesHierarchyLeaf reports whether value's class hierarchy
// (parent chain, implemented interfaces, error parent names) satisfies
// the bare type name leaf. Both backends' element-tag write barriers
// consult this after the name-level check misses.
func ValueSatisfiesHierarchyLeaf(value Value, leaf string) bool {
	if module, name := SplitCanonicalTypeName(leaf); module == BuiltinModule {
		return ValueIsNominalType(value, module, name)
	}
	switch v := value.(type) {
	case *Instance:
		for c := v.Class; c != nil; c = c.Parent {
			if TypeNamesMatch(c.Name, leaf) || ClassImplementsInterface(c, leaf) {
				return true
			}
		}
	case Error:
		if strings.Contains(leaf, ".") {
			module, name := SplitCanonicalTypeName(leaf)
			return ErrorMatchesExact(v, module, name)
		}
		return ErrorIsNamed(v, leaf)
	case NativeObject:
		return !strings.HasPrefix(leaf, entryQualifier+".") && TypeNamesMatch(v.Kind, bareTypeName(leaf))
	case EnumVariant:
		if v.Enum != nil && (strings.EqualFold(v.Enum.Name, leaf) || EnumImplements(v.Enum, leaf)) {
			return true
		}
	}
	return false
}

// TypeNamesMatch ignores letter case except for a built-in type name, whose other spellings name user types.
func TypeNamesMatch(a, b string) bool {
	return a == b || (strings.EqualFold(a, b) && !ast.IsBuiltinTypeName(a))
}

// bareTypeName drops a module qualifier: shapes.Shape -> Shape.
func bareTypeName(name string) string {
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		return name[dot+1:]
	}
	return name
}
