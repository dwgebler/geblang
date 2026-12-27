package evaluator

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// intLiteralMask marks positional integer-literal arguments; nil when there are none or args are named/spread.
func intLiteralMask(call *ast.CallExpression) []bool {
	if call == nil {
		return nil
	}
	mask := make([]bool, len(call.Arguments))
	found := false
	for i, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return nil
		}
		if ast.IsIntegerLiteral(arg.Value) {
			mask[i] = true
			found = true
		}
	}
	if !found {
		return nil
	}
	return mask
}

// branchLiteralArgs records which arguments of the last evaluated call yielded an integer-literal result branch.
type branchLiteralArgs struct {
	call  *ast.CallExpression
	taken []bool
}

func (e *Evaluator) evalCallArg(call *ast.CallExpression, i int, env *runtime.Environment, expected *ast.TypeRef, taken *[]bool) (runtime.Value, error) {
	arg := call.Arguments[i]
	if arg.Spread || !ast.IsBranchIntegerLiteral(arg.Value) {
		return e.evalExpressionWithExpectedType(arg.Value, env, expected)
	}
	hit := false
	e.literalResult = &hit
	value, err := e.evalExpressionWithExpectedType(arg.Value, env, expected)
	e.literalResult = nil
	if hit {
		if *taken == nil {
			*taken = make([]bool, len(call.Arguments))
		}
		(*taken)[i] = true
	}
	return value, err
}

// callLiteralMask is intLiteralMask plus the branch arguments that yielded an integer literal on this evaluation.
func (e *Evaluator) callLiteralMask(call *ast.CallExpression) []bool {
	branch := e.branchLiterals
	e.branchLiterals = branchLiteralArgs{}
	if call == nil {
		return nil
	}
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return nil
		}
	}
	mask := intLiteralMask(call)
	if branch.call != call || branch.taken == nil {
		return mask
	}
	if mask == nil {
		mask = make([]bool, len(call.Arguments))
	}
	for i, hit := range branch.taken {
		mask[i] = mask[i] || hit
	}
	return mask
}

// literalOverloads collects the overloads that take a call with the fewest integer literals converted.
type literalOverloads struct {
	fns   []runtime.Function
	args  [][]runtime.Value
	count int
}

func (o *literalOverloads) add(fn runtime.Function, args []runtime.Value, count int) {
	if count == 0 || len(o.fns) > 0 && count > o.count {
		return
	}
	if count != o.count {
		o.fns, o.args, o.count = nil, nil, count
	}
	o.fns, o.args = append(o.fns, fn), append(o.args, args)
}

func (e *Evaluator) pickLiteralOverload(o literalOverloads, expected *ast.TypeRef) (runtime.Function, []runtime.Value, bool) {
	pick := 0
	if len(o.fns) != 1 {
		pick = e.preferredOverload(o.fns, expected)
	}
	if pick < 0 {
		return runtime.Function{}, nil, false
	}
	return o.fns[pick], o.args[pick], true
}

// overloadWithTypedLiterals retries with float/decimal-typed int literals, fewest conversions winning; false on none or a tie.
func (e *Evaluator) overloadWithTypedLiterals(overloads []runtime.Function, args []runtime.Value, mask []bool, this *runtime.Instance, expected *ast.TypeRef) (runtime.Function, []runtime.Value, bool) {
	var closest literalOverloads
	for _, fn := range overloads {
		if !functionAcceptsPositionalArgs(fn, len(args)) {
			continue
		}
		converted := append([]runtime.Value(nil), args...)
		count := typeLiteralArgs(fn, converted, mask, this)
		bound := make([]runtime.Value, len(fn.CallParameters()))
		copy(bound, converted)
		if functionArgumentsMatch(fn, bound) {
			closest.add(fn, converted, count)
		}
	}
	return e.pickLiteralOverload(closest, expected)
}

// overloadWithNamedLiterals is overloadWithTypedLiterals for a call with named arguments; literal marks them in call order.
func (e *Evaluator) overloadWithNamedLiterals(overloads []runtime.Function, provided []evaluatedCallArg, literal []bool, this *runtime.Instance, expected *ast.TypeRef) (runtime.Function, []runtime.Value, bool) {
	var closest literalOverloads
	for _, fn := range overloads {
		bound, _, ok := bindEvaluatedFunctionCallArgumentsDetail(fn, provided)
		if !ok {
			continue
		}
		mask := make([]bool, len(bound))
		for slot, position := range argumentSlots(fn, provided) {
			mask[slot] = position >= 0 && literal[position]
		}
		if count := typeLiteralArgs(fn, bound, mask, this); functionArgumentsMatch(fn, bound) {
			closest.add(fn, bound, count)
		}
	}
	return e.pickLiteralOverload(closest, expected)
}

