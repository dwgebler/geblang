package runtime

import (
	"bytes"
	"errors"
	"reflect"
	"strconv"
	"strings"
)

// LeafValuesEqual is the one scalar/Type/Class equality both backends' == and assertEquals share; handled=false delegates containers/instances/enums (and numeric cross-type) back to the caller.
func LeafValuesEqual(left Value, right Value) (equal bool, handled bool) {
	switch leftValue := left.(type) {
	case Null:
		_, ok := right.(Null)
		return ok, true
	case Bool:
		rightValue, ok := right.(Bool)
		return ok && leftValue.Value == rightValue.Value, true
	case SmallInt:
		switch rv := right.(type) {
		case SmallInt:
			return leftValue.Value == rv.Value, true
		case Int:
			return rv.Value.IsInt64() && rv.Value.Int64() == leftValue.Value, true
		}
		return false, true
	case Int:
		switch rv := right.(type) {
		case SmallInt:
			return leftValue.Value.IsInt64() && leftValue.Value.Int64() == rv.Value, true
		case Int:
			return leftValue.Value.Cmp(rv.Value) == 0, true
		}
		return false, true
	case Decimal:
		rightValue, ok := right.(Decimal)
		return ok && leftValue.Value.Cmp(rightValue.Value) == 0, true
	case Float:
		rightValue, ok := right.(Float)
		return ok && leftValue.Value == rightValue.Value, true
	case String:
		if rightValue, ok := right.(String); ok {
			return leftValue.Value == rightValue.Value, true
		}
		// Symmetry with `typeof(x) == "name"`: a Type equals the string of its name.
		if rightType, ok := right.(Type); ok {
			return leftValue.Value == rightType.Name, true
		}
		return false, true
	case Bytes:
		rightValue, ok := right.(Bytes)
		return ok && bytes.Equal(leftValue.Value, rightValue.Value), true
	case DateTimeInstant:
		rightValue, ok := right.(DateTimeInstant)
		return ok && leftValue == rightValue, true
	case DateTimeDuration:
		rightValue, ok := right.(DateTimeDuration)
		return ok && leftValue == rightValue, true
	case DateTimeZone:
		rightValue, ok := right.(DateTimeZone)
		return ok && leftValue == rightValue, true
	case URLValue:
		rightValue, ok := right.(URLValue)
		return ok && leftValue == rightValue, true
	case HTTPHeaders:
		rightValue, ok := right.(HTTPHeaders)
		if !ok || len(leftValue.Values) != len(rightValue.Values) {
			return false, true
		}
		for key, values := range leftValue.Values {
			other := rightValue.Values[key]
			if len(values) != len(other) {
				return false, true
			}
			for i, value := range values {
				if value != other[i] {
					return false, true
				}
			}
		}
		return true, true
	case *HtmlNode:
		rightValue, ok := right.(*HtmlNode)
		return ok && leftValue.Node == rightValue.Node, true
	case HTTPCookie:
		rightValue, ok := right.(HTTPCookie)
		return ok && leftValue == rightValue, true
	case TemplateValue:
		rightValue, ok := right.(TemplateValue)
		return ok && leftValue == rightValue, true
	case TemplateEngine:
		rightValue, ok := right.(TemplateEngine)
		return ok && leftValue == rightValue, true
	case Range:
		rightValue, ok := right.(Range)
		return ok &&
			leftValue.Exclusive == rightValue.Exclusive &&
			leftValue.Start.Cmp(rightValue.Start) == 0 &&
			leftValue.End.Cmp(rightValue.End) == 0 &&
			leftValue.Step.Cmp(rightValue.Step) == 0, true
	case BytecodeFunction, BytecodeClosure, Function, OverloadedFunction:
		return ValuesIdentical(left, right), true
	case DecoratorTarget:
		if leftValue.Callable != nil && isFunctionTarget(leftValue.Target) {
			return ValuesIdentical(left, right), true
		}
	case BytecodeClass:
		switch rv := right.(type) {
		case BytecodeClass:
			return leftValue.Module == rv.Module && leftValue.Name == rv.Name && leftValue.Index == rv.Index, true
		case Type:
			return leftValue.Name == rv.Name, true
		}
		return false, true
	case BoundClass:
		rightValue, ok := right.(BoundClass)
		return ok && boundClassesEqual(leftValue, rightValue), true
	case NativeObject:
		rightValue, ok := right.(NativeObject)
		return ok && nativeObjectsEqual(leftValue, rightValue), true
	case Error:
		rightValue, ok := right.(Error)
		return ok && leftValue.Class == rightValue.Class && leftValue.Message == rightValue.Message, true
	case Type:
		switch rv := right.(type) {
		case Type:
			return leftValue.Name == rv.Name, true
		case BytecodeClass:
			return leftValue.Name == rv.Name, true
		case *Class:
			return leftValue.Name == rv.Name, true
		case *EnumDef:
			return leftValue.Name == bareTypeName(rv.Name), true
		case String:
			return leftValue.Name == rv.Value, true
		}
		return false, true
	case *Module:
		rightValue, ok := right.(*Module)
		return ok && (leftValue == rightValue || (leftValue.Canonical != "" && leftValue.Canonical == rightValue.Canonical)), true
	case *Class:
		switch rv := right.(type) {
		case *Class:
			return leftValue == rv, true
		case Type:
			return leftValue.Name == rv.Name, true
		}
		return false, true
	case *Interface:
		rightValue, ok := right.(*Interface)
		return ok && sameInterface(leftValue, rightValue), true
	case *EnumDef:
		switch rv := right.(type) {
		case *EnumDef:
			return SameEnumDef(leftValue, rv), true
		case Type:
			return bareTypeName(leftValue.Name) == rv.Name, true
		}
		return false, true
	case *Complex:
		rightValue, ok := right.(*Complex)
		return ok && leftValue.C == rightValue.C, true
	}
	return false, false
}

