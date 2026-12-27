package runtime

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// ReturnFit ranks how well an overload's declared return type suits the type a call site expects.
type ReturnFit int

const (
	ReturnMisfit ReturnFit = iota
	// ReturnOpaque leaves the answer to the returned value, as for a declared any.
	ReturnOpaque
	ReturnWidens
	ReturnSubtype
	ReturnExact
)

// OverloadPasses orders the choice among overloads of a function: any that takes the arguments as they are and may return the expected type beats one that widens.
var OverloadPasses = []struct {
	Widen bool
	Fit   ReturnFit
}{
	{false, ReturnExact},
	{false, ReturnSubtype},
	{false, ReturnWidens},
	{false, ReturnOpaque},
	{true, ReturnExact},
	{true, ReturnSubtype},
	{true, ReturnWidens},
	{true, ReturnOpaque},
}

// ReturnRank orders tied overloads: by how their return type fits, then by whether it is exactly the expected type.
type ReturnRank struct {
	Fit ReturnFit
	// Within tells apart overloads of one fit; an async one is told apart by what its task gives.
	Within ReturnFit
}

// ReturnSame, used only within a rank, is above ReturnExact, which also covers a type that differs in nullability or by a type parameter.
const ReturnSame = ReturnExact + 1

func (r ReturnRank) above(other ReturnRank) bool {
	return r.Fit > other.Fit || r.Fit == other.Fit && r.Within > other.Within
}

// ClosestReturn is the one of count tied overloads whose return type ranks highest, or -1 when none fits or several rank equally.
func ClosestReturn(count int, rank func(int) ReturnRank) int {
	pick, best := -1, ReturnRank{}
	for i := range count {
		switch found := rank(i); {
		case found.above(best):
			pick, best = i, found
		case found == best:
			pick = -1
		}
	}
	return pick
}

// FitCall is FitReturn for a call of an overload declared to return declared, which starts a task when async.
func FitCall(expected, declared *ast.TypeRef, typeParams map[string]bool, async bool, types ReturnTypes) ReturnFit {
	fit := FitReturn(expected, declared, typeParams, types)
	if async {
		fit = max(fit, FitReturn(expected, taskType, nil, types))
	}
	return fit
}

// RankReturn ranks what FitCall fits.
func RankReturn(expected, declared *ast.TypeRef, typeParams map[string]bool, async bool, types ReturnTypes) ReturnRank {
	within := func(expected *ast.TypeRef, fit ReturnFit) ReturnFit {
		if fit == ReturnExact && expected != nil && !isAnyType(expected) && sameReturn(expected, declared, typeParams, types) {
			return ReturnSame
		}
		return fit
	}
	fit := FitCall(expected, declared, typeParams, async, types)
	if async && expected != nil && len(expected.Arguments) == 1 && fit > FitReturn(expected, declared, typeParams, types) {
		expected = expected.Arguments[0]
		return ReturnRank{Fit: fit, Within: within(expected, FitReturn(expected, declared, typeParams, types))}
	}
	return ReturnRank{Fit: fit, Within: within(expected, fit)}
}

var taskType = &ast.TypeRef{Name: "Task", CanonicalName: "Task"}

// sameReturn reports that declared is the expected type itself, nullability included. A type parameter or any never is.
func sameReturn(expected, declared *ast.TypeRef, typeParams map[string]bool, types ReturnTypes) bool {
	if expected == nil || declared == nil {
		return false
	}
	expected, declared = ExpandListAliasRef(expected), ExpandListAliasRef(declared)
	if expected.Operator == "&" || declared.Operator == "&" {
		return expected.Operator == declared.Operator && sameOperands(expected.FlattenOperands(), declared.FlattenOperands(), typeParams, types)
	}
	return sameOperands(alternatives(expected), alternatives(declared), typeParams, types)
}

// alternatives lists the types a union or a nullable type offers, null among them.
func alternatives(ref *ast.TypeRef) []*ast.TypeRef {
	operands, null := []*ast.TypeRef{ref}, false
	if ref.Operator == "|" {
		operands = ref.FlattenOperands()
	}
	out := make([]*ast.TypeRef, 0, len(operands)+1)
	for _, operand := range operands {
		if operand.Nullable || operand.Operator == "" && operand.Name == "null" {
			null = true
		}
		if operand.Operator == "" && operand.Name == "null" {
			continue
		}
		plain := *operand
		plain.Nullable = false
		out = append(out, &plain)
	}
	if null {
		out = append(out, &ast.TypeRef{Name: "null"})
	}
	return out
}