// argumentSlots is the position in the call of the argument each parameter of fn takes, -1 for a default.
func argumentSlots(fn runtime.Function, provided []evaluatedCallArg) []int {
	positions := slices.Clone(provided)
	for i := range positions {
		positions[i].value = runtime.SmallInt{Value: int64(i)}
	}
	bound, _, ok := bindEvaluatedFunctionCallArgumentsDetail(fn, positions)
	if !ok {
		return nil
	}
	slots := make([]int, len(bound))
	for slot, value := range bound {
		slots[slot] = -1
		if position, filled := value.(runtime.SmallInt); filled {
			slots[slot] = int(position.Value)
		}
	}
	return slots
}

// writtenLiterals marks the arguments of a call without spreads that are integer literals, or branches that yielded one; nil when none is.
func (e *Evaluator) writtenLiterals(call *ast.CallExpression) []bool {
	literal, found := make([]bool, len(call.Arguments)), false
	for i, arg := range call.Arguments {
		if arg.Spread {
			return nil
		}
		literal[i] = ast.IsIntegerLiteral(arg.Value) || e.branchLiterals.call == call && e.branchLiterals.taken != nil && e.branchLiterals.taken[i]
		found = found || literal[i]
	}
	if !found {
		return nil
	}
	return literal
}

// namesClass reports a call that names its class directly or as parent, not through a value that holds it.
func namesClass(call *ast.CallExpression, class *runtime.Class) bool {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok {
		return false
	}
	object, ok := selector.Object.(*ast.Identifier)
	return ok && (object.Value == "parent" || object.Value == class.Name)
}

// widenLiteralsForReturn types integer literals by the overload to run when no overload that takes them as ints returns a fitting type.
func (e *Evaluator) widenLiteralsForReturn(class *runtime.Class, overloads []runtime.Function, call *ast.CallExpression, provided []evaluatedCallArg, expected *ast.TypeRef) []evaluatedCallArg {
	literal := e.writtenLiterals(call)
	named := literal != nil && namesClass(call, class)
	if literal == nil {
		literal = ast.SpreadIntegerLiterals(call.Arguments)
	}
	if literal == nil || len(provided) != len(literal) || !slices.ContainsFunc(overloads, func(fn runtime.Function) bool { return fn.DefinitionModule == e.currentModule }) {
		return provided
	}
	var fitting []runtime.Function
	for _, fn := range overloads {
		args, _, ok := bindEvaluatedFunctionCallArgumentsDetail(fn, provided)
		if !ok || e.returnFit(fn, expected) == runtime.ReturnMisfit {
			continue
		}
		if functionArgumentsFit(fn, args, false) {
			return provided
		}
		if functionArgumentsFit(fn, args, true) {
			fitting = append(fitting, fn)
		}
	}
	if len(fitting) > 0 {
		return widenLiteralsForSole(fitting, provided, literal)
	}
	if !named {
		return provided
	}
	for ancestor := class.Parent; ancestor != nil; ancestor = ancestor.Parent {
		if ancestor.DefinitionModule != e.currentModule && !runtime.IsBuiltinClass(ancestor) {
			return provided
		}
	}
	var closest []runtime.Function
	fewest := len(provided) + 1
	for _, fn := range overloads {
		widened, count := widenLiteralsFor(fn, provided, literal)
		if count == 0 || count > fewest {
			continue
		}
		if args, _, ok := bindEvaluatedFunctionCallArgumentsDetail(fn, widened); !ok || !functionArgumentsFit(fn, args, true) {
			continue
		}
		if count < fewest {
			fewest, closest = count, nil
		}
		closest = append(closest, fn)
	}
	return widenLiteralsForSole(closest, provided, literal)
}

func widenLiteralsForSole(matches []runtime.Function, provided []evaluatedCallArg, literal []bool) []evaluatedCallArg {
	if derived := mostDerivedOverloads(matches); len(derived) == 1 {
		provided, _ = widenLiteralsFor(matches[derived[0]], provided, literal)
	}
	return provided
}

