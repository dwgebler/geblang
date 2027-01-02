package native

import (
	"fmt"
	"slices"
	"strings"

	"geblang/internal/runtime"
)

// unionMembers splits a declared type at its outermost |, without the parentheses around it; a nullable member keeps its ?.
func unionMembers(t string) []string {
	nullable := ""
	for {
		t = strings.TrimSpace(t)
		if members := splitTopLevelUnion(t); len(members) > 1 {
			for i := range members {
				members[i] = strings.TrimSpace(members[i])
			}
			if nullable != "" && members[0][0] != '?' {
				members[0] = nullable + members[0]
			}
			return members
		}
		switch {
		case strings.HasPrefix(t, "?"):
			nullable, t = "?", t[1:]
		case strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")"):
			t = t[1 : len(t)-1]
		default:
			return []string{nullable + t}
		}
	}
}

// union keeps a value that is already one of the members, and otherwise builds the only member it can become.
func (h *typedHydrator) union(members []string, val runtime.Value) (runtime.Value, error) {
	var possible []string
	for _, member := range members {
		switch h.fit(member, val) {
		case fitsAsIs:
			return val, nil
		case fitsBuilt:
			if member = stripOptionalType(member); !slices.ContainsFunc(possible, func(other string) bool { return h.sameType(other, member) }) {
				possible = append(possible, member)
			}
		}
	}
	if len(possible) == 1 {
		h.chose = true
		built, err := h.value(possible[0], val)
		if err != nil {
			return nil, err
		}
		return ConvertParsedNumbers(built, possible[0], h.budget)
	}
	if _, number := parsedNumberRat(val); number || len(possible) == 0 {
		return val, nil
	}
	h.chose = true
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("deserialize %s: field %q could be %s; define __deserialize to choose", h.className, h.field, runtime.DisplayTypeText(strings.Join(possible, " or ")))}
}

// sameType reports whether two names, such as Customer and shop.Customer, mean one class or enum.
func (h *typedHydrator) sameType(a, b string) bool {
	if a == b {
		return true
	}
	if SimpleTypeName(a) != SimpleTypeName(b) || strings.ContainsAny(a, "<[") {
		return false
	}
	first, second := h.lookup(a), h.lookup(b)
	if first.enum != nil {
		return first.enum == second.enum
	}
	switch class := first.class.(type) {
	case *runtime.Class:
		return first.class == second.class
	case runtime.BytecodeClass:
		other, ok := second.class.(runtime.BytecodeClass)
		return ok && class.Module == other.Module && class.Name == other.Name
	}
	return false
}

type fit int

const (
	fitsNot fit = iota
	fitsBuilt
	fitsAsIs
)

// fit reports whether parsed data is of the declared type already, or can be built into it.
func (h *typedHydrator) fit(declared string, val runtime.Value) fit {
	members := unionMembers(declared)
	if len(members) > 1 {
		best := fitsNot
		for _, member := range members {
			best = max(best, h.fit(member, val))
		}
		return best
	}
	t := stripOptionalType(members[0])
	if _, isNull := val.(runtime.Null); isNull {
		if t == "null" || t == "any" || strings.HasPrefix(members[0], "?") {
			return fitsAsIs
		}
		return fitsNot
	}
	name, args := SplitGenericTypeName(t)
	if element, ok := strings.CutSuffix(t, "[]"); ok {
		name, args = "list", []string{element}
	}
	if builtinTypeNames[name] {
		return h.fitBuiltin(name, args, val)
	}
	if text, isString := val.(runtime.String); isString && isInstantName(t) {
		layouts := &runtime.ExponentBudget{}
		if h.budget != nil {
			layouts.DateLayouts = h.budget.DateLayouts
		}
		if instant, err := convertParsedInstant(text, layouts); err == nil && instant != runtime.Value(text) {
			return fitsBuilt
		}
		return fitsNot
	}
	found := h.lookup(t)
	if found.enum != nil {
		if _, err := EnumFromData(found.enum, val); err == nil {
			return fitsBuilt
		}
		return fitsNot
	}
	if _, isDict := val.(runtime.Dict); isDict && found.class != nil {
		return fitsBuilt
	}
	return fitsNot
}

func (h *typedHydrator) fitBuiltin(name string, args []string, val runtime.Value) fit {
	if name == "any" {
		return fitsAsIs
	}
	all := fitsAsIs
	switch v := val.(type) {
	case *runtime.List:
		if name == "set" && len(args) == 1 {
			all = fitsBuilt
		} else if name != "list" {
			return fitsNot
		}
		if len(args) == 1 {
			for _, element := range v.Elements {
				all = min(all, h.fit(args[0], element))
			}
		}
		return all
	case runtime.Dict:
		if name != "dict" {
			return fitsNot
		}
		if len(args) == 2 {
			for _, entry := range v.ForEachEntry {
				if h.fit(args[0], entry.Key) != fitsAsIs {
					return fitsNot
				}
				all = min(all, h.fit(args[1], entry.Value))
			}
		}
		return all
	case runtime.SmallInt, runtime.Int, runtime.Decimal, runtime.Float:
		if name == val.TypeName() {
			return fitsAsIs
		}
		if converted, err := convertParsedNumber(val, name, nil); err == nil && converted.TypeName() == name {
			return fitsBuilt
		}
		return fitsNot
	case runtime.String:
		if name == "decimal" && decimalText().MatchString(v.Value) {
			return fitsBuilt
		}
	}
	if name == val.TypeName() {
		return fitsAsIs
	}
	return fitsNot
}