// Collection payloads need structural equality even when their handles are comparable.
func nativeObjectsEqual(left NativeObject, right NativeObject) bool {
	if left.Kind != right.Kind || left.ID != right.ID {
		return false
	}
	if left.Payload == nil || right.Payload == nil {
		return left.Payload == nil && right.Payload == nil
	}
	if l, dict := left.Payload.(Dict); dict {
		r, ok := right.Payload.(Dict)
		if !ok {
			return false
		}
		if l.dictHeader == nil {
			l = Dict{&dictHeader{}}
		}
		if r.dictHeader == nil {
			r = Dict{&dictHeader{}}
		}
		return reflect.DeepEqual(l, r)
	}
	if reflect.TypeOf(left.Payload).Comparable() && reflect.TypeOf(right.Payload).Comparable() {
		return left.Payload == right.Payload
	}
	return reflect.DeepEqual(left.Payload, right.Payload)
}

// The VM materialises enum definitions per load, so compare their declarations.
func SameEnumDef(left, right *EnumDef) bool {
	if left == right {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return left.Module == right.Module && bareTypeName(left.Name) == bareTypeName(right.Name)
}

// EnumIdentityKey renders the declaration identity SameEnumDef compares, for value-keyed hashing.
func EnumIdentityKey(enum *EnumDef) string {
	if enum == nil {
		return ""
	}
	return bareTypeName(enum.Name) + "@" + strconv.Quote(enum.Module)
}

// SameClassDecl compares declarations, since the VM materialises a class value per load.
func SameClassDecl(left, right *Class) bool {
	if left == right {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return strings.EqualFold(bareTypeName(left.Name), bareTypeName(right.Name)) && moduleIdentityEqual(left.IdentityModule(), right.IdentityModule())
}

// ClassIdentityKey renders the declaration identity SameClassDecl compares, for value-keyed hashing.
func ClassIdentityKey(class *Class) string {
	if class == nil {
		return ""
	}
	return strings.ToLower(bareTypeName(class.Name)) + "@" + strconv.Quote(strings.ToLower(class.IdentityModule()))
}

// sameInterface compares declarations, since the VM materialises an interface value per load.
func sameInterface(left, right *Interface) bool {
	if left == right {
		return true
	}
	if left == nil || right == nil {
		return false
	}
	return left.Module == right.Module && bareTypeName(left.Name) == bareTypeName(right.Name)
}

// EqualityGuard keeps structural equality finite and polynomial on cyclic and shared values: a container pair reached again counts as equal, since a pair found unequal ends the whole comparison.
// MaxValueDepth bounds the recursive value walkers, keeping their Go stacks below the runtime's fatal limit; a variable only so tests can lower it.
var MaxValueDepth = 100000

var ErrValueTooDeep = errors.New("maximum nesting depth exceeded")

type EqualityGuard struct {
	visits int
	pairs  map[[2]uintptr]struct{}
}

// equalityTrackAfter lets small comparisons skip pair bookkeeping.
const equalityTrackAfter = 64

// Seen reports whether the pair was reached before in this comparison, recording it otherwise; the top two levels are visited once each, so they go unrecorded.
func (g *EqualityGuard) Seen(left, right Value, depth int) bool {
	g.visits++
	if g.visits <= equalityTrackAfter || depth < 2 {
		return false
	}
	l, lok := referenceIdentity(left)
	r, rok := referenceIdentity(right)
	if !lok || !rok {
		return false
	}
	key := [2]uintptr{l, r}
	if g.pairs == nil {
		g.pairs = map[[2]uintptr]struct{}{}
	}
	if _, ok := g.pairs[key]; ok {
		return true
	}
	g.pairs[key] = struct{}{}
	return false
}

// SameReference reports whether both values are the same list, dict, set or instance.
func SameReference(left, right Value) bool {
	l, lok := referenceIdentity(left)
	r, rok := referenceIdentity(right)
	return lok && rok && l == r
}

func referenceIdentity(v Value) (uintptr, bool) {
	switch value := v.(type) {
	case *List:
		return reflect.ValueOf(value).Pointer(), value != nil
	case Dict:
		return reflect.ValueOf(value.dictHeader).Pointer(), value.dictHeader != nil
	case Set:
		return reflect.ValueOf(value.Elements).Pointer(), value.Elements != nil
	case *Instance:
		return reflect.ValueOf(value).Pointer(), value != nil
	}
	return 0, false
}
