package bytecode

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"math"
	"math/big"
	"net/http"
	"slices"
	"sort"
	"strings"
)

func (vm *VM) primitiveMethod(receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, error) {
	if _, isNull := receiver.(runtime.Null); isNull {
		return nil, native.NullReceiverError(name)
	}
	result, err := vm.builtinPrimitiveMethod(receiver, name, args)
	if err != nil && native.IsUnknownMethod(err) {
		if extended, ok, extErr := native.ExtendedMethod(receiver, name, args, nil); ok {
			return extended, extErr
		}
	}
	return result, err
}

// primitiveSite records that a call site's receiver type has the method it calls.
type primitiveSite struct {
	ip       int
	typeName string
	name     string
}

type primitiveSiteCache [methodSiteCacheSize]primitiveSite

// primitiveMethodAt is primitiveMethod with the method-name check cached per call site and receiver type.
func (vm *VM) primitiveMethodAt(ip int, receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, error) {
	if _, isNull := receiver.(runtime.Null); isNull {
		return nil, native.NullReceiverError(name)
	}
	if vm.primitiveSites == nil {
		vm.primitiveSites = new(primitiveSiteCache)
	}
	site := &vm.primitiveSites[ip&(methodSiteCacheSize-1)]
	typeName := receiver.TypeName()
	if site.ip != ip || site.typeName != typeName || site.name != name {
		if !native.IsPrimitiveMethod(typeName, name) && (native.IsPrimitiveType(typeName) || isConversionMethod(name) || isTypeValue(receiver)) {
			return vm.primitiveMethod(receiver, name, args)
		}
		*site = primitiveSite{ip: ip, typeName: typeName, name: name}
	}
	result, err := vm.checkedPrimitiveMethod(receiver, name, args)
	if err != nil && native.IsUnknownMethod(err) {
		if extended, ok, extErr := native.ExtendedMethod(receiver, name, args, nil); ok {
			return extended, extErr
		}
	}
	return result, err
}

func (vm *VM) builtinPrimitiveMethod(receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, error) {
	// The cases below are shared across types and check arity first, so reject a foreign name up front.
	if typeName := receiver.TypeName(); !native.IsPrimitiveMethod(typeName, name) && (native.IsPrimitiveType(typeName) || isConversionMethod(name) || isTypeValue(receiver)) {
		return nil, native.UnknownMethodError(typeName, name)
	}
	return vm.checkedPrimitiveMethod(receiver, name, args)
}

// isTypeValue reports a Type receiver, which has no methods of its own.
func isTypeValue(receiver runtime.Value) bool {
	_, ok := receiver.(runtime.Type)
	return ok
}

// isConversionMethod names the conversions only primitives carry; other values reject them as unknown methods.
func isConversionMethod(name string) bool {
	return slices.Contains(native.PrimitiveConversionMethods, name)
}