func sameOperands(expected, declared []*ast.TypeRef, typeParams map[string]bool, types ReturnTypes) bool {
	covers := func(wanted, offered []*ast.TypeRef, same func(wanted, offered *ast.TypeRef) bool) bool {
		return !slices.ContainsFunc(wanted, func(want *ast.TypeRef) bool {
			return !slices.ContainsFunc(offered, func(offer *ast.TypeRef) bool { return same(want, offer) })
		})
	}
	same := func(expected, declared *ast.TypeRef) bool {
		return sameNamedReturn(expected, declared, typeParams, types)
	}
	return covers(expected, declared, same) && covers(declared, expected, func(declared, expected *ast.TypeRef) bool { return same(expected, declared) })
}

func sameNamedReturn(expected, declared *ast.TypeRef, typeParams map[string]bool, types ReturnTypes) bool {
	switch {
	case expected.Operator != "" || declared.Operator != "":
		return expected.Operator == declared.Operator && sameReturn(expected, declared, typeParams, types)
	case typeParams[strings.ToLower(declared.Name)] || len(expected.Arguments) != len(declared.Arguments):
		return false
	case ast.IsCallableTypeName(expected.Name) && ast.IsCallableTypeName(declared.Name):
		return sameSignature(expected, declared, typeParams, types)
	case isTypeKeyword(expected.Name) || isTypeKeyword(declared.Name):
		if expected.Name != declared.Name {
			return false
		}
	default:
		module, name, known := types.ExpectedIdentity(expected)
		declaredModule, declaredName, declaredKnown := types.DeclaredIdentity(declared)
		if known != declaredKnown {
			return false
		}
		if known && !(strings.EqualFold(name, declaredName) && moduleIdentityEqual(module, declaredModule)) || !known && !strings.EqualFold(expected.Name, declared.Name) {
			return false
		}
	}
	return slices.EqualFunc(expected.Arguments, declared.Arguments, func(expected, declared *ast.TypeRef) bool {
		return sameReturn(expected, declared, typeParams, types)
	})
}

func sameSignature(expected, declared *ast.TypeRef, typeParams map[string]bool, types ReturnTypes) bool {
	if expected.Signature != declared.Signature || !expected.Signature {
		return expected.Signature == declared.Signature
	}
	same := func(expected, declared *ast.TypeRef) bool { return sameReturn(expected, declared, typeParams, types) }
	return slices.EqualFunc(expected.Params, declared.Params, same) && (expected.Return == declared.Return || same(expected.Return, declared.Return))
}

// ReturnTypes resolves the names a call site and an overload write, each in its own scope.
type ReturnTypes interface {
	ExpectedIdentity(ref *ast.TypeRef) (module, name string, ok bool)
	DeclaredIdentity(ref *ast.TypeRef) (module, name string, ok bool)
	// DeclaredNominal is the *Class, *Interface or *EnumDef that ref names, or nil.
	DeclaredNominal(ref *ast.TypeRef) Value
}

// FitReturn ranks declared against expected; typeParams holds the overload's own type parameters in lower case.
func FitReturn(expected, declared *ast.TypeRef, typeParams map[string]bool, types ReturnTypes) ReturnFit {
	if expected == nil || isAnyType(expected) {
		return ReturnExact
	}
	if declared == nil || isAnyType(declared) {
		return ReturnOpaque
	}
	expected, declared = ExpandListAliasRef(expected), ExpandListAliasRef(declared)
	fit := func(expected, declared *ast.TypeRef) ReturnFit {
		return FitReturn(expected, declared, typeParams, types)
	}
	if declared.Operator != "" {
		declared = declared.NullableFormIf(declared.Nullable)
		return max(fit(expected, declared.Left), fit(expected, declared.Right))
	}
	if declared.Nullable {
		plain := *declared
		plain.Nullable = false
		if found := fit(expected, &plain); found != ReturnWidens {
			return found
		}
		return ReturnMisfit
	}
	if strings.EqualFold(declared.Name, "null") {
		if acceptsNull(expected) {
			return ReturnExact
		}
		return ReturnMisfit
	}
	if typeParams[strings.ToLower(declared.Name)] {
		return ReturnExact
	}
	switch expected.Operator {
	case "|":
		return max(fit(expected.Left, declared), fit(expected.Right, declared))
	case "&":
		return min(fit(expected.Left, declared), fit(expected.Right, declared))
	}
	if isTypeKeyword(declared.Name) {
		return fitBuiltinReturn(expected, declared, fit)
	}
	return fitNominalReturn(expected, declared, fit, types)
}

