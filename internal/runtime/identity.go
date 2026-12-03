package runtime

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"unsafe"
)

// FunctionKey is the dict/set key of a function value; keys agree exactly when ValuesIdentical does.
func FunctionKey(value Value) (string, bool) {
	switch v := canonicalCallable(value).(type) {
	case Function:
		switch {
		case v.Identity != nil:
			return fmt.Sprintf("fn-id:%p", v.Identity), true
		case v.Bound != nil:
			return fmt.Sprintf("fn-bound:%p", v.Bound), true
		case v.Body != nil:
			return fmt.Sprintf("fn-body:%p", v.Body), true
		case v.Native != nil:
			return fmt.Sprintf("fn-native:%s:%x", v.Name, reflect.ValueOf(v.Native).Pointer()), true
		}
	case BytecodeFunction:
		return fmt.Sprintf("bytecode-func:%s:%d", v.Module, v.Index), true
	case BytecodeClosure:
		var upvalues *Value
		if len(v.Upvalues) > 0 {
			upvalues = &v.Upvalues[0]
		}
		return fmt.Sprintf("bytecode-closure:%s:%d:%p:%p", v.Module, v.FunctionIndex, v.Identity, upvalues), true
	case OverloadedFunction:
		var b strings.Builder
		fmt.Fprintf(&b, "overloads:%s:%s:%v", v.Name, v.Module, v.Indices)
		members := v.Callables
		if len(members) == 0 {
			members = make([]Value, len(v.Overloads))
			for i, fn := range v.Overloads {
				members[i] = fn
			}
		}
		for _, member := range members {
			key, ok := FunctionKey(member)
			if !ok {
				return "", false
			}
			b.WriteString("|" + key)
		}
		return b.String(), true
	}
	return "", false
}

// FunctionIdentity marks one created function value; copies share it, separate creations do not.
type FunctionIdentity struct{ _ byte }

func NewFunctionIdentity() *FunctionIdentity { return &FunctionIdentity{} }

var stableFunctionIdentities sync.Map

// StableFunctionIdentity returns the identity shared by every value built for the same declaration key.
func StableFunctionIdentity(key string) *FunctionIdentity {
	if existing, ok := stableFunctionIdentities.Load(key); ok {
		return existing.(*FunctionIdentity)
	}
	identity, _ := stableFunctionIdentities.LoadOrStore(key, NewFunctionIdentity())
	return identity.(*FunctionIdentity)
}

// ValuesIdentical implements `is`: reference kinds compare by object, value kinds by type and value.
func ValuesIdentical(left, right Value) bool {
	left, right = canonicalCallable(left), canonicalCallable(right)
	switch l := left.(type) {
	case *Instance:
		r, ok := right.(*Instance)
		return ok && l == r
	case *Class:
		r, ok := right.(*Class)
		return ok && l == r
	case BoundClass:
		r, ok := right.(BoundClass)
		return ok && boundClassesEqual(l, r)
	case *List:
		r, ok := right.(*List)
		return ok && l == r
	case Dict:
		r, ok := right.(Dict)
		return ok && sameDictStore(l, r)
	case Set:
		r, ok := right.(Set)
		return ok && sameMap(l.Elements, r.Elements)
	case *Task:
		r, ok := right.(*Task)
		return ok && l == r
	case *Generator:
		r, ok := right.(*Generator)
		return ok && l == r
	case *Module:
		r, ok := right.(*Module)
		return ok && (l == r || (l.Canonical != "" && l.Canonical == r.Canonical))
	case Function:
		r, ok := right.(Function)
		return ok && functionsIdentical(l, r)
	case BytecodeClosure:
		r, ok := right.(BytecodeClosure)
		return ok && l.Module == r.Module && l.FunctionIndex == r.FunctionIndex && l.Identity == r.Identity && sameUpvalues(l.Upvalues, r.Upvalues)
	case BytecodeFunction:
		r, ok := right.(BytecodeFunction)
		return ok && l.Module == r.Module && l.Index == r.Index
	case OverloadedFunction:
		r, ok := right.(OverloadedFunction)
		return ok && overloadsIdentical(l, r)
	case DecoratorTarget:
		r, ok := right.(DecoratorTarget)
		return ok && l.Target == r.Target && l.Callable != nil && r.Callable != nil && ValuesIdentical(l.Callable, r.Callable)
	case NativeObject:
		r, ok := right.(NativeObject)
		return ok && nativeObjectsEqual(l, r)
	case EnumVariant:
		r, ok := right.(EnumVariant)
		return ok && enumVariantsIdentical(l, r)
	case Error:
		r, ok := right.(Error)
		return ok && l.Class == r.Class && l.Message == r.Message && sameMap(l.Fields, r.Fields)
	}
	if equal, handled := LeafValuesEqual(left, right); handled {
		return equal && left.TypeName() == right.TypeName()
	}
	return false
}