// checkedPrimitiveMethod runs a method whose name is known to belong to the receiver's type.
func (vm *VM) checkedPrimitiveMethod(receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, error) {
	if runtime.AsyncActive() {
		if list, ok := receiver.(*runtime.List); ok {
			receiver = native.SharedListReceiver(list, name)
		}
	}
	switch name {
	case "toIntOrNull", "toDecimalOrNull", "toFloatOrNull":
		if text, ok := receiver.(runtime.String); ok {
			return native.StringNumberOrNull(text.Value, name, args)
		}
		return nil, native.UnknownMethodError(receiver.TypeName(), name)
	case "toInt", "toDecimal", "toFloat", "toBool":
		if name == "toInt" {
			if text, ok := receiver.(runtime.String); ok && len(args) >= 1 {
				base, err := native.IntBaseArg(args, "string.toInt")
				if err != nil {
					return nil, err
				}
				return native.StringParseBase(text.Value, base, "string.toInt")
			}
		}
		target, _ := primitiveConversionTarget(name)
		if target == "decimal" && len(args) >= 1 {
			places, err := native.RoundPlacesArg(args, "toDecimal")
			if err != nil {
				return nil, err
			}
			d, err := castValue(receiver, "decimal")
			if err != nil {
				return nil, err
			}
			return native.DecimalQuantize(d.(runtime.Decimal), places, native.RoundHalfAwayZero), nil
		}
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.%s expects no arguments", receiver.TypeName(), name)
		}
		return castValue(receiver, target)
	case "byteLength":
		if text, ok := receiver.(runtime.String); ok {
			return native.StringByteLength(text, args)
		}
		return nil, native.UnknownMethodError(receiver.TypeName(), name)
	case "length":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.length expects no arguments", receiver.TypeName())
		}
		return primitiveLength(receiver)
	case "isEmpty":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.isEmpty expects no arguments", receiver.TypeName())
		}
		length, err := primitiveLength(receiver)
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
	case "contains":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.contains expects one argument", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case runtime.String:
			arg, ok := args[0].(runtime.String)
			if !ok {
				return nil, fmt.Errorf("string.contains expects string")
			}
			return runtime.Bool{Value: strings.Contains(value.Value, arg.Value)}, nil
		case runtime.Dict:
			_, ok := native.LookupDictEntry(value, args[0])
			return runtime.Bool{Value: ok}, nil
		case runtime.Set:
			_, ok := value.Lookup(native.DictKey(args[0]))
			return runtime.Bool{Value: ok}, nil
		case runtime.Bytes:
			if needle, ok := args[0].(runtime.Bytes); ok {
				return runtime.Bool{Value: bytes.Contains(value.Value, needle.Value)}, nil
			}
			byteVal, ok := native.AsInt64(args[0])
			if !ok {
				return nil, fmt.Errorf("bytes.contains expects bytes or int byte")
			}
			if byteVal < 0 || byteVal > 255 {
				return runtime.Bool{Value: false}, nil
			}
			return runtime.Bool{Value: bytes.Contains(value.Value, []byte{byte(byteVal)})}, nil
		case runtime.Range:
			nb, ok := native.IntValueToBigInt(args[0])
			if !ok {
				return runtime.Bool{Value: false}, nil
			}
			return runtime.Bool{Value: value.ContainsInt(nb)}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "contains")
		}
	case "startsWith":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.startsWith expects one argument", receiver.TypeName())
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "startsWith")
		}
		arg, err := singleStringArg(args, "string.startsWith")
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: strings.HasPrefix(value.Value, arg)}, nil
	case "endsWith":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.endsWith expects one argument", receiver.TypeName())
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "endsWith")
		}
		arg, err := singleStringArg(args, "string.endsWith")
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: strings.HasSuffix(value.Value, arg)}, nil
	case "trim":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "trim")
		}
		return native.StringTrimMethod("trim", value.Value, args)
	case "trimStart":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "trimStart")
		}
		return native.StringTrimMethod("trimStart", value.Value, args)
	case "trimEnd":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "trimEnd")
		}
		return native.StringTrimMethod("trimEnd", value.Value, args)
	case "repeat":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.repeat expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "repeat")
		}
		n, err := indexInt(args[0])
		if err != nil {
			return nil, fmt.Errorf("string.repeat: %v", err)
		}
		repeated, err := native.StringRepeat(value.Value, n)
		if err != nil {
			return nil, err
		}
		return runtime.String{Value: repeated}, nil
	case "padStart", "padEnd":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
		return native.StringPadMethod(name, value.Value, args)
	case "chars":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.chars expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "chars")
		}
		runes := []rune(value.Value)
		elements := make([]runtime.Value, len(runes))
		for i, r := range runes {
			elements[i] = runtime.String{Value: string(r)}
		}
		return &runtime.List{Elements: elements}, nil
	case "codePoints":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.codePoints expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "codePoints")
		}
		runes := []rune(value.Value)
		elements := make([]runtime.Value, len(runes))
		for i, r := range runes {
			elements[i] = runtime.NewInt64(int64(r))
		}
		return &runtime.List{Elements: elements}, nil
	case "graphemes":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.graphemes expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "graphemes")
		}
		clusters := native.Graphemes(value.Value)
		elements := make([]runtime.Value, len(clusters))
		for i, c := range clusters {
			elements[i] = runtime.String{Value: c}
		}
		return &runtime.List{Elements: elements}, nil
	case "graphemeLength":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.graphemeLength expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "graphemeLength")
		}
		return runtime.NewInt64(int64(native.GraphemeCount(value.Value))), nil
	case "truncateGraphemes":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.truncateGraphemes expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "truncateGraphemes")
		}
		n, err := indexInt(args[0])
		if err != nil {
			return nil, fmt.Errorf("string.truncateGraphemes: %v", err)
		}
		return runtime.String{Value: native.TruncateGraphemes(value.Value, n)}, nil
	case "codePointAt":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.codePointAt expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "codePointAt")
		}
		i, err := indexInt(args[0])
		if err != nil {
			return nil, fmt.Errorf("string.codePointAt: %v", err)
		}
		runes := []rune(value.Value)
		if i < 0 {
			i = len(runes) + i
		}
		if i < 0 || i >= len(runes) {
			return runtime.Null{}, nil
		}
		return runtime.NewInt64(int64(runes[i])), nil
	case "format":
		switch value := receiver.(type) {
		case runtime.String:
			formatted, err := formatString(value.Value, args)
			if err != nil {
				return nil, err
			}
			return runtime.String{Value: formatted}, nil
		case runtime.Decimal:
			if len(args) != 1 {
				return nil, fmt.Errorf("decimal.format expects scale")
			}
			scale, err := decimalFormatScale(args[0])
			if err != nil {
				return nil, err
			}
			return runtime.String{Value: value.Value.FloatString(scale)}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "format")
		}
	case "lower":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "lower")
		}
		return native.StringCaseMethod("lower", value.Value, args)
	case "upper":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "upper")
		}
		return native.StringCaseMethod("upper", value.Value, args)
	case "capitalize":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.capitalize expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "capitalize")
		}
		return runtime.String{Value: native.StringCapitalize(value.Value)}, nil
	case "title":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.title expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "title")
		}
		return runtime.String{Value: native.StringTitle(value.Value)}, nil
	case "isBlank":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.isBlank expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "isBlank")
		}
		return runtime.Bool{Value: native.StringIsBlank(value.Value)}, nil
	case "isDecimal":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.isDecimal expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "isDecimal")
		}
		return runtime.Bool{Value: native.StringIsDecimal(value.Value)}, nil
	case "isNumeric":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.isNumeric expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "isNumeric")
		}
		return runtime.Bool{Value: native.StringIsInt(value.Value) || native.StringIsDecimal(value.Value)}, nil
	case "lines":
		if len(args) != 0 {
			return nil, fmt.Errorf("string.lines expects no arguments")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "lines")
		}
		parts := native.StringLines(value.Value)
		out := make([]runtime.Value, 0, len(parts))
		for _, part := range parts {
			out = append(out, runtime.String{Value: part})
		}
		return &runtime.List{Elements: out}, nil
	case "removePrefix", "removeSuffix":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.%s expects one argument (string)", name)
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
		affix, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("string.%s expects string", name)
		}
		if name == "removePrefix" {
			return runtime.String{Value: native.StringRemovePrefix(value.Value, affix.Value)}, nil
		}
		return runtime.String{Value: native.StringRemoveSuffix(value.Value, affix.Value)}, nil
	case "equalsIgnoreCase":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.equalsIgnoreCase expects one argument (string)")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "equalsIgnoreCase")
		}
		other, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("string.equalsIgnoreCase expects string")
		}
		return runtime.Bool{Value: native.StringEqualsIgnoreCase(value.Value, other.Value)}, nil
	case "containsIgnoreCase":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.containsIgnoreCase expects one argument (string)")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "containsIgnoreCase")
		}
		sub, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("string.containsIgnoreCase expects string")
		}
		return runtime.Bool{Value: native.StringContainsIgnoreCase(value.Value, sub.Value)}, nil
	case "replace":
		if len(args) != 2 && len(args) != 3 {
			return nil, fmt.Errorf("string.replace expects old, new, and optional count")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "replace")
		}
		oldValue, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("string.replace old value must be string")
		}
		newValue, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("string.replace new value must be string")
		}
		count := -1
		if len(args) == 3 {
			var err error
			count, err = indexInt(args[2])
			if err != nil {
				return nil, err
			}
		}
		return runtime.String{Value: strings.Replace(value.Value, oldValue.Value, newValue.Value, count)}, nil
	case "splitRegex":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.splitRegex expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "splitRegex")
		}
		return native.StringRegexSplit(value.Value, args[0])
	case "replaceRegex":
		if len(args) != 2 {
			return nil, fmt.Errorf("string.replaceRegex expects (pattern, replacement)")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "replaceRegex")
		}
		return native.StringRegexReplace(value.Value, args[0], args[1])
	case "matchesRegex":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.matchesRegex expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "matchesRegex")
		}
		return native.StringRegexMatches(value.Value, args[0])
	case "split":
		if len(args) != 1 {
			return nil, fmt.Errorf("string.split expects one argument")
		}
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "split")
		}
		sep, err := singleStringArg(args, "string.split")
		if err != nil {
			return nil, err
		}
		parts := strings.Split(value.Value, sep)
		out := make([]runtime.Value, 0, len(parts))
		for _, part := range parts {
			out = append(out, runtime.String{Value: part})
		}
		return &runtime.List{Elements: out}, nil
	case "indexOf":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.indexOf expects one argument", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case runtime.String:
			needle, err := singleStringArg(args, "string.indexOf")
			if err != nil {
				return nil, err
			}
			byteIndex := strings.Index(value.Value, needle)
			if byteIndex < 0 {
				return runtime.NewInt64(-1), nil
			}
			return runtime.SmallInt{Value: int64(len([]rune(value.Value[:byteIndex])))}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "indexOf")
		}
	case "substring", "slice":
		switch value := receiver.(type) {
		case runtime.String:
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("string.%s expects (start[, end])", name)
			}
			ri := runtime.StringRuneInfo(value.Value)
			n := ri.RuneCount(value.Value)
			start, err := indexInt(args[0])
			if err != nil {
				return nil, fmt.Errorf("string.%s: %v", name, err)
			}
			if start < 0 {
				start = n + start
			}
			if start < 0 {
				start = 0
			}
			if start > n {
				start = n
			}
			end := n
			if len(args) == 2 {
				end, err = indexInt(args[1])
				if err != nil {
					return nil, fmt.Errorf("string.%s: %v", name, err)
				}
				if end < 0 {
					end = n + end
				}
				if end < 0 {
					end = 0
				}
				if end > n {
					end = n
				}
			}
			if start >= end {
				return runtime.String{Value: ""}, nil
			}
			return runtime.String{Value: ri.Substring(value.Value, start, end)}, nil
		case *runtime.List:
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("list.slice expects (start[, end])")
			}
			n := len(value.Elements)
			start, err := indexInt(args[0])
			if err != nil {
				return nil, fmt.Errorf("list.slice: %v", err)
			}
			if start < 0 {
				start = n + start
			}
			if start < 0 {
				start = 0
			}
			if start > n {
				start = n
			}
			end := n
			if len(args) == 2 {
				end, err = indexInt(args[1])
				if err != nil {
					return nil, fmt.Errorf("list.slice: %v", err)
				}
				if end < 0 {
					end = n + end
				}
				if end < 0 {
					end = 0
				}
				if end > n {
					end = n
				}
			}
			if start >= end {
				return runtime.PreserveCollectionType(value, &runtime.List{Elements: nil}), nil
			}
			// A new list: writes to it (or pushes) must not reach the original.
			return runtime.PreserveCollectionType(value, &runtime.List{Elements: append([]runtime.Value(nil), value.Elements[start:end]...)}), nil
		case runtime.Bytes:
			if len(args) < 1 || len(args) > 2 {
				return nil, fmt.Errorf("bytes.slice expects (start[, end])")
			}
			n := len(value.Value)
			start, err := indexInt(args[0])
			if err != nil {
				return nil, fmt.Errorf("bytes.slice: %v", err)
			}
			if start < 0 {
				start = n + start
			}
			if start < 0 {
				start = 0
			}
			if start > n {
				start = n
			}
			end := n
			if len(args) == 2 {
				end, err = indexInt(args[1])
				if err != nil {
					return nil, fmt.Errorf("bytes.slice: %v", err)
				}
				if end < 0 {
					end = n + end
				}
				if end < start {
					end = start
				}
				if end > n {
					end = n
				}
			}
			out := make([]byte, end-start)
			copy(out, value.Value[start:end])
			return runtime.Bytes{Value: out}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
	case "lastIndexOf":
		value, ok := receiver.(runtime.String)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "lastIndexOf")
		}
		if len(args) != 1 {
			return nil, fmt.Errorf("string.lastIndexOf expects one argument")
		}
		needle, ok2 := args[0].(runtime.String)
		if !ok2 {
			return nil, fmt.Errorf("string.lastIndexOf expects string")
		}
		byteIndex := strings.LastIndex(value.Value, needle.Value)
		if byteIndex < 0 {
			return runtime.NewInt64(-1), nil
		}
		return runtime.SmallInt{Value: int64(len([]rune(value.Value[:byteIndex])))}, nil
	case "reverse":
		switch value := receiver.(type) {
		case runtime.String:
			if len(args) != 0 {
				return nil, fmt.Errorf("string.reverse expects no arguments")
			}
			runes := []rune(value.Value)
			for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
				runes[i], runes[j] = runes[j], runes[i]
			}
			return runtime.String{Value: string(runes)}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "reverse")
		}
	case "count":
		switch value := receiver.(type) {
		case runtime.String:
			if len(args) != 1 {
				return nil, fmt.Errorf("string.count expects one argument")
			}
			needle, ok := args[0].(runtime.String)
			if !ok {
				return nil, fmt.Errorf("string.count expects string")
			}
			return runtime.NewInt64(int64(strings.Count(value.Value, needle.Value))), nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "count")
		}
	case "get":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.get expects one argument", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			i, err := indexInt(args[0])
			if err != nil {
				return nil, err
			}
			if i < 0 {
				i = value.Len() + i
			}
			if element, ok := value.At(i); ok {
				return element, nil
			}
			return runtime.Null{}, nil
		case runtime.Dict:
			entry, ok := native.LookupDictEntry(value, args[0])
			if !ok {
				return runtime.Null{}, nil
			}
			return entry.Value, nil
		case runtime.String:
			i, err := indexInt(args[0])
			if err != nil {
				return nil, err
			}
			runes := []rune(value.Value)
			if i < 0 {
				i = len(runes) + i
			}
			if i < 0 || i >= len(runes) {
				return runtime.Null{}, nil
			}
			return runtime.String{Value: string(runes[i])}, nil
		case runtime.Bytes:
			i, err := indexInt(args[0])
			if err != nil {
				return nil, err
			}
			if i < 0 {
				i = len(value.Value) + i
			}
			if i < 0 || i >= len(value.Value) {
				return runtime.Null{}, nil
			}
			return runtime.NewInt64(int64(value.Value[i])), nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "get")
		}
	case "copy":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.copy expects no arguments", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			elems := make([]runtime.Value, len(value.Elements))
			copy(elems, value.Elements)
			return runtime.PreserveCollectionType(value, &runtime.List{Elements: elems}), nil
		case runtime.Dict:
			d := runtime.NewDict()
			value.ForEachEntry(func(k string, e runtime.DictEntry) bool {
				d.PutEntry(k, e)
				return true
			})
			return runtime.PreserveCollectionType(value, d), nil
		case runtime.Set:
			elements := make(map[string]runtime.SetEntry, value.Len())
			for k, v := range value.All() {
				elements[k] = v
			}
			return runtime.PreserveCollectionType(value, runtime.NewSet(elements)), nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "copy")
		}
	case "deepCopy":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.deepCopy expects no arguments", receiver.TypeName())
		}
		switch receiver.(type) {
		case *runtime.List, runtime.Dict, runtime.Set:
			return runtime.CloneValueChecked(receiver)
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "deepCopy")
		}
	case "set":
		if len(args) != 2 {
			return nil, fmt.Errorf("%s.set expects two arguments", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			if value.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
			}
			i, err := indexInt(args[0])
			if err != nil {
				return nil, err
			}
			if i < 0 {
				i = value.Len() + i
			}
			if i < 0 || i >= value.Len() {
				return nil, fmt.Errorf("list index out of range")
			}
			if len(runtime.CollectionElementTypes(value)) > 0 && !vm.collectionWriteMatches(value, 0, args[1]) {
				return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot assign %s to list<%s>", runtime.ElementValueNameWith(args[1], runtime.CollectionElementTypes(value)[0], vm.callableShapes), runtime.ElementTagFor(args[1], runtime.CollectionElementTypes(value)[0]))}
			}
			if !value.SetAt(i, args[1]) {
				return nil, fmt.Errorf("list index out of range")
			}
			return runtime.Null{}, nil
		case runtime.Dict:
			if value.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen dict"}
			}
			if err := vm.vmCheckDictWriteTags(value, args[0], args[1]); err != nil {
				return nil, err
			}
			k, err := native.DictKeyChecked(args[0])
			if err != nil {
				return nil, err
			}
			value.PutEntry(k, runtime.DictEntry{Key: args[0], Value: args[1]})
			return runtime.Null{}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "set")
		}
	case "delete":
		if len(args) != 1 {
			return nil, fmt.Errorf("dict.delete expects one argument")
		}
		value, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "delete")
		}
		if value.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen dict"}
		}
		value.DelEntry(native.DictKey(args[0]))
		return runtime.Null{}, nil
	case "insert":
		if dict, ok := receiver.(runtime.Dict); ok {
			if len(args) != 2 {
				return nil, fmt.Errorf("dict.insert expects two arguments")
			}
			if dict.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen dict"}
			}
			if err := vm.vmCheckDictWriteTags(dict, args[0], args[1]); err != nil {
				return nil, err
			}
			k, err := native.DictKeyChecked(args[0])
			if err != nil {
				return nil, err
			}
			dict.PutEntry(k, runtime.DictEntry{Key: args[0], Value: args[1]})
			return runtime.Null{}, nil
		}
		if list, ok := receiver.(*runtime.List); ok {
			if len(args) != 2 {
				return nil, fmt.Errorf("list.insert expects two arguments (index, item)")
			}
			i, err := indexInt(args[0])
			if err != nil {
				return nil, err
			}
			if i < 0 {
				i = list.Len() + i
			}
			if i < 0 {
				i = 0
			}
			if list.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
			}
			if len(runtime.CollectionElementTypes(list)) > 0 && !vm.collectionWriteMatches(list, 0, args[1]) {
				return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot insert %s to list<%s>", runtime.ElementValueNameWith(args[1], runtime.CollectionElementTypes(list)[0], vm.callableShapes), runtime.ElementTagFor(args[1], runtime.CollectionElementTypes(list)[0]))}
			}
			list.InsertAt(i, args[1])
			return list, nil
		}
		return nil, native.UnknownMethodError(receiver.TypeName(), "insert")
	case "add":
		if len(args) != 1 {
			return nil, fmt.Errorf("set.add expects one argument")
		}
		value, ok := receiver.(runtime.Set)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "add")
		}
		if value.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen set"}
		}
		if len(runtime.CollectionElementTypes(value)) > 0 && !vm.collectionWriteMatches(value, 0, args[0]) {
			return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot add %s to set<%s>", runtime.ElementValueNameWith(args[0], runtime.CollectionElementTypes(value)[0], vm.callableShapes), runtime.ElementTagFor(args[0], runtime.CollectionElementTypes(value)[0]))}
		}
		k, err := native.DictKeyChecked(args[0])
		if err != nil {
			return nil, err
		}
		value.Put(k, runtime.SetEntry{Value: args[0]})
		return value, nil
	case "remove":
		if len(args) != 1 {
			return nil, fmt.Errorf("%s.remove expects one argument", receiver.TypeName())
		}
		switch v := receiver.(type) {
		case runtime.Set:
			if v.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen set"}
			}
			v.Delete(native.DictKey(args[0]))
			return v, nil
		case runtime.Dict:
			if v.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen dict"}
			}
			v.DelEntry(native.DictKey(args[0]))
			return runtime.Null{}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "remove")
		}
	case "toList":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.toList expects no arguments", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			return value, nil
		case runtime.Set:
			return &runtime.List{Elements: orderedSetValues(value)}, nil
		case runtime.Range:
			if err := native.CheckRangeList("range.toList", value.Start, value.End, value.Step, value.Exclusive); err != nil {
				return nil, err
			}
			var elements []runtime.Value
			current := new(big.Int).Set(value.Start)
			step := value.Step
			for rangeContains(current, value.End, step, value.Exclusive) {
				elements = append(elements, runtime.Int{Value: new(big.Int).Set(current)})
				current.Add(current, step)
			}
			return &runtime.List{Elements: elements}, nil
		case runtime.Bytes:
			elements := make([]runtime.Value, len(value.Value))
			for i, b := range value.Value {
				elements[i] = runtime.NewInt64(int64(b))
			}
			return &runtime.List{Elements: elements}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "toList")
		}
	case "union":
		if len(args) != 1 {
			return nil, fmt.Errorf("set.union expects one argument")
		}
		value, ok := receiver.(runtime.Set)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "union")
		}
		other, ok := args[0].(runtime.Set)
		if !ok {
			return nil, fmt.Errorf("set.union expects set")
		}
		elements := value.CopyEntries()
		for key, entry := range other.All() {
			elements[key] = entry
		}
		return runtime.NewSet(elements), nil
	case "intersection":
		if len(args) != 1 {
			return nil, fmt.Errorf("set.intersection expects one argument")
		}
		value, ok := receiver.(runtime.Set)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "intersection")
		}
		other, ok := args[0].(runtime.Set)
		if !ok {
			return nil, fmt.Errorf("set.intersection expects set")
		}
		elements := map[string]runtime.SetEntry{}
		for key, entry := range value.All() {
			if _, exists := other.Lookup(key); exists {
				elements[key] = entry
			}
		}
		return runtime.NewSet(elements), nil
	case "difference":
		if len(args) != 1 {
			return nil, fmt.Errorf("set.difference expects one argument")
		}
		value, ok := receiver.(runtime.Set)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "difference")
		}
		other, ok := args[0].(runtime.Set)
		if !ok {
			return nil, fmt.Errorf("set.difference expects set")
		}
		elements := map[string]runtime.SetEntry{}
		for key, entry := range value.All() {
			if _, exists := other.Lookup(key); !exists {
				elements[key] = entry
			}
		}
		return runtime.NewSet(elements), nil
	case "hasKey":
		if len(args) != 1 {
			return nil, fmt.Errorf("dict.hasKey expects one argument")
		}
		value, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "hasKey")
		}
		_, exists := native.LookupDictEntry(value, args[0])
		return runtime.Bool{Value: exists}, nil
	case "keys":
		if len(args) != 0 {
			return nil, fmt.Errorf("dict.keys expects no arguments")
		}
		value, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "keys")
		}
		keys := make([]runtime.Value, 0, value.Len())
		value.ForEachEntry(func(_ string, e runtime.DictEntry) bool {
			keys = append(keys, e.Key)
			return true
		})
		return &runtime.List{Elements: keys}, nil
	case "values":
		if len(args) != 0 {
			return nil, fmt.Errorf("dict.values expects no arguments")
		}
		value, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "values")
		}
		values := make([]runtime.Value, 0, value.Len())
		value.ForEachEntry(func(_ string, e runtime.DictEntry) bool {
			values = append(values, e.Value)
			return true
		})
		return &runtime.List{Elements: values}, nil
	case "items", "entries":
		if len(args) != 0 {
			return nil, fmt.Errorf("dict.%s expects no arguments", name)
		}
		value, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
		items := make([]runtime.Value, 0, value.Len())
		value.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			items = append(items, &runtime.List{Elements: []runtime.Value{entry.Key, entry.Value}})
			return true
		})
		return &runtime.List{Elements: items}, nil
	case "first":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.first expects no arguments", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			if len(value.Elements) == 0 {
				return runtime.Null{}, nil
			}
			return value.Elements[0], nil
		case runtime.Range:
			if value.Length().Sign() == 0 {
				return runtime.Null{}, nil
			}
			return runtime.Int{Value: new(big.Int).Set(value.Start)}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "first")
		}
	case "last":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.last expects no arguments", receiver.TypeName())
		}
		switch value := receiver.(type) {
		case *runtime.List:
			if len(value.Elements) == 0 {
				return runtime.Null{}, nil
			}
			return value.Elements[len(value.Elements)-1], nil
		case runtime.Range:
			n := value.Length()
			if n.Sign() == 0 {
				return runtime.Null{}, nil
			}
			last := new(big.Int).Mul(value.Step, new(big.Int).Sub(n, big.NewInt(1)))
			last.Add(last, value.Start)
			return runtime.Int{Value: last}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "last")
		}
	case "push":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.push expects one argument")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "push")
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		if len(runtime.CollectionElementTypes(list)) > 0 && !vm.collectionWriteMatches(list, 0, args[0]) {
			return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot push %s to list<%s>", runtime.ElementValueNameWith(args[0], runtime.CollectionElementTypes(list)[0], vm.callableShapes), runtime.ElementTagFor(args[0], runtime.CollectionElementTypes(list)[0]))}
		}
		if runtime.AsyncActive() {
			list.Append(args[0])
		} else {
			list.Elements = append(list.Elements, args[0])
		}
		return list, nil
	case "fill":
		if len(args) != 2 {
			return nil, fmt.Errorf("list.fill expects two arguments (value, count)")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "fill")
		}
		count, err := indexInt(args[1])
		if err != nil {
			return nil, err
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		if count < 0 {
			return nil, vmTypedError{class: "ValueError", message: "list.fill count must be >= 0"}
		}
		if err := native.CheckListGrowth("list.fill", list.Len(), count); err != nil {
			return nil, err
		}
		if count > 0 && len(runtime.CollectionElementTypes(list)) > 0 && !vm.collectionWriteMatches(list, 0, args[0]) {
			return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot fill list<%s> with %s", runtime.ElementTagFor(args[0], runtime.CollectionElementTypes(list)[0]), runtime.ElementValueNameWith(args[0], runtime.CollectionElementTypes(list)[0], vm.callableShapes))}
		}
		for i := 0; i < count; i++ {
			list.Append(args[0])
		}
		return list, nil
	case "append":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.append expects one argument")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "append")
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		if len(runtime.CollectionElementTypes(list)) > 0 {
			if !vm.collectionWriteMatches(list, 0, args[0]) {
				return nil, vmTypedError{
					class:   "TypeError",
					message: fmt.Sprintf("cannot append %s to list<%s>", runtime.ElementValueNameWith(args[0], runtime.CollectionElementTypes(list)[0], vm.callableShapes), runtime.ElementTagFor(args[0], runtime.CollectionElementTypes(list)[0])),
				}
			}
		}
		list.Append(args[0])
		return runtime.Null{}, nil
	case "extend":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.extend expects one argument")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "extend")
		}
		other, ok := args[0].(*runtime.List)
		if !ok {
			return nil, fmt.Errorf("list.extend expects a list argument, got %s", args[0].TypeName())
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		added := other.Items()
		if matched, i := vm.collectionExtendMatches(list, added); !matched {
			return nil, vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot extend list<%s> with %s at index %d", runtime.ElementTagFor(added[i], runtime.CollectionElementTypes(list)[0]), runtime.ElementValueNameWith(added[i], runtime.CollectionElementTypes(list)[0], vm.callableShapes), i)}
		}
		list.AppendAll(added)
		return runtime.Null{}, nil
	case "clear":
		switch v := receiver.(type) {
		case *runtime.List:
			if len(args) != 0 {
				return nil, fmt.Errorf("list.clear expects no arguments")
			}
			if v.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
			}
			v.Clear()
			return runtime.Null{}, nil
		case runtime.Dict:
			if len(args) != 0 {
				return nil, fmt.Errorf("dict.clear expects no arguments")
			}
			if v.Frozen {
				return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen dict"}
			}
			v.Clear()
			return runtime.Null{}, nil
		default:
			return nil, native.UnknownMethodError(receiver.TypeName(), "clear")
		}
	case "shift", "takeFirst", "takeLast", "takeAt":
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
		if name == "shift" {
			return native.ListShift(list, args)
		}
		return native.ListTake(list, name, args)
	case "pop":
		if len(args) != 0 {
			return nil, fmt.Errorf("list.pop expects no arguments")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "pop")
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		list.RemoveLast()
		return list, nil
	case "removeAt":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.removeAt expects one argument")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "removeAt")
		}
		i, err := indexInt(args[0])
		if err != nil {
			return nil, err
		}
		if i < 0 {
			i = list.Len() + i
		}
		if i < 0 || i >= list.Len() {
			return nil, fmt.Errorf("list index out of range")
		}
		if list.Frozen {
			return nil, vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
		}
		if _, ok := list.RemoveAt(i); !ok {
			return nil, fmt.Errorf("list index out of range")
		}
		return list, nil
	case "concat":
		if len(args) != 1 {
			return nil, fmt.Errorf("list.concat expects one argument")
		}
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "concat")
		}
		other, ok := args[0].(*runtime.List)
		if !ok {
			return nil, fmt.Errorf("list.concat expects a list argument")
		}
		tail := other.Items()
		newElements := make([]runtime.Value, len(list.Elements)+len(tail))
		copy(newElements, list.Elements)
		copy(newElements[len(list.Elements):], tail)
		return &runtime.List{Elements: newElements}, nil
	case "join":
		list, ok := receiver.(*runtime.List)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "join")
		}
		if len(args) != 1 {
			return nil, fmt.Errorf("list.join expects one argument (separator)")
		}
		sep, ok2 := args[0].(runtime.String)
		if !ok2 {
			return nil, fmt.Errorf("list.join separator must be a string")
		}
		parts := make([]string, len(list.Elements))
		for i, el := range list.Elements {
			parts[i] = el.Inspect()
		}
		return runtime.String{Value: strings.Join(parts, sep.Value)}, nil
	case "merge":
		dict, ok := receiver.(runtime.Dict)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "merge")
		}
		if len(args) != 1 {
			return nil, fmt.Errorf("dict.merge expects one argument")
		}
		other, ok2 := args[0].(runtime.Dict)
		if !ok2 {
			return nil, fmt.Errorf("dict.merge expects a dict argument")
		}
		merged := runtime.NewDictHint(dict.Len() + other.Len())
		dict.ForEachEntry(func(k string, e runtime.DictEntry) bool { merged.PutEntry(k, e); return true })
		other.ForEachEntry(func(k string, e runtime.DictEntry) bool { merged.PutEntry(k, e); return true })
		return merged, nil
	case "abs":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.abs expects no arguments", receiver.TypeName())
		}
		return native.NumericAbs(receiver)
	case "isZero":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.isZero expects no arguments", receiver.TypeName())
		}
		return numericSignCheck(receiver, func(sign int) bool { return sign == 0 })
	case "isPositive":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.isPositive expects no arguments", receiver.TypeName())
		}
		return numericSignCheck(receiver, func(sign int) bool { return sign > 0 })
	case "isNegative":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.isNegative expects no arguments", receiver.TypeName())
		}
		return numericSignCheck(receiver, func(sign int) bool { return sign < 0 })
	case "isNaN":
		if len(args) != 0 {
			return nil, fmt.Errorf("float.isNaN expects no arguments")
		}
		value, ok := receiver.(runtime.Float)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "isNaN")
		}
		return runtime.Bool{Value: math.IsNaN(value.Value)}, nil
	case "isInf":
		if len(args) != 0 {
			return nil, fmt.Errorf("float.isInf expects no arguments")
		}
		value, ok := receiver.(runtime.Float)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "isInf")
		}
		return runtime.Bool{Value: math.IsInf(value.Value, 0)}, nil
	case "isInt":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.isInt expects no arguments", receiver.TypeName())
		}
		switch v := receiver.(type) {
		case runtime.String:
			return runtime.Bool{Value: native.StringIsInt(v.Value)}, nil
		case runtime.Float:
			return runtime.Bool{Value: native.FloatIsInt(v.Value)}, nil
		case runtime.Decimal:
			return runtime.Bool{Value: v.Value.IsInt()}, nil
		}
		return nil, native.UnknownMethodError(receiver.TypeName(), name)
	case "round":
		return native.NumericRoundMethod(receiver, args, native.RoundHalfAwayZero, receiver.TypeName()+".round")
	case "floor":
		return native.NumericRoundMethod(receiver, args, native.RoundFloor, receiver.TypeName()+".floor")
	case "ceil":
		return native.NumericRoundMethod(receiver, args, native.RoundCeil, receiver.TypeName()+".ceil")
	case "truncate":
		return native.NumericRoundMethod(receiver, args, native.RoundTrunc, receiver.TypeName()+".truncate")
	case "sign":
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.sign expects no arguments", receiver.TypeName())
		}
		return native.NumericSign(receiver)
	case "clamp":
		if len(args) != 2 {
			return nil, fmt.Errorf("%s.clamp expects two arguments", receiver.TypeName())
		}
		return native.NumericClamp(receiver, args[0], args[1])
	case "isEven", "isOdd":
		if len(args) != 0 {
			return nil, fmt.Errorf("int.%s expects no arguments", name)
		}
		bi, ok := native.IntValueToBigInt(receiver)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), name)
		}
		even := bi.Bit(0) == 0
		if name == "isOdd" {
			return runtime.Bool{Value: !even}, nil
		}
		return runtime.Bool{Value: even}, nil
	case "not":
		if len(args) != 0 {
			return nil, fmt.Errorf("bool.not expects no arguments")
		}
		value, ok := receiver.(runtime.Bool)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "not")
		}
		return runtime.Bool{Value: !value.Value}, nil
	case "toString":
		if value, ok := receiver.(runtime.Decimal); ok {
			if len(args) > 1 {
				return nil, fmt.Errorf("decimal.toString expects optional scale")
			}
			scale := 10
			if len(args) == 1 {
				var err error
				scale, err = decimalFormatScale(args[0])
				if err != nil {
					return nil, err
				}
			}
			if len(args) == 0 {
				return runtime.String{Value: runtime.FormatDecimal(value.Value)}, nil
			}
			return runtime.String{Value: value.Value.FloatString(scale)}, nil
		}
		switch receiver.(type) {
		case runtime.SmallInt, runtime.Int:
			base, err := native.IntBaseArg(args, "int.toString")
			if err != nil {
				return nil, err
			}
			if base == 10 {
				return runtime.String{Value: receiver.Inspect()}, nil
			}
			s, err := native.IntFormatBase(receiver, base)
			if err != nil {
				return nil, err
			}
			return runtime.String{Value: s}, nil
		}
		if len(args) != 0 {
			return nil, fmt.Errorf("%s.toString expects no arguments", receiver.TypeName())
		}
		if value, ok := receiver.(runtime.Bytes); ok {
			return native.BytesToUTF8String(value.Value, "bytes.toString")
		}
		return runtime.String{Value: receiver.Inspect()}, nil
	case "toHex":
		if len(args) != 0 {
			return nil, fmt.Errorf("bytes.toHex expects no arguments")
		}
		value, ok := receiver.(runtime.Bytes)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "toHex")
		}
		return runtime.String{Value: hex.EncodeToString(value.Value)}, nil
	case "toBase64":
		if len(args) != 0 {
			return nil, fmt.Errorf("bytes.toBase64 expects no arguments")
		}
		value, ok := receiver.(runtime.Bytes)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "toBase64")
		}
		return runtime.String{Value: base64.StdEncoding.EncodeToString(value.Value)}, nil
	case "toBase64Url":
		if len(args) != 0 {
			return nil, fmt.Errorf("bytes.toBase64Url expects no arguments")
		}
		value, ok := receiver.(runtime.Bytes)
		if !ok {
			return nil, native.UnknownMethodError(receiver.TypeName(), "toBase64Url")
		}
		return runtime.String{Value: base64.RawURLEncoding.EncodeToString(value.Value)}, nil
	default:
		return nil, native.UnknownMethodError(receiver.TypeName(), name)
	}
}

