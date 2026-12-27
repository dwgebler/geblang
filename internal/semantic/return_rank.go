package semantic

import (
	"slices"
	"strings"

	"geblang/internal/runtime"
)

// returnRank is runtime.RankReturn for an overload whose return type is already known to suit expected.
func (a *Analyzer) returnRank(expected typeInfo, overload methodInfo) runtime.ReturnRank {
	declared := overload.returnType
	if overload.openReturn != nil {
		declared = *overload.openReturn
	}
	params := map[string]bool{}
	for _, param := range overload.typeParams {
		params[strings.ToLower(param.name)] = true
	}
	fit := runtime.ReturnExact
	if overload.async && !overload.generator {
		if len(expected.args) != 1 {
			return runtime.ReturnRank{Fit: fit}
		}
		expected = expected.args[0]
	}
	within := a.returnCloseness(expected, declared, params)
	if overload.untypedReturn {
		within = runtime.ReturnOpaque
	}
	if !overload.async || overload.generator {
		fit = within
	}
	if within == runtime.ReturnExact && !isAnyType(expected) && a.sameReturn(expected, declared, params) {
		within = runtime.ReturnSame
	}
	return runtime.ReturnRank{Fit: fit, Within: within}
}

func (a *Analyzer) returnCloseness(expected, declared typeInfo, params map[string]bool) runtime.ReturnFit {
	switch {
	case isAnyType(expected):
		return runtime.ReturnExact
	case len(declared.union) > 0:
		best := runtime.ReturnOpaque
		for _, member := range declared.union {
			best = max(best, a.returnCloseness(expected, member, params))
		}
		return best
	case len(expected.union) > 0:
		best := runtime.ReturnOpaque
		for _, member := range expected.union {
			best = max(best, a.returnCloseness(member, declared, params))
		}
		return best
	case !declared.known || !expected.known || isAnyType(declared):
		return runtime.ReturnOpaque
	case params[strings.ToLower(declared.name)]:
		return runtime.ReturnExact
	case declared.name == "int" && runtime.IntWidensToName(expected.name) != "":
		return runtime.ReturnWidens
	case !a.namesSameType(expected.name, declared.name):
		return runtime.ReturnSubtype
	}
	worst := runtime.ReturnExact
	for i := range min(len(expected.args), len(declared.args)) {
		worst = min(worst, a.returnCloseness(expected.args[i], declared.args[i], params))
	}
	if worst < runtime.ReturnSubtype {
		return runtime.ReturnOpaque
	}
	return worst
}

func (a *Analyzer) sameReturn(expected, declared typeInfo, params map[string]bool) bool {
	same := func(expected, declared typeInfo) bool { return a.sameReturn(expected, declared, params) }
	if len(expected.union) > 0 || len(declared.union) > 0 {
		covers := func(wanted, offered []typeInfo) bool {
			return !slices.ContainsFunc(wanted, func(want typeInfo) bool {
				return !slices.ContainsFunc(offered, func(offer typeInfo) bool { return same(want, offer) })
			})
		}
		return covers(expected.union, declared.union) && covers(declared.union, expected.union)
	}
	if !expected.known || !declared.known || expected.nullable != declared.nullable || params[strings.ToLower(declared.name)] {
		return false
	}
	if (expected.signature == nil) != (declared.signature == nil) || expected.signature != nil && !strings.EqualFold(expected.signature.String(), declared.signature.String()) {
		return false
	}
	return a.namesSameType(expected.name, declared.name) && slices.EqualFunc(expected.args, declared.args, same)
}

// namesSameType reports two spellings of one type, each perhaps qualified by a module.
func (a *Analyzer) namesSameType(left, right string) bool {
	if left == right || isCallableTypeName(left) && isCallableTypeName(right) || a.canonicalNativeType(left) == a.canonicalNativeType(right) {
		return true
	}
	if a.sourceTypes == nil {
		return false
	}
	down, known := a.sourceTypes.extends(left, right)
	up, upKnown := a.sourceTypes.extends(right, left)
	return known && upKnown && down && up
}