// canonicalCallable reduces the wrappers one callable reaches a script under to a single comparable form.
func canonicalCallable(value Value) Value {
	if target, ok := value.(DecoratorTarget); ok && target.Callable != nil && isFunctionTarget(target.Target) {
		value = target.Callable
	}
	if fn, ok := value.(Function); ok && fn.BridgeOrigin != nil {
		switch fn.BridgeOrigin.(type) {
		case BytecodeFunction, BytecodeClosure:
			value = fn.BridgeOrigin
		}
	}
	if closure, ok := value.(BytecodeClosure); ok && len(closure.Upvalues) == 0 && closure.Identity == nil {
		return BytecodeFunction{Module: closure.Module, Name: closure.Name, Index: closure.FunctionIndex}
	}
	return value
}

func isFunctionTarget(target string) bool {
	return target == "function" || target == "method" || target == "staticMethod"
}

func functionsIdentical(l, r Function) bool {
	switch {
	case l.Identity != nil || r.Identity != nil:
		return l.Identity == r.Identity
	case l.Bound != nil || r.Bound != nil:
		return l.Bound == r.Bound
	case l.Body != nil || r.Body != nil:
		return l.Body == r.Body
	case l.Native != nil && r.Native != nil:
		return l.Name == r.Name && reflect.ValueOf(l.Native).Pointer() == reflect.ValueOf(r.Native).Pointer()
	}
	return false
}

func overloadsIdentical(l, r OverloadedFunction) bool {
	if len(l.Callables) != len(r.Callables) {
		return false
	}
	for i := range l.Callables {
		if !ValuesIdentical(l.Callables[i], r.Callables[i]) {
			return false
		}
	}
	if l.Name != r.Name || l.Module != r.Module || len(l.Indices) != len(r.Indices) || len(l.Overloads) != len(r.Overloads) {
		return false
	}
	for i := range l.Indices {
		if l.Indices[i] != r.Indices[i] {
			return false
		}
	}
	if len(l.Callables) > 0 {
		return true
	}
	for i := range l.Overloads {
		if !functionsIdentical(l.Overloads[i], r.Overloads[i]) {
			return false
		}
	}
	return true
}

func enumVariantsIdentical(l, r EnumVariant) bool {
	if l.Variant != r.Variant || len(l.Fields) != len(r.Fields) || l.Enum == nil || r.Enum == nil {
		return false
	}
	if l.Enum != r.Enum && (l.Enum.Name != r.Enum.Name || l.Enum.Module != r.Enum.Module) {
		return false
	}
	for i := range l.Fields {
		if !ValuesIdentical(l.Fields[i], r.Fields[i]) {
			return false
		}
	}
	return true
}

// ContainerIdentity returns the object a list, dict or instance refers to, the identity ValuesIdentical compares.
func ContainerIdentity(value Value) (unsafe.Pointer, bool) {
	switch v := value.(type) {
	case *List:
		return unsafe.Pointer(v), true
	case *Instance:
		return unsafe.Pointer(v), true
	case Dict:
		if v.dictHeader == nil {
			return nil, true
		}
		if v.data != nil {
			return unsafe.Pointer(v.data), true
		}
		if v.Order != nil {
			return unsafe.Pointer(v.Order), true
		}
		return reflect.ValueOf(v.Entries).UnsafePointer(), true
	}
	return nil, false
}

func sameDictStore(l, r Dict) bool {
	if l.dictHeader == nil {
		l = Dict{&dictHeader{}}
	}
	if r.dictHeader == nil {
		r = Dict{&dictHeader{}}
	}
	if l.data != nil || r.data != nil {
		return l.data == r.data
	}
	if l.Order != nil || r.Order != nil {
		return l.Order == r.Order
	}
	return sameMap(l.Entries, r.Entries)
}

func sameMap[K comparable, V any](l, r map[K]V) bool {
	return reflect.ValueOf(l).UnsafePointer() == reflect.ValueOf(r).UnsafePointer()
}

func sameUpvalues(l, r []Value) bool {
	if len(l) != len(r) {
		return false
	}
	return len(l) == 0 || &l[0] == &r[0]
}
