package semantic

import "strings"

// constraintRuledOut reports a type that no value of can satisfy constraint. A type parameter of the enclosing code is judged by its own constraint, and one its constraint leaves open is checked when the call runs.
func (a *Analyzer) constraintRuledOut(constraint, bound typeInfo) bool {
	bounds := a.typeParamBounds[bound.name]
	if a.typeParamScope[bound.name] == 0 || len(bounds) == 0 {
		return !a.isAssignableType(constraint.name, bound.name)
	}
	own := bounds[len(bounds)-1]
	return a.boundRulesOut(constraint, own, len(a.typeParamBounds))
}

func (a *Analyzer) boundRulesOut(constraint, own typeInfo, depth int) bool {
	if len(own.union) > 0 {
		for _, member := range own.union {
			if !a.boundRulesOut(constraint, member, depth) {
				return false
			}
		}
		return true
	}
	for _, member := range own.intersection {
		if a.boundRulesOut(constraint, member, depth) {
			return true
		}
	}
	if !own.known || strings.EqualFold(own.name, "any") || depth < 0 {
		return false
	}
	if bounds := a.typeParamBounds[own.name]; a.typeParamScope[own.name] > 0 && len(bounds) > 0 {
		return a.boundRulesOut(constraint, bounds[len(bounds)-1], depth-1)
	}
	if a.isAssignableType(constraint.name, own.name) || a.isAssignableType(own.name, constraint.name) {
		return false
	}
	// A subclass can implement any interface, but it cannot descend from two unrelated classes.
	return a.staticKind(own.name) == "primitive" || (a.isClassName(own.name) && a.isClassName(constraint.name))
}
