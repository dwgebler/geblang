package native

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"geblang/internal/runtime"
)

const maxXMLDepth = 512

// DefaultXMLMaxNodes bounds the element tree a whole-document parse builds.
const DefaultXMLMaxNodes = 1_000_000

func xmlLimitError(text string, offset int64, message string) *ParseError {
	parseErr := NewParseError(message, text, offset)
	return &parseErr
}

func xmlNodeLimitMessage(maxNodes int64) string {
	return fmt.Sprintf("xml: document has more than %d elements", maxNodes)
}

func ValidateXML(text string) bool {
	return ValidateXMLDetailed(text) == nil
}

func ValidateXMLDetailed(text string) *ParseError {
	decoder := xml.NewDecoder(strings.NewReader(text))
	depth := 0
	roots := 0
	var nodes int64
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			if roots == 1 && depth == 0 {
				return nil
			}
			parseErr := NewParseError("XML document must contain exactly one root element", text, decoder.InputOffset())
			return &parseErr
		}
		if err != nil {
			parseErr := NewParseError(err.Error(), text, decoder.InputOffset())
			if syntaxErr, ok := err.(*xml.SyntaxError); ok && syntaxErr.Line > 0 {
				parseErr.Line = int64(syntaxErr.Line)
			}
			return &parseErr
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots > 1 {
					parseErr := NewParseError("XML document must contain exactly one root element", text, decoder.InputOffset())
					return &parseErr
				}
			}
			depth++
			nodes++
			if depth > maxXMLDepth {
				return xmlLimitError(text, decoder.InputOffset(), "xml: maximum nesting depth exceeded")
			}
			if nodes > DefaultXMLMaxNodes {
				return xmlLimitError(text, decoder.InputOffset(), xmlNodeLimitMessage(DefaultXMLMaxNodes))
			}
		case xml.EndElement:
			depth--
			if depth < 0 {
				parseErr := NewParseError(fmt.Sprintf("unexpected XML end element %s", tok.Name.Local), text, decoder.InputOffset())
				return &parseErr
			}
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(tok)) != "" {
				parseErr := NewParseError("XML document contains non-whitespace text outside the root element", text, decoder.InputOffset())
				return &parseErr
			}
		}
	}
}

// xmlOpenElement is an element whose end tag has not been read yet.
type xmlOpenElement struct {
	name     string
	attrs    map[string]runtime.DictEntry
	children []runtime.Value
	text     []byte
}

type xmlElementField struct {
	key  string
	name runtime.Value
}

func newXMLElementField(name string) xmlElementField {
	return xmlElementField{key: dictKey(name), name: runtime.String{Value: name}}
}

var (
	xmlNameField       = newXMLElementField("name")
	xmlAttributesField = newXMLElementField("attributes")
	xmlChildrenField   = newXMLElementField("children")
	xmlTextField       = newXMLElementField("text")
)

func ParseXML(text string) (runtime.Value, *ParseError) {
	return ParseXMLLimit(text, DefaultXMLMaxNodes)
}

