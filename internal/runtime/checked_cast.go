package runtime

import (
	"fmt"
	"geblang/internal/ast"
	"strconv"
	"strings"
)

// MatchesCheckedCast keeps strict nominal casts separate from legacy parameter matching.
func MatchesCheckedCast(value Value, typ *ast.TypeRef, match func(Value, *ast.TypeRef) bool) bool {
	if typ == nil {
		return false
	}
	if !castHasQualifiedType(typ) {
		return match(value, typ)
	}
	if typ.Operator == "|" {
		return MatchesCheckedCast(value, typ.Left, match) || MatchesCheckedCast(value, typ.Right, match)
	}
	if typ.Operator == "&" {
		return MatchesCheckedCast(value, typ.Left, match) && MatchesCheckedCast(value, typ.Right, match)
	}
	if _, null := value.(Null); null {
		return match(value, typ)
	}
	name := strings.ToLower(typ.Name)
	switch v := value.(type) {
	case *List:
		if typ.ListAlias {
			element := *typ
			element.Nullable, element.ListAlias = false, false
			for _, item := range v.Items() {
				if !MatchesCheckedCast(item, &element, match) {
					return false
				}
			}
			return true
		}
		if name == "list" && len(typ.Arguments) == 1 {
			for _, item := range v.Items() {
				if !MatchesCheckedCast(item, typ.Arguments[0], match) {
					return false
				}
			}
			return true
		}
	case Set:
		if name == "set" && len(typ.Arguments) == 1 {
			for _, item := range v.All() {
				if !MatchesCheckedCast(item.Value, typ.Arguments[0], match) {
					return false
				}
			}
			return true
		}
	case Dict:
		if name == "dict" && len(typ.Arguments) == 2 {
			valid := true
			v.ForEachEntry(func(_ string, item DictEntry) bool {
				valid = MatchesCheckedCast(item.Key, typ.Arguments[0], match) && MatchesCheckedCast(item.Value, typ.Arguments[1], match)
				return valid
			})
			return valid
		}
	case *Instance:
		qualified := typ.Name
		// An import alias (`bx.Box`) names its module through the canonical spelling.
		if typ.CanonicalName != "" && strings.Contains(typ.Name, ".") {
			qualified = typ.CanonicalName
		}
		if strings.Contains(qualified, ".") {
			if module, name := SplitCanonicalTypeName(qualified); !InstanceClassMatchesExact(v.Class, module, name) {
				return false
			}
		}
	}
	return match(value, typ)
}

// CastHasQualifiedType reports whether typ names a module-qualified type anywhere, which needs the strict nominal walk.
func CastHasQualifiedType(typ *ast.TypeRef) bool { return castHasQualifiedType(typ) }

func castHasQualifiedType(typ *ast.TypeRef) bool {
	if typ == nil {
		return false
	}
	if strings.Contains(typ.Name, ".") || castHasQualifiedType(typ.Left) || castHasQualifiedType(typ.Right) {
		return true
	}
	for _, arg := range append(typ.Arguments, typ.SignatureTypes()...) {
		if castHasQualifiedType(arg) {
			return true
		}
	}
	return false
}

// CastFailureMessage names a rejected cast's first offending part; qualify module-qualifies names both sides share but declare apart.
func CastFailureMessage(value Value, declared string, typ *ast.TypeRef, match func(Value, *ast.TypeRef) bool, qualify func(declared string, value Value, got ...string) (string, []string), shapes func(Value) ([]CallableShape, bool)) string {
	declared, got := qualify(declared, value, CallableTypeName(value, shapes))
	message := "cannot cast " + got[0] + " to " + declared
	m, ok := findCastMismatch(value, typ, match, "")
	if !ok {
		return message
	}
	subject := m.path
	if m.role != "" {
		subject = strings.TrimSpace(m.path + " " + m.role + " " + castShowValue(m.actual))
	}
	want, actual := qualify(m.want, m.actual, CallableTypeName(m.actual, shapes))
	return fmt.Sprintf("%s: %s is %s, not %s", message, subject, actual[0], want)
}

type castMismatch struct {
	path   string // where in the value: `["stats"][2]`; "" for the top level
	role   string // "key" or "member" when the culprit is a dict key or set member
	actual Value
	want   string
}