func primitiveLength(receiver runtime.Value) (runtime.Value, error) {
	switch value := receiver.(type) {
	case runtime.String:
		return runtime.SmallInt{Value: int64(runtime.StringRuneCount(value.Value))}, nil
	case runtime.Bytes:
		return runtime.SmallInt{Value: int64(len(value.Value))}, nil
	case *runtime.List:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.Dict:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.Set:
		return runtime.SmallInt{Value: int64(value.Len())}, nil
	case runtime.Range:
		return runtime.Int{Value: value.Length()}, nil
	default:
		return nil, native.UnknownMethodError(receiver.TypeName(), "length")
	}
}

func singleStringArg(args []runtime.Value, label string) (string, error) {
	value, ok := args[0].(runtime.String)
	if !ok {
		return "", fmt.Errorf("%s expects string", label)
	}
	return value.Value, nil
}

func formatArgs(args []runtime.Value) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		out[i] = formatArg(arg)
	}
	return out
}

func formatString(format string, args []runtime.Value) (string, error) {
	formatted := fmt.Sprintf(format, formatArgs(args)...)
	if strings.Contains(formatted, "%!") {
		return "", fmt.Errorf("invalid string.format arguments for %q", format)
	}
	return formatted, nil
}

func decimalFormatScale(value runtime.Value) (int, error) {
	scale, err := indexInt(value)
	if err != nil {
		return 0, fmt.Errorf("decimal scale must be int")
	}
	if scale < 0 || scale > 10000 {
		return 0, fmt.Errorf("decimal scale must be between 0 and 10000")
	}
	return scale, nil
}