// ParseXMLLimit builds the element tree, refusing more than maxNodes elements.
func ParseXMLLimit(text string, maxNodes int64) (runtime.Value, *ParseError) {
	decoder := xml.NewDecoder(strings.NewReader(text))
	stack := []xmlOpenElement{}
	var root runtime.Value
	roots := 0
	var nodes int64
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			if roots == 0 || len(stack) != 0 {
				parseErr := NewParseError("XML document must contain exactly one root element", text, decoder.InputOffset())
				return nil, &parseErr
			}
			return root, nil
		}
		if err != nil {
			parseErr := NewParseError(err.Error(), text, decoder.InputOffset())
			if syntaxErr, ok := err.(*xml.SyntaxError); ok && syntaxErr.Line > 0 {
				parseErr.Line = int64(syntaxErr.Line)
			}
			return nil, &parseErr
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			if len(stack) >= maxXMLDepth {
				return nil, xmlLimitError(text, decoder.InputOffset(), "xml: maximum nesting depth exceeded")
			}
			nodes++
			if nodes > maxNodes {
				return nil, xmlLimitError(text, decoder.InputOffset(), xmlNodeLimitMessage(maxNodes))
			}
			if len(stack) == 0 {
				if roots > 0 {
					parseErr := NewParseError("XML document must contain exactly one root element", text, decoder.InputOffset())
					return nil, &parseErr
				}
				roots++
			}
			attrs := map[string]runtime.DictEntry{}
			for _, attr := range tok.Attr {
				attrs[dictKey(attr.Name.Local)] = runtime.DictEntry{Key: runtime.String{Value: attr.Name.Local}, Value: runtime.String{Value: attr.Value}}
			}
			stack = append(stack, xmlOpenElement{name: tok.Name.Local, attrs: attrs})
		case xml.EndElement:
			if len(stack) == 0 {
				parseErr := NewParseError(fmt.Sprintf("unexpected XML end element %s", tok.Name.Local), text, decoder.InputOffset())
				return nil, &parseErr
			}
			element := xmlElementValue(stack[len(stack)-1])
			stack[len(stack)-1] = xmlOpenElement{}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				root = element
			} else {
				parent := &stack[len(stack)-1]
				parent.children = append(parent.children, element)
			}
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(tok)) != "" {
					parseErr := NewParseError("XML document contains non-whitespace text outside the root element", text, decoder.InputOffset())
					return nil, &parseErr
				}
				continue
			}
			open := &stack[len(stack)-1]
			open.text = append(open.text, tok...)
		}
	}
}

func StringifyXML(value runtime.Value) (string, error) {
	var out bytes.Buffer
	if err := writeXMLValue(ConversionContext{}, &out, value); err != nil {
		return "", err
	}
	return out.String(), nil
}

func writeXMLValue(ctx ConversionContext, out *bytes.Buffer, value runtime.Value) error {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return fmt.Errorf("xml.stringify expects an element dict")
	}
	ctx, err := descend(ctx, value, "xml")
	if err != nil {
		return err
	}
	name, err := xmlStringField(dict, "name")
	if err != nil {
		return err
	}
	out.WriteByte('<')
	out.WriteString(name)
	if attrsValue, ok := dict.GetEntry(dictKey("attributes")); ok {
		if attrs, ok := attrsValue.Value.(runtime.Dict); ok {
			for _, dk := range attrs.EntryKeys() {
				entry, _ := attrs.GetEntry(dk)
				key, ok := entry.Key.(runtime.String)
				if !ok {
					continue
				}
				value, ok := entry.Value.(runtime.String)
				if !ok {
					continue
				}
				out.WriteByte(' ')
				out.WriteString(key.Value)
				out.WriteString(`="`)
				xml.EscapeText(out, []byte(value.Value))
				out.WriteByte('"')
			}
		}
	}
	out.WriteByte('>')
	if textValue, ok := dict.GetEntry(dictKey("text")); ok {
		if text, ok := textValue.Value.(runtime.String); ok {
			xml.EscapeText(out, []byte(text.Value))
		}
	}
	if childrenValue, ok := dict.GetEntry(dictKey("children")); ok {
		if children, ok := childrenValue.Value.(*runtime.List); ok {
			for _, child := range children.Items() {
				if err := writeXMLValue(ctx, out, child); err != nil {
					return err
				}
			}
		}
	}
	out.WriteString("</")
	out.WriteString(name)
	out.WriteByte('>')
	return nil
}

func xmlStringField(dict runtime.Dict, name string) (string, error) {
	entry, ok := dict.GetEntry(dictKey(name))
	if !ok {
		return "", fmt.Errorf("xml element missing %s", name)
	}
	value, ok := entry.Value.(runtime.String)
	if !ok {
		return "", fmt.Errorf("xml element %s must be string", name)
	}
	return value.Value, nil
}

func xmlElementValue(element xmlOpenElement) runtime.Value {
	children := element.children
	if children == nil {
		children = []runtime.Value{}
	}
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		xmlNameField.key:       {Key: xmlNameField.name, Value: runtime.String{Value: element.name}},
		xmlAttributesField.key: {Key: xmlAttributesField.name, Value: runtime.DictFromEntries(element.attrs, nil)},
		xmlChildrenField.key:   {Key: xmlChildrenField.name, Value: &runtime.List{Elements: children}},
		xmlTextField.key:       {Key: xmlTextField.name, Value: runtime.String{Value: string(bytes.TrimSpace(element.text))}},
	}, nil)
}
