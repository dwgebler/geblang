package native

import (
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"geblang/internal/runtime"
)

// ConvertParsedNumbers converts parsed numbers, including numeric collection elements, to a declared field type; text that becomes a decimal is charged to budget when one is given.
func ConvertParsedNumbers(value runtime.Value, declared string, budget *runtime.ExponentBudget) (runtime.Value, error) {
	declared = strings.TrimPrefix(strings.TrimSpace(declared), "?")
	switch declared {
	case "int", "float", "decimal":
		return convertParsedNumber(value, declared, budget)
	}
	if isInstantName(declared) {
		if text, ok := value.(runtime.String); ok {
			return convertParsedInstant(text, budget)
		}
		return value, nil
	}
	if strings.HasSuffix(declared, "[]") {
		return convertParsedList(value, strings.TrimSuffix(declared, "[]"), budget)
	}
	name, args, ok := splitGenericType(declared)
	if !ok {
		return value, nil
	}
	switch {
	case name == "list" && len(args) == 1:
		return convertParsedList(value, args[0], budget)
	case name == "dict" && len(args) == 2:
		dict, isDict := value.(runtime.Dict)
		if !isDict {
			return value, nil
		}
		out := runtime.NewDictHint(dict.Len())
		var err error
		dict.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
			entry.Value, err = ConvertParsedNumbers(entry.Value, args[1], budget)
			out.PutEntry(key, entry)
			return err == nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}
	return value, nil
}

// isInstantName accepts any qualifier, because an import alias (dt.Instant) cannot be resolved here.
func isInstantName(t string) bool { return t == "Instant" || strings.HasSuffix(t, ".Instant") }

func convertParsedInstant(text runtime.String, budget *runtime.ExponentBudget) (runtime.Value, error) {
	if err := budget.ChargeText(text.Value); err != nil {
		return nil, err
	}
	if parsed, err := time.Parse(time.RFC3339Nano, text.Value); err == nil {
		return instantFromTime(parsed), nil
	}
	if budget != nil {
		for _, layout := range budget.DateLayouts {
			if parsed, err := time.Parse(layout, text.Value); err == nil {
				return instantFromTime(parsed), nil
			}
		}
	}
	return text, nil
}

func convertParsedList(value runtime.Value, element string, budget *runtime.ExponentBudget) (runtime.Value, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return value, nil
	}
	elements := make([]runtime.Value, len(list.Elements))
	for i, item := range list.Elements {
		converted, err := ConvertParsedNumbers(item, element, budget)
		if err != nil {
			return nil, err
		}
		elements[i] = converted
	}
	return &runtime.List{Elements: elements}, nil
}

// decimalText is plain decimal notation; yaml and toml write decimals as such strings to keep their precision.
var decimalText = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
})

func convertParsedNumber(value runtime.Value, target string, budget *runtime.ExponentBudget) (runtime.Value, error) {
	if text, isString := value.(runtime.String); isString && target == "decimal" {
		if err := budget.ChargeText(text.Value); err != nil {
			return nil, err
		}
		if !decimalText().MatchString(text.Value) {
			return value, nil
		}
		parse := runtime.ParseDecimalText
		if budget != nil {
			parse = budget.ParseDecimal
		}
		parsed, err := parse(text.Value)
		if errors.Is(err, runtime.ErrExponentBudget) {
			return nil, err
		}
		if err == nil {
			return parsed, nil
		}
	}
	rat, ok := parsedNumberRat(value)
	if !ok {
		return value, nil
	}
	switch target {
	case "float":
		if _, isFloat := value.(runtime.Float); isFloat {
			return value, nil
		}
		f, _ := rat.Float64()
		return runtime.Float{Value: f}, nil
	case "decimal":
		if _, isDecimal := value.(runtime.Decimal); isDecimal {
			return value, nil
		}
		return runtime.Decimal{Value: rat}, nil
	case "int":
		switch value.(type) {
		case runtime.Int, runtime.SmallInt:
			return value, nil
		}
		if !rat.IsInt() {
			return value, nil
		}
		n := new(big.Int).Set(rat.Num())
		if n.IsInt64() {
			return runtime.SmallInt{Value: n.Int64()}, nil
		}
		return runtime.Int{Value: n}, nil
	}
	return value, nil
}

func parsedNumberRat(value runtime.Value) (*big.Rat, bool) {
	switch v := value.(type) {
	case runtime.SmallInt:
		return new(big.Rat).SetInt64(v.Value), true
	case runtime.Int:
		return new(big.Rat).SetInt(v.Value), true
	case runtime.Decimal:
		return new(big.Rat).Set(v.Value), true
	case runtime.Float:
		// The shortest decimal form keeps 0.1 exact, matching `as decimal`.
		rat, ok := new(big.Rat).SetString(strconv.FormatFloat(v.Value, 'g', -1, 64))
		return rat, ok
	}
	return nil, false
}

func splitGenericType(typ string) (string, []string, bool) {
	open := strings.IndexByte(typ, '<')
	if open <= 0 || !strings.HasSuffix(typ, ">") || runtime.IsSignatureTypeString(typ) {
		return "", nil, false
	}
	return strings.ToLower(strings.TrimSpace(typ[:open])), runtime.SplitTypeString(typ[open+1:len(typ)-1], ','), true
}
