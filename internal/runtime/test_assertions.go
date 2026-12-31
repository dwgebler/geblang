package runtime

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
)

// testAssertionNames maps each assertion to its values before the optional message; -1 marks one that takes no message.
var testAssertionNames = map[string]int{
	"equal": 2, "assertequal": 2, "assertequals": 2, "assertnotequal": 2, "assertnotequals": 2,
	"istrue": 1, "asserttrue": 1, "isfalse": 1, "assertfalse": 1, "assertnull": 1,
	"notnull": 1, "assertnotnull": 1, "assertcontains": 2, "assertnotcontains": 2,
	"assertempty": 1, "assertnotempty": 1, "assertgreaterthan": 2, "assertgreaterthanorequal": 2,
	"assertlessthan": 2, "assertlessthanorequal": 2, "fail": -1, "skip": -1,
}

// IsTestAssertionName reports whether RunTestAssertion handles name, without allocating for ASCII names.
func IsTestAssertionName(name string) bool {
	var buf [32]byte
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 0x80 || i >= len(buf) {
			_, ok := testAssertionNames[strings.ToLower(name)]
			return ok
		}
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		buf[i] = c
	}
	_, ok := testAssertionNames[string(buf[:len(name)])]
	return ok
}

// RunTestAssertion implements the native assertion methods exposed by test.Test.
// It returns handled=false when name is not a built-in assertion.
func RunTestAssertion(name string, args []Value) (Value, bool, error) {
	values, known := testAssertionNames[strings.ToLower(name)]
	if !known || values < 0 || len(args) != values+1 {
		return runTestAssertion(name, args)
	}
	value, err := WithAssertionMessage(name, args, values, func(args []Value) (Value, error) {
		value, _, err := runTestAssertion(name, args)
		return value, err
	})
	return value, true, err
}

// WithAssertionMessage runs an assertion and puts the message, given as an argument after count others, before its failure.
func WithAssertionMessage(name string, args []Value, count int, run func([]Value) (Value, error)) (Value, error) {
	if len(args) != count+1 {
		return run(args)
	}
	message, ok := args[count].(String)
	if !ok {
		return nil, fmt.Errorf("Test.%s message argument must be a string, got %s", name, args[count].TypeName())
	}
	value, err := run(args[:count])
	var failure ClassifiedError
	if message.Value != "" && errors.As(err, &failure) && failure.Class == assertionErrorClass {
		return nil, AssertionFailure("%s: %s", message.Value, failure.Message)
	}
	return value, err
}

func runTestAssertion(name string, args []Value) (Value, bool, error) {
	switch strings.ToLower(name) {
	case "equal":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.equal expects two arguments and an optional message")
		}
		return assertEqual(args[1], args[0])
	case "assertequal", "assertequals":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.%s expects two arguments and an optional message", name)
		}
		return assertEqual(args[0], args[1])
	case "assertnotequal", "assertnotequals":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.%s expects two arguments and an optional message", name)
		}
		if ValuesEqual(args[0], args[1]) {
			return nil, true, AssertionFailure("did not expect %s", args[1].Inspect())
		}
		return Null{}, true, nil
	case "istrue", "asserttrue":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.%s expects one argument and an optional message", name)
		}
		value, ok := args[0].(Bool)
		if !ok || !value.Value {
			return nil, true, AssertionFailure("expected true")
		}
		return Null{}, true, nil
	case "isfalse", "assertfalse":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.%s expects one argument and an optional message", name)
		}
		value, ok := args[0].(Bool)
		if !ok || value.Value {
			return nil, true, AssertionFailure("expected false")
		}
		return Null{}, true, nil
	case "assertnull":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.assertNull expects one argument and an optional message")
		}
		if _, ok := args[0].(Null); !ok {
			return nil, true, AssertionFailure("expected null, got %s", args[0].Inspect())
		}
		return Null{}, true, nil
	case "notnull", "assertnotnull":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.%s expects one argument and an optional message", name)
		}
		if _, ok := args[0].(Null); ok {
			return nil, true, AssertionFailure("expected non-null")
		}
		return Null{}, true, nil
	case "assertcontains":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.assertContains expects two arguments and an optional message")
		}
		if !containsValue(args[0], args[1]) {
			return nil, true, AssertionFailure("expected %s to contain %s", args[0].Inspect(), args[1].Inspect())
		}
		return Null{}, true, nil
	case "assertnotcontains":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.assertNotContains expects two arguments and an optional message")
		}
		if containsValue(args[0], args[1]) {
			return nil, true, AssertionFailure("did not expect %s to contain %s", args[0].Inspect(), args[1].Inspect())
		}
		return Null{}, true, nil
	case "assertempty":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.assertEmpty expects one argument and an optional message")
		}
		if !isEmptyValue(args[0]) {
			return nil, true, AssertionFailure("expected empty value, got %s", args[0].Inspect())
		}
		return Null{}, true, nil
	case "assertnotempty":
		if len(args) != 1 {
			return nil, true, fmt.Errorf("Test.assertNotEmpty expects one argument and an optional message")
		}
		if isEmptyValue(args[0]) {
			return nil, true, AssertionFailure("expected non-empty value")
		}
		return Null{}, true, nil
	case "assertgreaterthan", "assertgreaterthanorequal", "assertlessthan", "assertlessthanorequal":
		if len(args) != 2 {
			return nil, true, fmt.Errorf("Test.%s expects two arguments and an optional message", name)
		}
		cmp, ok := compareOrdered(args[1], args[0])
		if !ok {
			return nil, true, fmt.Errorf("Test.%s expects ordered numeric or string values", name)
		}
		if !comparisonPasses(strings.ToLower(name), cmp) {
			return nil, true, AssertionFailure("expected %s to satisfy %s %s", args[1].Inspect(), comparisonSymbol(strings.ToLower(name)), args[0].Inspect())
		}
		return Null{}, true, nil
	case "fail":
		if len(args) > 1 {
			return nil, true, fmt.Errorf("Test.fail expects zero or one argument")
		}
		if len(args) == 1 {
			return nil, true, AssertionFailure("%s", args[0].Inspect())
		}
		return nil, true, AssertionFailure("failed")
	case "skip":
		if len(args) > 1 {
			return nil, true, fmt.Errorf("Test.skip expects zero or one argument")
		}
		reason := ""
		if len(args) == 1 {
			if s, ok := args[0].(String); ok {
				reason = s.Value
			} else {
				reason = args[0].Inspect()
			}
		}
		return nil, true, &TestSkip{Reason: reason}
	default:
		return nil, false, nil
	}
}

