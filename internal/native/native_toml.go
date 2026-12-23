package native

import (
	"bytes"
	"fmt"
	"geblang/internal/runtime"
	"reflect"
	"strconv"
	"strings"

	tomllib "github.com/BurntSushi/toml"
)

func registerTOML(r *Registry) {
	r.Register("toml", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "toml.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseTOMLText(text)
		if parseErr != nil {
			return nil, ParseFailure(parseErr)
		}
		return value, nil
	})
	r.Register("toml", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "toml.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseTOMLText(text)
		if parseErr != nil {
			return ParseResult(false, runtime.Null{}, parseErr), nil
		}
		return ParseResult(true, value, nil), nil
	})
	r.Register("toml", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		return tomlStringifyCtx(ConversionContext{}, args)
	})
	r.Register("toml", "parseAs", func(args []runtime.Value) (runtime.Value, error) {
		return tomlParseAsCtx(ConversionContext{}, args)
	})
	r.Register("toml", "validate", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "toml.validate")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseTOMLText(text)
		return runtime.Bool{Value: parseErr == nil}, nil
	})
	r.Register("toml", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "toml.validateDetailed")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseTOMLText(text)
		if parseErr != nil {
			return ValidationResult(false, parseErr), nil
		}
		return ValidationResult(true, nil), nil
	})
}

func tomlStringifyCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("toml.stringify expects a value and an optional options dict")
	}
	if len(args) == 2 {
		var err error
		if ctx.SortKeys, err = stringifySortKeys(args[1], "toml.stringify"); err != nil {
			return nil, err
		}
	}
	value := args[0]
	if instance, ok := value.(*runtime.Instance); ok {
		serialized, called, err := invokeInstanceSerialize(ctx, instance)
		if err != nil {
			return nil, err
		}
		if called {
			value = serialized
		} else {
			value = publicFieldsDict(instance)
		}
	}
	if _, ok := value.(runtime.Dict); !ok {
		return nil, fmt.Errorf("toml.stringify expects a dict at top level")
	}
	top, err := tomlOrderedValue(ctx, value)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := tomllib.NewEncoder(&out).Encode(top); err != nil {
		return nil, err
	}
	return runtime.String{Value: strings.TrimSuffix(out.String(), "\n")}, nil
}

func tomlParseAsCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	text, class, err := parseAsArgs(args, "toml.parseAs")
	if err != nil {
		return nil, err
	}
	value, parseErr := ParseTOMLText(text)
	if parseErr != nil {
		return nil, ParseFailure(parseErr)
	}
	ctx.exponents = &runtime.ExponentBudget{}
	return deserializeIntoClassCtx(ctx, class, value)
}

// tomlOrderedValue turns dicts into generated structs, whose field order the TOML encoder keeps.
func tomlOrderedValue(ctx ConversionContext, value runtime.Value) (any, error) {
	outer := ctx
	ctx, err := GuardNesting(ctx, value, "toml")
	if err != nil {
		return nil, err
	}
	switch v := value.(type) {
	case *runtime.List:
		items := make([]any, 0, v.Len())
		for _, item := range v.Items() {
			converted, err := tomlOrderedValue(ctx, item)
			if err != nil {
				return nil, err
			}
			items = append(items, converted)
		}
		return items, nil
	case runtime.Dict:
		keys, values, err := orderedStringEntries(ctx, v, "toml.stringify")
		if err != nil {
			return nil, err
		}
		fields := make([]reflect.StructField, len(keys))
		converted := make([]any, len(keys))
		for i, key := range keys {
			if strings.Contains(key, ",") {
				return ValueToTOMLCtx(outer, value)
			}
			if converted[i], err = tomlOrderedValue(ctx, values[i]); err != nil {
				return nil, err
			}
			fields[i] = reflect.StructField{
				Name: "F" + strconv.Itoa(i),
				Type: reflect.TypeOf((*any)(nil)).Elem(),
				Tag:  reflect.StructTag("toml:" + strconv.Quote(key)),
			}
		}
		out := reflect.New(reflect.StructOf(fields)).Elem()
		for i, item := range converted {
			if item != nil {
				out.Field(i).Set(reflect.ValueOf(item))
			}
		}
		return out.Interface(), nil
	case *runtime.Instance:
		serialized, called, err := invokeInstanceSerialize(ctx, v)
		if err != nil {
			return nil, err
		}
		if called {
			return tomlOrderedValue(ctx, serialized)
		}
		return tomlOrderedValue(ctx, publicFieldsDict(v))
	case runtime.Set:
		return tomlOrderedValue(ctx, setAsList(v))
	}
	return ValueToTOMLCtx(outer, value)
}
