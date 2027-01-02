package runtime

import (
	"geblang/internal/ast"
	"geblang/internal/parser"
	"geblang/internal/typealias"
)

// InterfaceArguments holds what a clause gives an interface's type parameters: Check to match values with, Shown for messages and reflection.
type InterfaceArguments struct {
	Check, Shown map[string]string
}

// Bind gives params the arguments of a clause whose own type parameters, ownerParams, are bound by a; an unbound one is left out.
func (a InterfaceArguments) Bind(params, check, shown, ownerParams []string) InterfaceArguments {
	if len(params) == 0 || len(check) == 0 {
		return InterfaceArguments{}
	}
	return InterfaceArguments{Check: bindParams(params, check, ownerParams, a.Check), Shown: bindParams(params, shown, ownerParams, a.Shown)}
}

// Key distinguishes two uses of one interface by their arguments.
func (a InterfaceArguments) Key(params []string) string {
	key := ""
	for _, param := range params {
		key += a.Check[param] + ";"
	}
	return key
}

// BindTypeRef puts bound type arguments in place of the parameters ref names; changed is false when it names none.
func BindTypeRef(ref *ast.TypeRef, bindings map[string]string) (bound *ast.TypeRef, changed bool) {
	if ref == nil || len(bindings) == 0 {
		return ref, false
	}
	bound = typealias.ExpandOnce(ref, func(name string) (string, bool) { return lookupBinding(bindings, name) })
	return bound, bound != ref
}

// BindTypeName is BindTypeRef for a type's source text.
func BindTypeName(typ string, bindings map[string]string) (bound string, changed bool) {
	if typ == "" || len(bindings) == 0 {
		return typ, false
	}
	ref, err := parser.ParseTypeRef(typ)
	if err != nil {
		return typ, false
	}
	if ref, changed = BindTypeRef(ref, bindings); !changed {
		return typ, false
	}
	return ref.String(), true
}

// InterfaceFieldSource is the interface a class takes a field from, for the rule that two must give it one type.
type InterfaceFieldSource struct {
	Interface string
	// Type is the field's type as shown, Check the one values are matched with.
	Type, Check string
	// Bound reports that the type names an argument of the clause.
	Bound bool
}

// Agrees reports whether both interfaces give the field one type.
func (s InterfaceFieldSource) Agrees(other InterfaceFieldSource) bool {
	if !s.Bound && !other.Bound {
		return s.Type == other.Type
	}
	return typealias.EquivalentNames(s.Check, other.Check)
}