func formatArg(value runtime.Value) any {
	switch value := value.(type) {
	case runtime.Null:
		return nil
	case runtime.Bool:
		return value.Value
	case runtime.SmallInt:
		return value.Value
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64()
		}
		return value.Value.String()
	case runtime.Decimal:
		f, _ := value.Value.Float64()
		return f
	case runtime.Float:
		return value.Value
	case runtime.String:
		return value.Value
	case runtime.Bytes:
		return value.Value
	default:
		return value.Inspect()
	}
}

func numericSignCheck(value runtime.Value, check func(int) bool) (runtime.Value, error) {
	switch value := value.(type) {
	case runtime.SmallInt:
		sign := 0
		if value.Value > 0 {
			sign = 1
		} else if value.Value < 0 {
			sign = -1
		}
		return runtime.Bool{Value: check(sign)}, nil
	case runtime.Int:
		return runtime.Bool{Value: check(value.Value.Sign())}, nil
	case runtime.Decimal:
		return runtime.Bool{Value: check(value.Value.Sign())}, nil
	case runtime.Float:
		sign := 0
		if value.Value > 0 {
			sign = 1
		} else if value.Value < 0 {
			sign = -1
		}
		return runtime.Bool{Value: check(sign)}, nil
	default:
		return nil, fmt.Errorf("%s has no numeric sign methods", value.TypeName())
	}
}

