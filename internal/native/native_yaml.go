package native

import (
	"fmt"
	"geblang/internal/runtime"
	"strings"

	yamllib "gopkg.in/yaml.v3"
)

func registerYAML(r *Registry) {
	r.Register("yaml", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, allowDup, err := yamlTextArgs(args, "yaml.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseYAMLTextOpts(text, allowDup)
		if parseErr != nil {
			return nil, ParseFailure(parseErr)
		}
		return value, nil
	})
	r.Register("yaml", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, allowDup, err := yamlTextArgs(args, "yaml.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseYAMLTextOpts(text, allowDup)
		if parseErr != nil {
			return ParseResult(false, runtime.Null{}, parseErr), nil
		}
		return ParseResult(true, value, nil), nil
	})
	r.Register("yaml", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		return yamlStringifyCtx(ConversionContext{}, args)
	})
	r.Register("yaml", "parseAs", func(args []runtime.Value) (runtime.Value, error) {
		return yamlParseAsCtx(ConversionContext{}, args)
	})
	r.Register("yaml", "validate", func(args []runtime.Value) (runtime.Value, error) {
		text, allowDup, err := yamlTextArgs(args, "yaml.validate")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseYAMLTextOpts(text, allowDup)
		return runtime.Bool{Value: parseErr == nil}, nil
	})
	r.Register("yaml", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, allowDup, err := yamlTextArgs(args, "yaml.validateDetailed")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseYAMLTextOpts(text, allowDup)
		if parseErr != nil {
			return ValidationResult(false, parseErr), nil
		}
		return ValidationResult(true, nil), nil
	})
}

func yamlStringifyCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("yaml.stringify expects a value and an optional options dict")
	}
	if len(args) == 2 {
		var err error
		if ctx.SortKeys, err = stringifySortKeys(args[1], "yaml.stringify"); err != nil {
			return nil, err
		}
	}
	node, err := yamlNodeFor(ctx, args[0])
	if err != nil {
		return nil, err
	}
	data, err := yamllib.Marshal(node)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: strings.TrimSuffix(string(data), "\n")}, nil
}

// yamlNodeFor builds an ordered node tree so mappings keep the dict's key order.
func yamlNodeFor(ctx ConversionContext, value runtime.Value) (*yamllib.Node, error) {
	outer := ctx
	ctx, err := GuardNesting(ctx, value, "yaml")
	if err != nil {
		return nil, err
	}
	switch v := value.(type) {
	case *runtime.List:
		node := &yamllib.Node{Kind: yamllib.SequenceNode}
		for _, item := range v.Items() {
			child, err := yamlNodeFor(ctx, item)
			if err != nil {
				return nil, err
			}
			node.Content = append(node.Content, child)
		}
		return node, nil
	case runtime.Dict:
		node := &yamllib.Node{Kind: yamllib.MappingNode}
		keys, values, err := orderedStringEntries(ctx, v, "yaml.stringify")
		if err != nil {
			return nil, err
		}
		for i, key := range keys {
			child, err := yamlNodeFor(ctx, values[i])
			if err != nil {
				return nil, err
			}
			keyNode := &yamllib.Node{}
			if err := keyNode.Encode(key); err != nil {
				return nil, err
			}
			if key == "<<" {
				// Quoted so the key reads back as itself, not as a merge.
				keyNode.Tag, keyNode.Style = "!!str", yamllib.DoubleQuotedStyle
			}
			node.Content = append(node.Content, keyNode, child)
		}
		return node, nil
	case *runtime.Instance:
		serialized, called, err := invokeInstanceSerialize(ctx, v)
		if err != nil {
			return nil, err
		}
		if called {
			return yamlNodeFor(ctx, serialized)
		}
		return yamlNodeFor(ctx, publicFieldsDict(v))
	case runtime.Set:
		return yamlNodeFor(ctx, setAsList(v))
	}
	scalar, err := ValueToYAMLCtx(outer, value)
	if err != nil {
		return nil, err
	}
	node := &yamllib.Node{}
	if err := node.Encode(scalar); err != nil {
		return nil, err
	}
	return node, nil
}

// yamlDateLayouts are the forms a YAML timestamp takes besides RFC 3339.
var yamlDateLayouts = []string{"2006-1-2T15:4:5.999999999Z07:00", "2006-1-2t15:4:5.999999999Z07:00", "2006-1-2 15:4:5.999999999", "2006-1-2"}

func yamlParseAsCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	allowDup := false
	if len(args) == 3 {
		var err error
		if allowDup, err = YAMLParseOptions(args[2], "yaml.parseAs"); err != nil {
			return nil, err
		}
		args = args[:2]
	}
	text, class, err := parseAsArgs(args, "yaml.parseAs")
	if err != nil {
		return nil, err
	}
	value, parseErr := ParseYAMLTextOpts(text, allowDup)
	if parseErr != nil {
		return nil, ParseFailure(parseErr)
	}
	// A document without aliases converts each text at most twice.
	ctx.exponents = &runtime.ExponentBudget{TextLimit: YAMLAliasTextLimit + 4*len(text), DateLayouts: yamlDateLayouts}
	return deserializeIntoClassCtx(ctx, class, value)
}

func yamlTextArgs(args []runtime.Value, label string) (string, bool, error) {
	if len(args) == 2 {
		text, ok := args[0].(runtime.String)
		if !ok {
			return "", false, fmt.Errorf("%s expects a string argument", label)
		}
		allowDup, err := YAMLParseOptions(args[1], label)
		return text.Value, allowDup, err
	}
	if len(args) != 1 {
		return "", false, fmt.Errorf("%s expects text and an optional options dict", label)
	}
	text, err := singleString(args, label)
	return text, false, err
}

// YAMLParseOptions reads a YAML parse options dict and returns its allowDuplicateKeys flag.
func YAMLParseOptions(value runtime.Value, label string) (bool, error) {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return false, fmt.Errorf("%s options must be a dict", label)
	}
	if err := rejectUnknownOptions(dict, label, "allowDuplicateKeys"); err != nil {
		return false, err
	}
	return boolOption(dict, label, "allowDuplicateKeys")
}