const assertionErrorClass = "AssertionError"

// AssertionFailure is a failed test assertion; AssertionError is not a RuntimeError, so catch (RuntimeError) cannot swallow it.
func AssertionFailure(format string, args ...any) error {
	return ClassifiedError{Class: assertionErrorClass, Message: fmt.Sprintf(format, args...)}
}

// TestSkip is the signal raised by this.skip(reason) inside a @test method.
// It surfaces as the "TestSkip" error class so the runners recognise it across
// the native-to-script boundary (via TypedError) and record a skip, not a fail.
type TestSkip struct {
	Reason string
}

func (e *TestSkip) Error() string {
	if e.Reason == "" {
		return "test skipped"
	}
	return e.Reason
}

func (e *TestSkip) ErrorClass() string { return "TestSkip" }

func assertEqual(expected Value, actual Value) (Value, bool, error) {
	if !ValuesEqual(actual, expected) {
		return nil, true, AssertionFailure("%s", describeInequality(expected, actual))
	}
	return Null{}, true, nil
}

// ValuesEqual compares runtime values using the same deep equality rules used
// by the evaluator and VM for plain data.
func ValuesEqual(left Value, right Value) bool {
	var guard EqualityGuard
	return valuesEqualIn(left, right, &guard, 0)
}

func valuesEqualIn(left Value, right Value, guard *EqualityGuard, depth int) bool {
	if depth >= MaxValueDepth {
		return false
	}
	if SameReference(left, right) {
		return true
	}
	switch left.(type) {
	case *List, Dict, Set, *Instance:
		if guard.Seen(left, right, depth) {
			return true
		}
	}
	switch leftValue := left.(type) {
	case *List:
		rightValue, ok := right.(*List)
		if !ok {
			return false
		}
		leftItems, rightItems := leftValue.Items(), rightValue.Items()
		if len(leftItems) != len(rightItems) {
			return false
		}
		for i, element := range leftItems {
			if !valuesEqualIn(element, rightItems[i], guard, depth+1) {
				return false
			}
		}
		return true
	case Dict:
		rightValue, ok := right.(Dict)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		for key, entry := range leftValue.ForEachEntry {
			other, ok := rightValue.GetEntry(key)
			if !ok || !valuesEqualIn(entry.Key, other.Key, guard, depth+1) || !valuesEqualIn(entry.Value, other.Value, guard, depth+1) {
				return false
			}
		}
		return true
	case Set:
		rightValue, ok := right.(Set)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		for key, entry := range leftValue.All() {
			other, ok := rightValue.Lookup(key)
			if !ok || !valuesEqualIn(entry.Value, other.Value, guard, depth+1) {
				return false
			}
		}
		return true
	case EnumVariant:
		rightValue, ok := right.(EnumVariant)
		if !ok || !SameEnumDef(leftValue.Enum, rightValue.Enum) || leftValue.Variant != rightValue.Variant || len(leftValue.Fields) != len(rightValue.Fields) {
			return false
		}
		for i, field := range leftValue.Fields {
			if !valuesEqualIn(field, rightValue.Fields[i], guard, depth+1) {
				return false
			}
		}
		return true
	case *Instance:
		rightValue, ok := right.(*Instance)
		if !ok || !SameClassDecl(leftValue.Class, rightValue.Class) || leftValue.FieldCount() != rightValue.FieldCount() {
			return false
		}
		for name, value := range leftValue.Fields() {
			other, ok := rightValue.GetField(name)
			if !ok || !valuesEqualIn(value, other, guard, depth+1) {
				return false
			}
		}
		return true
	default:
		return primitiveValuesEqual(left, right)
	}
}

