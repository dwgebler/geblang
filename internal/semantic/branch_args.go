package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// maxBranchArgVariants bounds the argument combinations tried for a call with several conditional arguments.
const maxBranchArgVariants = 32

type branchLeaf struct {
	expr   ast.Expression
	actual typeInfo
}

// checkBranchedCallArgs checks each value a conditional or `??` argument may pass, as a declaration checks each branch.
func (a *Analyzer) checkBranchedCallArgs(call *ast.CallExpression) {
	var positions []int
	var leaves [][]branchLeaf
	variants := 1
	for i, arg := range call.Arguments {
		if arg.Spread || arg.Hole {
			return
		}
		if !isBranchedValue(arg.Value) {
			continue
		}
		var options []branchLeaf
		a.eachAssignedBranch(arg.Value, func(leaf ast.Expression, actual typeInfo) {
			options = append(options, branchLeaf{expr: leaf, actual: actual})
		})
		variants *= len(options)
		if variants > maxBranchArgVariants {
			return
		}
		positions = append(positions, i)
		leaves = append(leaves, options)
	}
	if len(positions) == 0 {
		return
	}
	seen := map[Diagnostic]bool{}
	for _, d := range a.diagnostics {
		seen[d] = true
	}
	choice := make([]int, len(positions))
	for {
		if a.checkCallArgVariant(call, positions, leaves, choice, seen) {
			return
		}
		k := len(choice) - 1
		for k >= 0 {
			choice[k]++
			if choice[k] < len(leaves[k]) {
				break
			}
			choice[k] = 0
			k--
		}
		if k < 0 {
			return
		}
	}
}

// checkCallArgVariant reruns the argument checks on call with the chosen branch values substituted, keeping only new diagnostics.
func (a *Analyzer) checkCallArgVariant(call *ast.CallExpression, positions []int, leaves [][]branchLeaf, choice []int, seen map[Diagnostic]bool) bool {
	variant := *call
	variant.Arguments = append([]ast.CallArgument(nil), call.Arguments...)
	saved := a.branchTypes
	a.branchTypes = map[ast.Expression]typeInfo{}
	for k, pos := range positions {
		leaf := leaves[k][choice[k]]
		variant.Arguments[pos].Value = leaf.expr
		a.branchTypes[leaf.expr] = leaf.actual
	}
	before := len(a.diagnostics)
	a.checkTypedCollectionMethodCall(&variant)
	a.checkPrimitiveMethodCall(&variant)
	a.checkNativeCallArgTypes(&variant)
	a.checkClassMethodCall(&variant)
	a.checkImportedCallArgs(&variant)
	a.checkLocalCallArgTypes(&variant)
	a.branchTypes = saved
	kept := a.diagnostics[:before]
	for _, d := range a.diagnostics[before:] {
		if !seen[d] {
			seen[d] = true
			kept = append(kept, d)
		}
	}
	a.diagnostics = kept
	return len(kept) > before
}

// checkLocalCallArgTypes flags a call to a function or constructor of this module that no overload accepts, staying silent on generic, variadic or unknown positions.
func (a *Analyzer) checkLocalCallArgTypes(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	var overloads []methodInfo
	var classParams []string
	if cls, isClass := a.classes[ident.Value]; isClass {
		if bound, found := a.lookup(ident.Value); found && bound.name != cls.name {
			return
		}
		overloads, classParams = cls.overloads(strings.ToLower(cls.name), true), cls.typeParams
	} else {
		if bound, found := a.lookup(ident.Value); found && bound.functionDeclaration == nil {
			return
		}
		overloads = a.functions[strings.ToLower(ident.Value)]
	}
	if len(overloads) == 0 {
		return
	}
	args := make([]typeInfo, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			return
		}
		args[i] = a.expressionTypeName(arg.Value)
	}
	expected := ""
	for _, overload := range overloads {
		if overload.variadic || len(args) < overload.minArgs || len(args) > len(overload.parameters) {
			continue
		}
		rejected := false
		for i, param := range overload.parameters[:len(args)] {
			if isGenericParam(param, overload.typeParams, classParams) {
				continue
			}
			if a.writeRejected(param, call.Arguments[i].Value, args[i]) {
				rejected = true
				break
			}
		}
		if !rejected {
			return
		}
		if expected == "" {
			expected = displayTypeInfos(overload.parameters)
		}
	}
	if expected == "" {
		return
	}
	a.errorAt(ident.Token, "no matching overload for %s: got (%s), expected (%s)", ident.Value, displayTypeInfos(args), expected)
}

func isGenericParam(param typeInfo, own []typeParam, class []string) bool {
	for _, tp := range own {
		if strings.EqualFold(tp.name, param.name) {
			return true
		}
	}
	for _, name := range class {
		if strings.EqualFold(name, param.name) {
			return true
		}
	}
	for _, nested := range append(append([]typeInfo(nil), param.args...), param.union...) {
		if isGenericParam(nested, own, class) {
			return true
		}
	}
	return false
}