// widenLiteralsFor converts the marked arguments whose parameter in fn is float or decimal, and counts them.
func widenLiteralsFor(fn runtime.Function, provided []evaluatedCallArg, literal []bool) ([]evaluatedCallArg, int) {
	params := fn.CallParameters()
	widened, count := slices.Clone(provided), 0
	for slot, position := range argumentSlots(fn, provided) {
		if position < 0 || !literal[position] || len(params) == 0 {
			continue
		}
		target := ast.IntegerLiteralTarget(params[min(slot, len(params)-1)].Type)
		if target != "float" && target != "decimal" {
			continue
		}
		// An argument hint may have typed the literal already; it still counts as converted.
		current := widened[position].value
		if current.TypeName() == target {
			count++
		} else if target != "float" || runtime.IntFitsFloat(current) {
			if converted, err := castValue(current, target); err == nil {
				widened[position].value = converted
				count++
			}
		}
	}
	return widened, count
}

// selectOverloadWithLiterals is selectOverload with integer literals typed by the chosen or fewest-conversion overload.
func (e *Evaluator) selectOverloadWithLiterals(label string, overloads []runtime.Function, args []runtime.Value, mask []bool, this *runtime.Instance) (runtime.Function, []runtime.Value, error) {
	fn, err := selectOverload(label, overloads, args)
	if mask == nil {
		if err != nil && strings.HasPrefix(err.Error(), "no matching overload") {
			err = singleOverloadMismatch(overloads, args, this, err)
		}
		return fn, args, err
	}
	if err == nil {
		typeLiteralArgs(fn, args, mask, this)
		return fn, args, nil
	}
	if typed, converted, ok := e.overloadWithTypedLiterals(overloads, args, mask, this, nil); ok {
		return typed, converted, nil
	}
	if strings.HasPrefix(err.Error(), "no matching overload") {
		err = singleOverloadMismatch(overloads, args, this, err)
	}
	return fn, args, err
}

// singleOverloadMismatch replaces a no-match error with the lone candidate's precise parameter TypeError.
func singleOverloadMismatch(overloads []runtime.Function, args []runtime.Value, this *runtime.Instance, err error) error {
	if len(overloads) != 1 || !functionAcceptsPositionalArgs(overloads[0], len(args)) {
		return err
	}
	bound := make([]runtime.Value, len(overloads[0].CallParameters()))
	copy(bound, args)
	if precise := functionArgumentsMatchError(overloads[0], bound, this); precise != nil {
		return precise
	}
	return err
}

// typeLiteralArgs converts integer-literal args whose parameter is float or decimal, directly or via a bound type parameter.
func typeLiteralArgs(fn runtime.Function, args []runtime.Value, mask []bool, this *runtime.Instance) int {
	var bindings map[string]string
	if this != nil {
		bindings = this.TypeBindings
		if fn.DefaultOwnerName != "" {
			bindings = receiverTypeBindings(fn, this)
		} else if fn.OwnerClass != nil {
			bindings = runtime.DeclaringClassBindings(this, fn.OwnerClass)
		}
	}
	count := 0
	for i := range args {
		if i >= len(mask) || !mask[i] || i >= len(fn.Parameters) || fn.Parameters[i].Type == nil {
			continue
		}
		ref, _ := runtime.SubstituteTypeBindings(fn.Parameters[i].Type, withoutShadowedTypeParams(bindings, fn.TypeParameters), parseBoundTypeRefOrNil)
		target := ast.IntegerLiteralTarget(ref)
		if target != "float" && target != "decimal" {
			continue
		}
		switch args[i].(type) {
		case runtime.Int, runtime.SmallInt:
			if target == "float" && !runtime.IntFitsFloat(args[i]) {
				continue
			}
			if value, err := castValue(args[i], target); err == nil {
				args[i] = value
				count++
			}
		}
	}
	return count
}

// shadowsClassTypeParameter reports a method-level generic that reuses a class type parameter's name.
func shadowsClassTypeParameter(params []string, name string) bool {
	count := 0
	for _, param := range params {
		if strings.EqualFold(param, name) {
			count++
		}
	}
	return count > 1
}

// withoutShadowedTypeParams drops class bindings that a method-level generic of the same name hides.
func withoutShadowedTypeParams(bindings map[string]string, params []string) map[string]string {
	if len(bindings) == 0 || len(params) < 2 {
		return bindings
	}
	var out map[string]string
	for _, param := range params {
		if !shadowsClassTypeParameter(params, param) {
			continue
		}
		for key := range bindings {
			if !strings.EqualFold(key, param) {
				continue
			}
			if out == nil {
				out = make(map[string]string, len(bindings))
				for k, v := range bindings {
					out[k] = v
				}
			}
			delete(out, key)
		}
	}
	if out == nil {
		return bindings
	}
	return out
}
