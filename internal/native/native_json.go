package native

import (
	"bytes"
	"encoding/json"
	"fmt"
	"geblang/internal/runtime"
	"slices"
	"strings"
)

func registerJSON(r *Registry) {
	r.Register("json", "write", func(args []runtime.Value) (runtime.Value, error) { return jsonWriteCtx(ConversionContext{}, args) })
	r.Register("json", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, opts, err := jsonTextArgs(args, "json.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := parseJSONLimited(text, opts.allowDuplicateKeys, opts.maxValues)
		if parseErr != nil {
			return nil, ParseFailure(parseErr)
		}
		return value, nil
	})
	r.Register("json", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		return jsonStringifyCtx(ConversionContext{}, args)
	})
	r.Register("json", "validate", func(args []runtime.Value) (runtime.Value, error) {
		text, opts, err := jsonTextArgs(args, "json.validate")
		if err != nil {
			return nil, err
		}
		if !json.Valid([]byte(text)) {
			return runtime.Bool{Value: false}, nil
		}
		if opts.allowDuplicateKeys && opts.maxValues == 0 {
			return runtime.Bool{Value: jsonDepthWithinLimit(text)}, nil
		}
		_, parseErr := parseJSONLimited(text, opts.allowDuplicateKeys, opts.maxValues)
		return runtime.Bool{Value: parseErr == nil}, nil
	})
	r.Register("json", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, opts, err := jsonTextArgs(args, "json.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := parseJSONLimited(text, opts.allowDuplicateKeys, opts.maxValues)
		if parseErr != nil {
			return ParseResult(false, runtime.Null{}, parseErr), nil
		}
		return ParseResult(true, value, nil), nil
	})
	r.Register("json", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, opts, err := jsonTextArgs(args, "json.validateDetailed")
		if err != nil {
			return nil, err
		}
		_, parseErr := parseJSONLimited(text, opts.allowDuplicateKeys, opts.maxValues)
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
		if err = rejectUnknownOptions(args[1].(runtime.Dict), "json.stringify", "sortKeys", "indent"); err != nil {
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
	var opts jsonParseOptions
	if len(args) == 3 {
		var err error
		if opts, err = jsonParseOptionsFrom(args[2], "json.parseAs", "allowMissingFields"); err != nil {
			return nil, err
		}
		args = args[:2]
	}
	text, class, err := parseAsArgs(args, "json.parseAs")
	if err != nil {
		return nil, err
	}
	ctx.exponents = &runtime.ExponentBudget{}
	value, parseErr := parseJSONBudget(text, opts.allowDuplicateKeys, opts.maxValues, ctx.exponents)
	if parseErr != nil {
		return nil, ParseFailure(parseErr)
	}
	result, err := deserializeIntoClassCtx(ctx, class, value)
	if err != nil {
		return nil, err
	}
	if !opts.allowMissingFields {
		if missing := missingRequiredFields(result, value, "", ctx.exponents.Arguments, nil); len(missing) > 0 {
			return nil, missingFieldsError(missing)
		}
	}
	return result, nil
}

type jsonParseOptions struct {
	allowDuplicateKeys bool
	allowMissingFields bool
	maxValues          int64
}

func jsonTextArgs(args []runtime.Value, label string) (string, jsonParseOptions, error) {
	if len(args) == 2 {
		text, ok := args[0].(runtime.String)
		if !ok {
			return "", jsonParseOptions{}, fmt.Errorf("%s expects a string argument", label)
		}
		opts, err := jsonParseOptionsFrom(args[1], label)
		return text.Value, opts, err
	}
	if len(args) != 1 {
		return "", jsonParseOptions{}, fmt.Errorf("%s expects text and an optional options dict", label)
	}
	text, err := singleString(args, label)
	return text, jsonParseOptions{}, err
}

func jsonParseOptionsFrom(value runtime.Value, label string, extra ...string) (jsonParseOptions, error) {
	var opts jsonParseOptions
	dict, ok := value.(runtime.Dict)
	if !ok {
		return opts, fmt.Errorf("%s options must be a dict", label)
	}
	if err := rejectUnknownOptions(dict, label, append([]string{"allowDuplicateKeys", "maxValues"}, extra...)...); err != nil {
		return opts, err
	}
	var err error
	if opts.allowDuplicateKeys, err = boolOption(dict, label, "allowDuplicateKeys"); err != nil {
		return opts, err
	}
	if opts.allowMissingFields, err = boolOption(dict, label, "allowMissingFields"); err != nil {
		return opts, err
	}
	if opts.maxValues, err = positiveIntOption(dict, label, "maxValues", 0); err != nil {
		return opts, err
	}
	return opts, nil
}

func boolOption(dict runtime.Dict, label, key string) (bool, error) {
	value, found := dictLookup(dict, key)
	if !found {
		return false, nil
	}
	flag, ok := value.(runtime.Bool)
	if !ok {
		return false, fmt.Errorf("%s options.%s must be bool", label, key)
	}
	return flag.Value, nil
}

func rejectUnknownOptions(dict runtime.Dict, label string, known ...string) error {
	var err error
	dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		if key, ok := entry.Key.(runtime.String); ok && slices.Contains(known, key.Value) {
			return true
		}
		err = fmt.Errorf("%s options: unknown key %q", label, entry.Key.Inspect())
		return false
	})
	return err
}

func positiveIntOption(dict runtime.Dict, label, key string, fallback int64) (int64, error) {
	value, found := dictLookup(dict, key)
	if !found {
		return fallback, nil
	}
	n, ok := AsInt64(value)
	if !ok || n <= 0 {
		return 0, fmt.Errorf("%s options.%s must be a positive int", label, key)
	}
	return n, nil
}
