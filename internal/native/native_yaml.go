package native

import (
	"fmt"
	"geblang/internal/runtime"
	"strings"

	yamllib "gopkg.in/yaml.v3"
)

func registerYAML(r *Registry) {
	r.Register("yaml", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "yaml.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseYAMLText(text)
		if parseErr != nil {
			return nil, ParseFailure(parseErr)
		}
		return value, nil
	})
	r.Register("yaml", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "yaml.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseYAMLText(text)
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
		text, err := singleString(args, "yaml.validate")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseYAMLText(text)
		return runtime.Bool{Value: parseErr == nil}, nil
	})
	r.Register("yaml", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "yaml.validateDetailed")
		if err != nil {
			return nil, err
		}
		_, parseErr := ParseYAMLText(text)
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
		for _, item := range v.Elements {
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

func yamlParseAsCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	text, class, err := parseAsArgs(args, "yaml.parseAs")
	if err != nil {
		return nil, err
	}
	value, parseErr := ParseYAMLText(text)
	if parseErr != nil {
		return nil, ParseFailure(parseErr)
	}
	return deserializeIntoClassCtx(ctx, class, value)
}