// findCastMismatch finds the first element of `value` that fails its element
// type in `typ`, descending into nested collections.
func findCastMismatch(value Value, typ *ast.TypeRef, match func(Value, *ast.TypeRef) bool, path string) (castMismatch, bool) {
	if typ == nil || typ.Operator != "" {
		return castMismatch{}, false
	}
	// A failing element is searched for a deeper culprit; failing that (it is
	// a scalar, or the wrong kind of container), the element itself is it.
	element := func(item Value, elementType *ast.TypeRef, at string) (castMismatch, bool) {
		if MatchesCheckedCast(item, elementType, match) {
			return castMismatch{}, false
		}
		if m, ok := findCastMismatch(item, elementType, match, at); ok {
			return m, true
		}
		return castMismatch{path: at, actual: item, want: elementType.String()}, true
	}
	name := strings.ToLower(typ.Name)
	switch v := value.(type) {
	case *List:
		var elementType *ast.TypeRef
		if typ.ListAlias {
			e := *typ
			e.Nullable, e.ListAlias = false, false
			elementType = &e
		} else if name == "list" && len(typ.Arguments) == 1 {
			elementType = typ.Arguments[0]
		}
		if elementType == nil {
			return castMismatch{}, false
		}
		for i, item := range v.Items() {
			if m, ok := element(item, elementType, path+"["+strconv.Itoa(i)+"]"); ok {
				return m, true
			}
		}
	case Set:
		if name == "set" && len(typ.Arguments) == 1 {
			// Set order differs between the runtimes, so name the failing
			// member that sorts first by its rendering.
			var culprit Value
			for _, item := range v.All() {
				if !MatchesCheckedCast(item.Value, typ.Arguments[0], match) {
					if culprit == nil || castShowValue(item.Value) < castShowValue(culprit) {
						culprit = item.Value
					}
				}
			}
			if culprit != nil {
				return castMismatch{path: path, role: "member", actual: culprit, want: typ.Arguments[0].String()}, true
			}
		}
	case Dict:
		if name == "dict" && len(typ.Arguments) == 2 {
			var found castMismatch
			var ok bool
			v.ForEachEntry(func(_ string, entry DictEntry) bool {
				if !MatchesCheckedCast(entry.Key, typ.Arguments[0], match) {
					found, ok = castMismatch{path: path, role: "key", actual: entry.Key, want: typ.Arguments[0].String()}, true
					return false
				}
				found, ok = element(entry.Value, typ.Arguments[1], path+"["+castShowValue(entry.Key)+"]")
				return !ok
			})
			return found, ok
		}
	}
	return castMismatch{}, false
}

// castShowValue renders a key or member as source would write it: strings
// quoted, everything else as inspected.
func castShowValue(v Value) string {
	if s, ok := v.(String); ok {
		return strconv.Quote(s.Value)
	}
	return v.Inspect()
}

// SubstituteNestedTypeBindings binds type-parameter names below the root; an unbound name stays open.
func SubstituteNestedTypeBindings(typ *ast.TypeRef, bindings map[string]string, parse func(string) *ast.TypeRef) (*ast.TypeRef, bool) {
	if typ == nil || len(bindings) == 0 {
		return typ, false
	}
	if typ.Operator != "" {
		return substituteBoundRef(typ, bindings, parse)
	}
	return substituteBoundArgs(typ, bindings, parse)
}

// SubstituteTypeBindings binds type-parameter names anywhere in typ, including the root.
func SubstituteTypeBindings(typ *ast.TypeRef, bindings map[string]string, parse func(string) *ast.TypeRef) (*ast.TypeRef, bool) {
	if len(bindings) == 0 {
		return typ, false
	}
	return substituteBoundRef(typ, bindings, parse)
}

func substituteBoundRef(typ *ast.TypeRef, bindings map[string]string, parse func(string) *ast.TypeRef) (*ast.TypeRef, bool) {
	if typ == nil {
		return nil, false
	}
	if typ.Operator != "" {
		left, l := substituteBoundRef(typ.Left, bindings, parse)
		right, r := substituteBoundRef(typ.Right, bindings, parse)
		if !l && !r {
			return typ, false
		}
		out := *typ
		out.Left, out.Right = left, right
		return &out, true
	}
	if len(typ.Arguments) == 0 && !typ.ListAlias {
		bound, ok := typeBinding(typ.Name, bindings)
		if !ok {
			return typ, false
		}
		out := ast.TypeRef{Token: typ.Token, Name: bound}
		if parsed := parse(bound); parsed != nil {
			out = *parsed
		}
		if typ.Nullable {
			return out.NullableForm(), true
		}
		return &out, true
	}
	return substituteBoundArgs(typ, bindings, parse)
}

func substituteBoundArgs(typ *ast.TypeRef, bindings map[string]string, parse func(string) *ast.TypeRef) (*ast.TypeRef, bool) {
	if typ.ListAlias {
		list := typ.ListForm()
		element, ok := substituteBoundRef(list.Arguments[0], bindings, parse)
		if !ok {
			return typ, false
		}
		list.Arguments[0] = element
		return list, true
	}
	if typ.Signature {
		changed := false
		out := typ.WithSignatureMapped(func(t *ast.TypeRef) *ast.TypeRef {
			sub, ok := substituteBoundRef(t, bindings, parse)
			if !ok {
				return t
			}
			changed = true
			return sub
		})
		return out, changed
	}
	var args []*ast.TypeRef
	for i, arg := range typ.Arguments {
		sub, ok := substituteBoundRef(arg, bindings, parse)
		if !ok {
			continue
		}
		if args == nil {
			args = append([]*ast.TypeRef(nil), typ.Arguments...)
		}
		args[i] = sub
	}
	if args == nil {
		return typ, false
	}
	out := *typ
	out.Arguments = args
	return &out, true
}

func typeBinding(name string, bindings map[string]string) (string, bool) {
	if bound, ok := bindings[name]; ok && bound != "" {
		return bound, true
	}
	if bound, ok := bindings[strings.ToLower(name)]; ok && bound != "" {
		return bound, true
	}
	return "", false
}

// TypeRefUsesTypeParameter reports whether typ names any of params (lower-cased keys).
func TypeRefUsesTypeParameter(typ *ast.TypeRef, params map[string]bool) bool {
	if typ == nil || len(params) == 0 {
		return false
	}
	if params[strings.ToLower(typ.Name)] {
		return true
	}
	for _, arg := range append(typ.Arguments, typ.SignatureTypes()...) {
		if TypeRefUsesTypeParameter(arg, params) {
			return true
		}
	}
	return TypeRefUsesTypeParameter(typ.Left, params) || TypeRefUsesTypeParameter(typ.Right, params)
}
