package native

import (
	"fmt"
	"geblang/internal/runtime"
)

func registerXML(r *Registry) {
	r.Register("xml", "validate", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "xml.validate")
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: ValidateXML(text)}, nil
	})
	r.Register("xml", "parse", func(args []runtime.Value) (runtime.Value, error) {
		text, maxNodes, err := xmlTextArgs(args, "xml.parse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseXMLLimit(text, maxNodes)
		if parseErr != nil {
			return nil, ParseFailure(parseErr)
		}
		return value, nil
	})
	r.Register("xml", "tryParse", func(args []runtime.Value) (runtime.Value, error) {
		text, maxNodes, err := xmlTextArgs(args, "xml.tryParse")
		if err != nil {
			return nil, err
		}
		value, parseErr := ParseXMLLimit(text, maxNodes)
		if parseErr != nil {
			return ParseResult(false, runtime.Null{}, parseErr), nil
		}
		return ParseResult(true, value, nil), nil
	})
	r.Register("xml", "parseAs", func(args []runtime.Value) (runtime.Value, error) {
		return xmlParseAsCtx(ConversionContext{}, args)
	})
	r.Register("xml", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("xml.stringify expects exactly one argument")
		}
		text, err := StringifyXML(args[0])
		if err != nil {
			return nil, err
		}
		return runtime.String{Value: text}, nil
	})
	r.Register("xml", "validateDetailed", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "xml.validateDetailed")
		if err != nil {
			return nil, err
		}
		parseErr := ValidateXMLDetailed(text)
		if parseErr != nil {
			return ValidationResult(false, parseErr), nil
		}
		return ValidationResult(true, nil), nil
	})
}

func xmlParseAsCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	text, class, err := parseAsArgs(args, "xml.parseAs")
	if err != nil {
		return nil, err
	}
	value, parseErr := ParseXML(text)
	if parseErr != nil {
		return nil, ParseFailure(parseErr)
	}
	element, ok := value.(runtime.Dict)
	if !ok || ctx.ClassFields == nil {
		return deserializeIntoClassCtx(ctx, class, value)
	}
	ctx.exponents = &runtime.ExponentBudget{}
	fields, err := xmlElementFields(ctx, class, element, 0)
	if err != nil {
		return nil, err
	}
	return deserializeIntoClassCtx(ctx, class, fields)
}

func xmlStringifyCtx(ctx ConversionContext, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("xml.stringify expects exactly one argument")
	}
	value := args[0]
	if instance, ok := value.(*runtime.Instance); ok && instance != nil && instance.Class != nil {
		element, err := xmlInstanceElement(ctx, instance, SimpleTypeName(instance.Class.Name), 0)
		if err != nil {
			return nil, err
		}
		value = element
	}
	text, err := StringifyXML(value)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: text}, nil
}

func xmlTextArgs(args []runtime.Value, label string) (string, int64, error) {
	if len(args) != 2 {
		text, err := singleString(args, label)
		return text, DefaultXMLMaxNodes, err
	}
	text, ok := args[0].(runtime.String)
	if !ok {
		return "", 0, fmt.Errorf("%s expects a string argument", label)
	}
	dict, ok := args[1].(runtime.Dict)
	if !ok {
		return "", 0, fmt.Errorf("%s options must be a dict", label)
	}
	if err := rejectUnknownOptions(dict, label, "maxNodes"); err != nil {
		return "", 0, err
	}
	maxNodes, err := positiveIntOption(dict, label, "maxNodes", DefaultXMLMaxNodes)
	return text.Value, maxNodes, err
}
