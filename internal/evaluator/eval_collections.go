package evaluator

import (
	"bytes"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"math/big"
	"sort"
	"strings"
)

func collectionsLength(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	switch value := args[0].(type) {
	case *runtime.List:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.Dict:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.Set:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.String:
		return runtime.SmallInt{Value: int64(len([]rune(value.Value)))}, nil
	case runtime.Bytes:
		return runtime.SmallInt{Value: int64(len(value.Value))}, nil
	default:
		return nil, fmt.Errorf("%s does not support %s", call.Callee.String(), args[0].TypeName())
	}
}

func collectionsIsEmpty(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	length, err := collectionsLength(call, args)
	if err != nil {
		return nil, err
	}
	switch n := length.(type) {
	case runtime.SmallInt:
		return runtime.Bool{Value: n.Value == 0}, nil
	case runtime.Int:
		return runtime.Bool{Value: n.Value.Sign() == 0}, nil
	}
	return runtime.Bool{Value: false}, nil
}

func (e *Evaluator) collectionsContains(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects collection and value", call.Callee.String())
	}
	switch value := args[0].(type) {
	case *runtime.List:
		for _, element := range value.Items() {
			eq, err := e.valuesEqual(element, args[1])
			if err != nil {
				return nil, err
			}
			if eq {
				return runtime.Bool{Value: true}, nil
			}
		}
		return runtime.Bool{Value: false}, nil
	case runtime.Dict:
		_, ok := value.GetEntry(native.DictKey(args[1]))
		return runtime.Bool{Value: ok}, nil
	case runtime.Set:
		_, ok := value.Lookup(native.DictKey(args[1]))
		return runtime.Bool{Value: ok}, nil
	case runtime.String:
		needle, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s string needle must be string", call.Callee.String())
		}
		return runtime.Bool{Value: strings.Contains(value.Value, needle.Value)}, nil
	case runtime.Bytes:
		needle, ok := args[1].(runtime.Bytes)
		if !ok {
			return nil, fmt.Errorf("%s bytes needle must be bytes", call.Callee.String())
		}
		return runtime.Bool{Value: bytes.Contains(value.Value, needle.Value)}, nil
	default:
		return nil, fmt.Errorf("%s does not support %s", call.Callee.String(), args[0].TypeName())
	}
}

func collectionsReverse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	switch value := args[0].(type) {
	case *runtime.List:
		items := value.Items()
		out := make([]runtime.Value, len(items))
		for i := range items {
			out[len(items)-1-i] = items[i]
		}
		return &runtime.List{Elements: out}, nil
	case runtime.String:
		runes := []rune(value.Value)
		for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
			runes[i], runes[j] = runes[j], runes[i]
		}
		return runtime.String{Value: string(runes)}, nil
	case runtime.Bytes:
		out := append([]byte(nil), value.Value...)
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return runtime.Bytes{Value: out}, nil
	default:
		return nil, fmt.Errorf("%s does not support %s", call.Callee.String(), args[0].TypeName())
	}
}

func (e *Evaluator) collectionsSort(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s expects list", call.Callee.String())
	}
	out := append([]runtime.Value(nil), list.Items()...)
	var compareErr error
	sort.SliceStable(out, func(i, j int) bool {
		if compareErr != nil {
			return false
		}
		cmp, err := e.compareForOrdering(out[i], out[j])
		if err != nil {
			compareErr = err
			return false
		}
		return cmp < 0
	})
	if compareErr != nil {
		return nil, compareErr
	}
	return &runtime.List{Elements: out}, nil
}

func collectionsJoin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects list and separator", call.Callee.String())
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s expects list", call.Callee.String())
	}
	sep, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s separator must be string", call.Callee.String())
	}
	items := list.Items()
	parts := make([]string, 0, len(items))
	for _, element := range items {
		if text, ok := element.(runtime.String); ok {
			parts = append(parts, text.Value)
		} else {
			parts = append(parts, element.Inspect())
		}
	}
	joined, err := native.JoinStrings("collections.join", parts, sep.Value)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: joined}, nil
}

type collectionsIterator struct {
	next  func(stepper any) (runtime.Value, bool, error)
	close func(stepper any) error
}

// closeWith closes the source; an error its cleanup raises replaces err.
func (it collectionsIterator) closeWith(stepper any, err error) error {
	if it.close == nil {
		return err
	}
	if cerr := it.close(stepper); cerr != nil {
		return cerr
	}
	return err
}