func valuesEqual(left runtime.Value, right runtime.Value) bool {
	var guard runtime.EqualityGuard
	return valuesEqualIn(left, right, &guard, 0)
}

func valuesEqualIn(left runtime.Value, right runtime.Value, guard *runtime.EqualityGuard, depth int) bool {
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
	if eq, both := runtime.NumericValuesEqual(left, right); both {
		return eq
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
			if !valuesEqualIn(element, rightItems[i], guard, depth+1) {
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
			if !ok || !valuesEqualIn(entry.Key, other.Key, guard, depth+1) || !valuesEqualIn(entry.Value, other.Value, guard, depth+1) {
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
			if !ok || !valuesEqualIn(entry.Value, other.Value, guard, depth+1) {
				return false
			}
		}
		return true
	case runtime.EnumVariant:
		rv, ok := right.(runtime.EnumVariant)
		if !ok || !runtime.SameEnumDef(leftValue.Enum, rv.Enum) || leftValue.Variant != rv.Variant || len(leftValue.Fields) != len(rv.Fields) {
			return false
		}
		for i, f := range leftValue.Fields {
			if !valuesEqualIn(f, rv.Fields[i], guard, depth+1) {
				return false
			}
		}
		return true
	case *runtime.Instance:
		rightValue, ok := right.(*runtime.Instance)
		if !ok || !runtime.SameClassDecl(leftValue.Class, rightValue.Class) || leftValue.FieldCount() != rightValue.FieldCount() {
			return false
		}
		for name, value := range leftValue.Fields() {
			other, ok := rightValue.GetField(name)
			if !ok || !valuesEqualIn(value, other, guard, depth+1) {
				return false
			}
		}
		return true
	}
	return primitiveEqual(left, right)
}

func orderedSetValues(value runtime.Set) []runtime.Value {
	keys := make([]string, 0, value.Len())
	for key := range value.All() {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]runtime.Value, 0, len(keys))
	for _, key := range keys {
		values = append(values, value.Entry(key).Value)
	}
	return values
}