// isTypeKeyword reports a built-in type; any other letter case names a user type, since checking lower-cases the rest.
func isTypeKeyword(name string) bool {
	return ast.IsBuiltinTypeName(name) && name == strings.ToLower(name)
}

func fitBuiltinReturn(expected, declared *ast.TypeRef, fit func(expected, declared *ast.TypeRef) ReturnFit) ReturnFit {
	want, have := expected.Name, declared.Name
	if isTypeKeyword(want) && ast.IsCallableTypeName(want) {
		switch {
		case !ast.IsCallableTypeName(have):
			return ReturnMisfit
		case expected.Signature && declared.Signature && !SignatureFits(expected, ShapeFromSignatureType(declared), nil):
			return ReturnOpaque
		}
		return ReturnExact
	}
	if want == have {
		return fitReturnArguments(expected, declared, fit)
	}
	if have == "int" && IntWidensToName(want) != "" {
		return ReturnWidens
	}
	switch {
	case want == "generator" && have == "iterable":
		return ReturnOpaque
	case want == "iterable":
		switch have {
		case "generator", "list", "set":
			return min(ReturnSubtype, fitReturnArguments(expected, declared, fit))
		case "dict", "range", "string":
			return ReturnSubtype
		}
	}
	return ReturnMisfit
}

func fitNominalReturn(expected, declared *ast.TypeRef, fit func(expected, declared *ast.TypeRef) ReturnFit, types ReturnTypes) ReturnFit {
	if isTypeKeyword(expected.Name) {
		switch want := expected.Name; {
		case want == "iterable":
			if declaresMethod(types.DeclaredNominal(declared), "__iter", "__next") {
				return ReturnSubtype
			}
			return ReturnOpaque
		case ast.IsCallableTypeName(want):
			nominal := types.DeclaredNominal(declared)
			if declaresMethod(nominal, "__invoke") {
				return ReturnSubtype
			}
			if nominal == nil {
				return ReturnOpaque
			}
		}
		return ReturnMisfit
	}
	module, name, known := types.ExpectedIdentity(expected)
	declaredModule, declaredName, declaredKnown := types.DeclaredIdentity(declared)
	if !known || !declaredKnown {
		switch {
		case !known && !declaredKnown && strings.EqualFold(expected.Name, declared.Name):
			return fitReturnArguments(expected, declared, fit)
		case !known && IsLanguageTypeName(expected.Name), !declaredKnown && IsLanguageTypeName(declared.Name):
			return ReturnMisfit
		}
		return ReturnOpaque
	}
	if strings.EqualFold(name, declaredName) && moduleIdentityEqual(module, declaredModule) {
		return fitReturnArguments(expected, declared, fit)
	}
	descends := false
	switch nominal := types.DeclaredNominal(declared).(type) {
	case *Class:
		descends = InstanceClassMatchesExact(nominal, module, name)
	case *Interface:
		descends = InterfaceMatchesExact(nominal, module, name)
	case *EnumDef:
		descends = EnumMatchesExact(nominal, module, name)
	}
	if descends {
		return ReturnSubtype
	}
	return ReturnMisfit
}

// fitReturnArguments never reports a misfit: the write that follows checks the elements and names the mismatch.
func fitReturnArguments(expected, declared *ast.TypeRef, fit func(expected, declared *ast.TypeRef) ReturnFit) ReturnFit {
	worst := ReturnExact
	for i := range min(len(expected.Arguments), len(declared.Arguments)) {
		worst = min(worst, fit(expected.Arguments[i], declared.Arguments[i]))
	}
	if worst < ReturnSubtype {
		return ReturnOpaque
	}
	return worst
}

func declaresMethod(nominal Value, names ...string) bool {
	switch nominal := nominal.(type) {
	case *Class:
		for class := nominal; class != nil; class = class.Parent {
			for _, name := range names {
				if len(class.Methods[name]) > 0 || len(class.MethodMetadata[name]) > 0 {
					return true
				}
			}
			for _, iface := range class.Implements {
				if declaresMethod(iface, names...) {
					return true
				}
			}
		}
	case *Interface:
		if nominal == nil {
			return false
		}
		for _, method := range nominal.Methods {
			for _, name := range names {
				if strings.EqualFold(method.Name.Value, name) {
					return true
				}
			}
		}
		for _, parent := range nominal.Parents {
			if declaresMethod(parent, names...) {
				return true
			}
		}
	}
	return false
}