func collectionsIntArg(value runtime.Value, label string) (*big.Int, error) {
	intValue, ok := native.IntValueToBigInt(value)
	if !ok {
		return nil, fmt.Errorf("%s must be int", label)
	}
	return new(big.Int).Set(intValue), nil
}

func collectionsRangeContains(current, end, step *big.Int, exclusive bool) bool {
	cmp := current.Cmp(end)
	if step.Sign() > 0 {
		if exclusive {
			return cmp < 0
		}
		return cmp <= 0
	}
	if exclusive {
		return cmp > 0
	}
	return cmp >= 0
}

func collectionsIteratorFor(value runtime.Value, label string) (collectionsIterator, error) {
	switch v := value.(type) {
	case *runtime.List:
		index := 0
		return collectionsIterator{next: func(any) (runtime.Value, bool, error) {
			next, ok := v.At(index)
			if !ok {
				return nil, false, nil
			}
			index++
			return next, true, nil
		}}, nil
	case *runtime.Generator:
		return collectionsIterator{next: v.NextFor, close: v.CloseFor}, nil
	case runtime.Range:
		current := new(big.Int).Set(v.Start)
		end := new(big.Int).Set(v.End)
		step := new(big.Int).Set(v.Step)
		return collectionsIterator{next: func(any) (runtime.Value, bool, error) {
			if !collectionsRangeContains(current, end, step, v.Exclusive) {
				return nil, false, nil
			}
			out := runtime.Int{Value: new(big.Int).Set(current)}
			current.Add(current, step)
			return out, true, nil
		}}, nil
	default:
		return collectionsIterator{}, fmt.Errorf("%s expects iterable", label)
	}
}

func collectionsRange(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects end, optional start/end, or start/end/step", call.Callee.String())
	}
	start := big.NewInt(0)
	end, err := collectionsIntArg(args[0], call.Callee.String()+" end")
	if err != nil {
		return nil, err
	}
	if len(args) >= 2 {
		start, err = collectionsIntArg(args[0], call.Callee.String()+" start")
		if err != nil {
			return nil, err
		}
		end, err = collectionsIntArg(args[1], call.Callee.String()+" end")
		if err != nil {
			return nil, err
		}
	}
	step := big.NewInt(1)
	if len(args) == 3 {
		step, err = collectionsIntArg(args[2], call.Callee.String()+" step")
		if err != nil {
			return nil, err
		}
		if step.Sign() == 0 {
			return nil, fmt.Errorf("%s step cannot be zero", call.Callee.String())
		}
	}
	current := new(big.Int).Set(start)
	return runtime.NewGenerator(func() (runtime.Value, bool, error) {
		if !collectionsRangeContains(current, end, step, true) {
			return nil, false, nil
		}
		out := runtime.Int{Value: new(big.Int).Set(current)}
		current.Add(current, step)
		return out, true, nil
	}), nil
}

func collectionsTake(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects iterable and count", call.Callee.String())
	}
	source, err := collectionsIteratorFor(args[0], call.Callee.String())
	if err != nil {
		return nil, err
	}
	count, err := collectionsIntArg(args[1], call.Callee.String()+" count")
	if err != nil {
		return nil, err
	}
	if count.Sign() < 0 {
		return nil, fmt.Errorf("%s count cannot be negative", call.Callee.String())
	}
	remaining := new(big.Int).Set(count)
	return runtime.NewSteppedGenerator(func(stepper any) (runtime.Value, bool, error) {
		if remaining.Sign() <= 0 {
			return nil, false, source.closeWith(stepper, nil)
		}
		next, ok, err := source.next(stepper)
		if err != nil || !ok {
			if err = source.closeWith(stepper, err); err != nil {
				return nil, false, err
			}
			return next, ok, nil
		}
		remaining.Sub(remaining, big.NewInt(1))
		return next, true, nil
	}, func(stepper any) error {
		return source.closeWith(stepper, nil)
	}), nil
}

// stageRunner picks the evaluator to run a lazy stage's function: the one stepping the stage, since e may be busy in another task by then.
func (e *Evaluator) stageRunner(stepper any) *Evaluator {
	if runner, ok := stepper.(*Evaluator); ok {
		return runner
	}
	return e
}

func (e *Evaluator) collectionsLazyMap(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects iterable and function", call.Callee.String())
	}
	source, err := collectionsIteratorFor(args[0], call.Callee.String())
	if err != nil {
		return nil, err
	}
	fn := args[1]
	return runtime.NewSteppedGenerator(func(stepper any) (runtime.Value, bool, error) {
		next, ok, err := source.next(stepper)
		if err != nil || !ok {
			if err = source.closeWith(stepper, err); err != nil {
				return nil, false, err
			}
			return next, ok, nil
		}
		mapped, err := e.stageRunner(stepper).callValue(fn, []runtime.Value{next})
		if err != nil {
			return nil, false, source.closeWith(stepper, err)
		}
		return mapped, true, nil
	}, func(stepper any) error {
		return source.closeWith(stepper, nil)
	}), nil
}