func vmHTTPHeadersMethod(receiver runtime.HTTPHeaders, name string, args []runtime.Value) (runtime.Value, error) {
	headers := vmCopyHTTPHeaders(receiver)
	switch name {
	case "get":
		key, err := vmSingleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		values := headers.Values[key]
		if len(values) == 0 {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: values[0]}, nil
	case "getAll":
		key, err := vmSingleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		values := headers.Values[key]
		elements := make([]runtime.Value, len(values))
		for i, value := range values {
			elements[i] = runtime.String{Value: value}
		}
		return &runtime.List{Elements: elements}, nil
	case "has":
		key, err := vmSingleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: len(headers.Values[key]) > 0}, nil
	case "set":
		key, value, err := vmHeaderNameValue(name, args)
		if err != nil {
			return nil, err
		}
		headers.Values[key] = []string{value}
		return headers, nil
	case "add":
		key, value, err := vmHeaderNameValue(name, args)
		if err != nil {
			return nil, err
		}
		headers.Values[key] = append(headers.Values[key], value)
		return headers, nil
	case "delete":
		key, err := vmSingleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		delete(headers.Values, key)
		return headers, nil
	case "keys":
		if len(args) != 0 {
			return nil, fmt.Errorf("http.Headers.keys expects no arguments")
		}
		keys := make([]string, 0, len(headers.Values))
		for key := range headers.Values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		elements := make([]runtime.Value, len(keys))
		for i, key := range keys {
			elements[i] = runtime.String{Value: key}
		}
		return &runtime.List{Elements: elements}, nil
	case "toDict":
		if len(args) != 0 {
			return nil, fmt.Errorf("http.Headers.toDict expects no arguments")
		}
		return vmHTTPHeadersToDict(headers), nil
	default:
		return nil, fmt.Errorf("http.Headers has no method %s", name)
	}
}