func primitiveValuesEqual(left Value, right Value) bool {
	// Numbers compare by exact value across int/decimal/float.
	if eq, both := NumericValuesEqual(left, right); both {
		return eq
	}
	eq, _ := LeafValuesEqual(left, right)
	return eq
}

func containsValue(haystack Value, needle Value) bool {
	switch value := haystack.(type) {
	case String:
		n, ok := needle.(String)
		return ok && strings.Contains(value.Value, n.Value)
	case Bytes:
		if n, ok := needle.(Bytes); ok {
			return bytes.Contains(value.Value, n.Value)
		}
		switch n := needle.(type) {
		case SmallInt:
			b := n.Value
			return b >= 0 && b <= 255 && bytes.Contains(value.Value, []byte{byte(b)})
		case Int:
			if !n.Value.IsInt64() {
				return false
			}
			b := n.Value.Int64()
			return b >= 0 && b <= 255 && bytes.Contains(value.Value, []byte{byte(b)})
		}
		return false
	case *List:
		for _, element := range value.Items() {
			if ValuesEqual(element, needle) {
				return true
			}
		}
		return false
	case Dict:
		for _, entry := range value.ForEachEntry {
			if ValuesEqual(entry.Key, needle) {
				return true
			}
		}
		return false
	case Set:
		for _, entry := range value.All() {
			if ValuesEqual(entry.Value, needle) {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func isEmptyValue(value Value) bool {
	switch v := value.(type) {
	case Null:
		return true
	case String:
		return v.Value == ""
	case Bytes:
		return len(v.Value) == 0
	case *List:
		return v.Len() == 0
	case Dict:
		return v.Len() == 0
	case Set:
		return v.Len() == 0
	case Range:
		return v.Length().Sign() == 0
	default:
		return false
	}
}

func compareOrdered(actual Value, expected Value) (int, bool) {
	if left, ok := numericFloat(actual); ok {
		right, ok := numericFloat(expected)
		if !ok {
			return 0, false
		}
		if left < right {
			return -1, true
		}
		if left > right {
			return 1, true
		}
		return 0, true
	}
	left, ok := actual.(String)
	if !ok {
		return 0, false
	}
	right, ok := expected.(String)
	if !ok {
		return 0, false
	}
	return strings.Compare(left.Value, right.Value), true
}

func numericFloat(value Value) (float64, bool) {
	switch v := value.(type) {
	case SmallInt:
		return float64(v.Value), true
	case Int:
		f, _ := v.Value.Float64()
		return f, true
	case Decimal:
		f, _ := v.Value.Float64()
		return f, true
	case Float:
		if math.IsNaN(v.Value) {
			return 0, false
		}
		return v.Value, true
	default:
		return 0, false
	}
}

func comparisonPasses(name string, cmp int) bool {
	switch name {
	case "assertgreaterthan":
		return cmp > 0
	case "assertgreaterthanorequal":
		return cmp >= 0
	case "assertlessthan":
		return cmp < 0
	case "assertlessthanorequal":
		return cmp <= 0
	default:
		return false
	}
}

func comparisonSymbol(name string) string {
	switch name {
	case "assertgreaterthan":
		return ">"
	case "assertgreaterthanorequal":
		return ">="
	case "assertlessthan":
		return "<"
	case "assertlessthanorequal":
		return "<="
	default:
		return "?"
	}
}

// TestExitError fails a test that called sys.exit, so the run continues with the next test.
type TestExitError struct{ Code int }

func (e TestExitError) Error() string { return fmt.Sprintf("called sys.exit(%d)", e.Code) }

// TestConstructorExit is the failure for a test class whose constructor called sys.exit, or nil.
func TestConstructorExit(err error) error {
	if code, ok := SysExitCode(err); ok {
		return fmt.Errorf("constructor: %w", TestExitError{Code: code})
	}
	return nil
}