func (e *Evaluator) collectionsLazyFilter(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects iterable and function", call.Callee.String())
	}
	source, err := collectionsIteratorFor(args[0], call.Callee.String())
	if err != nil {
		return nil, err
	}
	fn := args[1]
	return runtime.NewSteppedGenerator(func(stepper any) (runtime.Value, bool, error) {
		for {
			next, ok, err := source.next(stepper)
			if err != nil || !ok {
				if err = source.closeWith(stepper, err); err != nil {
					return nil, false, err
				}
				return next, ok, nil
			}
			keep, err := e.stageRunner(stepper).callValue(fn, []runtime.Value{next})
			if err != nil {
				return nil, false, source.closeWith(stepper, err)
			}
			predOK, err := native.PredicateResult("collections.lazyFilter", keep)
			if err != nil {
				return nil, false, source.closeWith(stepper, err)
			}
			if predOK {
				return next, true, nil
			}
		}
	}, func(stepper any) error {
		return source.closeWith(stepper, nil)
	}), nil
}

func (e *Evaluator) collectionsMethod(name string, arity int) builtinFunc {
	return func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
		if arity >= 0 && len(args) != arity {
			return nil, fmt.Errorf("%s expects %d argument(s)", call.Callee.String(), arity)
		}
		if name == "sorted" && len(args) != 1 && len(args) != 2 {
			return nil, fmt.Errorf("%s expects list and optional comparison function", call.Callee.String())
		}
		if name == "sortBy" && len(args) != 2 && len(args) != 3 {
			return nil, fmt.Errorf("%s expects a collection, selector, and optional descending flag", call.Callee.String())
		}
		if len(args) == 0 {
			return nil, fmt.Errorf("%s expects a collection", call.Callee.String())
		}
		list, ok := args[0].(*runtime.List)
		if !ok {
			return nil, fmt.Errorf("%s expects list", call.Callee.String())
		}
		return e.evalMethodCall(list, name, args[1:])
	}
}

func (e *Evaluator) collectionsGraphMethod(name string, extraArgs int) builtinFunc {
	return func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1+extraArgs {
			return nil, fmt.Errorf("%s expects %d argument(s)", call.Callee.String(), 1+extraArgs)
		}
		graph, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s expects dict as first argument (adjacency graph)", call.Callee.String())
		}
		return e.evalMethodCall(graph, name, args[1:])
	}
}

func valuesEqualSimple(left runtime.Value, right runtime.Value) bool {
	var guard runtime.EqualityGuard
	return valuesEqualSimpleIn(left, right, &guard, 0)
}

func valuesEqualSimpleIn(left runtime.Value, right runtime.Value, guard *runtime.EqualityGuard, depth int) bool {
	if depth >= runtime.MaxValueDepth {
		return false
	}
	if runtime.SameReference(left, right) {
		return true
	}
	switch left.(type) {
	case *runtime.List, runtime.Dict, runtime.Set, *runtime.Instance:
		if guard.Seen(left, right, depth) {
			return true
		}
	}
	switch leftValue := left.(type) {
	case *runtime.List:
		rightValue, ok := right.(*runtime.List)
		if !ok {
			return false
		}
		leftItems, rightItems := leftValue.Items(), rightValue.Items()
		if len(leftItems) != len(rightItems) {
			return false
		}
		for i, element := range leftItems {
			if !valuesEqualSimpleIn(element, rightItems[i], guard, depth+1) {
				return false
			}
		}
		return true
	case runtime.Dict:
		rightValue, ok := right.(runtime.Dict)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		equal := true
		leftValue.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
			other, ok := rightValue.GetEntry(key)
			if !ok || !valuesEqualSimpleIn(entry.Key, other.Key, guard, depth+1) || !valuesEqualSimpleIn(entry.Value, other.Value, guard, depth+1) {
				equal = false
				return false
			}
			return true
		})
		return equal
	case runtime.Set:
		rightValue, ok := right.(runtime.Set)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		for key, entry := range leftValue.All() {
			other, ok := rightValue.Lookup(key)
			if !ok || !valuesEqualSimpleIn(entry.Value, other.Value, guard, depth+1) {
				return false
			}
		}
		return true
	default:
		return primitiveEqual(left, right)
	}
}