func vmCopyHTTPHeaders(headers runtime.HTTPHeaders) runtime.HTTPHeaders {
	out := runtime.HTTPHeaders{Values: map[string][]string{}}
	for key, values := range headers.Values {
		out.Values[http.CanonicalHeaderKey(key)] = append([]string(nil), values...)
	}
	return out
}

func vmHTTPHeadersToDict(headers runtime.HTTPHeaders) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	for key, values := range headers.Values {
		keyValue := runtime.String{Value: http.CanonicalHeaderKey(key)}
		var value runtime.Value
		if len(values) == 1 {
			value = runtime.String{Value: values[0]}
		} else {
			elements := make([]runtime.Value, len(values))
			for i, item := range values {
				elements[i] = runtime.String{Value: item}
			}
			value = &runtime.List{Elements: elements}
		}
		entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
	}
	return runtime.DictFromEntries(entries, nil)
}

func vmSingleHeaderName(method string, args []runtime.Value) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("http.Headers.%s expects name", method)
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return "", native.OptionValueError("http.Headers.%s name must be string", method)
	}
	return http.CanonicalHeaderKey(name.Value), nil
}

func vmHeaderNameValue(method string, args []runtime.Value) (string, string, error) {
	if len(args) != 2 {
		return "", "", fmt.Errorf("http.Headers.%s expects name and value", method)
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return "", "", native.OptionValueError("http.Headers.%s name must be string", method)
	}
	value, ok := args[1].(runtime.String)
	if !ok {
		return "", "", native.OptionValueError("http.Headers.%s value must be string", method)
	}
	return http.CanonicalHeaderKey(name.Value), value.Value, nil
}

