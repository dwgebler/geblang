package native

import (
	"bytes"
	"encoding/json"
	"fmt"
	"geblang/internal/runtime"
	"strings"
)

func registerJSON(r *Registry) {
	r.Register("json", "write", func(args []runtime.Value) (runtime.Value, error) { return jsonWriteCtx(ConversionContext{}, args) })
	r.Register("json", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "json.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseJSONText(text)
		if parseErr != nil {
			return nil, fmt.Errorf("%s", parseErr.Message)
		}
		return value, nil
	})
	r.Register("json", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		return jsonStringifyCtx(ConversionContext{}, args)
	})
	r.Register("json", "validate", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "json.validate")
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: json.Valid([]byte(text)) && jsonDepthWithinLimit(text)}, nil
	})
	r.Register("json", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "json.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseJSONText(text)
		if parseErr != nil {
			return ParseResult(false, runtime.Null{}, parseErr), nil
		}
		return ParseResult(true, value, nil), nil
	})
	r.Register("json", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "json.validateDetailed")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseJSONText(text)
		if parseErr != nil {
			return ValidationResult(false, parseErr), nil
		}
		return ValidationResult(true, nil), nil
	})
	r.Register("json", "parseAs", func(args []runtime.Value) (runtime.Value, error) {
		return jsonParseAsCtx(ConversionContext{}, args)
	})
}

func jsonStringifyCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("json.stringify expects a value and an optional options dict")
	}
	indent := ""
	if len(args) == 2 {
		var err error
		if ctx.SortKeys, err = stringifySortKeys(args[1], "json.stringify"); err != nil {
			return nil, err
		}
		if indent, err = jsonIndentOption(args[1].(runtime.Dict)); err != nil {
			return nil, err
		}
	}
	out, err := EncodeJSONValueCtx(ctx, args[0])
	if err != nil {
		return nil, err
	}
	if indent != "" {
		var pretty bytes.Buffer
		if err := json.Indent(&pretty, []byte(out), "", indent); err != nil {
			return nil, err
		}
		out = pretty.String()
	}
	return runtime.String{Value: out}, nil
}

// stringifySortKeys reads opts.sortKeys for the json, yaml and toml stringify functions.
func stringifySortKeys(opts runtime.Value, label string) (bool, error) {
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("%s options must be a dict", label)
	}
	value, found := dictLookup(dict, "sortKeys")
	if !found {
		return false, nil
	}
	flag, ok := value.(runtime.Bool)
	if !ok {
		return false, fmt.Errorf("%s options.sortKeys must be bool", label)
	}
	return flag.Value, nil
}

// jsonIndentOption accepts a space count or a literal indent string.
func jsonIndentOption(opts runtime.Dict) (string, error) {
	value, found := dictLookup(opts, "indent")
	if !found {
		return "", nil
	}
	if s, ok := value.(runtime.String); ok {
		return s.Value, nil
	}
	n, ok := AsInt64(value)
	if !ok || n < 0 || n > 16 {
		return "", fmt.Errorf("json.stringify options.indent must be a string or an int from 0 to 16")
	}
	return strings.Repeat(" ", int(n)), nil
}

func jsonParseAsCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	text, class, err := parseAsArgs(args, "json.parseAs")
	if err != nil {
		return nil, err
	}
	value, parseErr := ParseJSONText(text)
	if parseErr != nil {
		return nil, fmt.Errorf("%s", parseErr.Message)
	}
	return deserializeIntoClassCtx(ctx, class, value)
}