func primitiveEqual(left runtime.Value, right runtime.Value) bool {
	switch leftValue := left.(type) {
	case runtime.Set:
		rightValue, ok := right.(runtime.Set)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		for key, entry := range leftValue.All() {
			other, ok := rightValue.Lookup(key)
			if !ok || !primitiveEqual(entry.Value, other.Value) {
				return false
			}
		}
		return true
	case *runtime.Instance:
		rightValue, ok := right.(*runtime.Instance)
		return ok && leftValue == rightValue
	}
	eq, _ := runtime.LeafValuesEqual(left, right)
	return eq
}

func (vm *VM) errorsIs(args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("errors.is expects two arguments")
	}
	err, ok := runtime.AsError(args[0])
	if !ok {
		return nil, fmt.Errorf("errors.is: first argument must be an error, got %s", args[0].TypeName())
	}
	target, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("errors.is: second argument must be a string class name")
	}
	matched := runtime.ErrorIsNamed(err, target.Value)
	if !matched && runtime.ErrorClassOf(err) == nil {
		matched = vm.errorTypeMatches(err.Class, target.Value)
	}
	return runtime.Bool{Value: matched}, nil
}

func (vm *VM) errorTypeMatches(class string, target string) bool {
	// Strip an optional module prefix - `catch (errors.HttpException e)`
	// or `instanceof errors.HttpException` matches the bare class name
	// the parent chain records.
	target = stripModulePrefix(target)
	if target == "" || target == "Error" {
		// FatalError is its own tier, not an Error.
		return class != "FatalError"
	}
	seen := map[string]bool{}
	for current := class; current != ""; current = vm.errorParent(current) {
		key := strings.ToLower(current)
		if seen[key] {
			return false
		}
		seen[key] = true
		if strings.EqualFold(stripModulePrefix(current), target) {
			return true
		}
	}
	return false
}

// nominalTarget is the identity a type name written in the running module, or an exact target, gives a class.
func (vm *VM) nominalTarget(target string) (module, name string, ok bool) {
	if id, cached := vm.nominalIDs[target]; cached && id.ok && !vm.canonicalNames {
		return id.module, id.name, true
	}
	if module, name, exact := parseExactInstanceofTarget(target); exact {
		if module == "" || module == vm.moduleName {
			return vm.moduleName, name, true
		}
		id := vm.exportedNominal(module, name)
		if !id.ok {
			return module, name, true
		}
		if vm.nominalIDs == nil {
			vm.nominalIDs = map[string]nominalID{}
		}
		vm.nominalIDs[target] = id
		return id.module, id.name, true
	}
	return vm.nominalIdentity(target)
}

// errorMatches decides a type test against an error by class identity.
func (vm *VM) errorMatches(err runtime.Error, target string) bool {
	module, name, ok := vm.nominalTarget(target)
	return ok && vm.errorHasIdentity(err, module, name)
}

func (vm *VM) errorHasIdentity(err runtime.Error, module, name string) bool {
	if runtime.ErrorMatchesExact(err, module, name) {
		return true
	}
	return runtime.ErrorClassOf(err) == nil && vm.errorTypeMatches(err.Class, name)
}

func (vm *VM) errorParent(class string) string {
	for _, info := range vm.chunk.Classes {
		if !strings.EqualFold(info.Name, class) {
			continue
		}
		if info.ParentIndex >= 0 && int(info.ParentIndex) < len(vm.chunk.Classes) {
			return vm.chunk.Classes[info.ParentIndex].Name
		}
		return info.ParentName
	}
	return runtime.BuiltinErrorParent(class)
}

func (vm *VM) classExtendsBuiltinError(classInfo *ClassInfo) bool {
	isError, _ := vm.errorAncestry(classInfo)
	return isError
}
