package native

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"geblang/internal/runtime"
)

const maxXMLClassDepth = 64

func xmlElementParts(element runtime.Dict) (attrs runtime.Dict, children []runtime.Dict, text string) {
	if entry, ok := element.GetEntry(dictKey("attributes")); ok {
		attrs, _ = entry.Value.(runtime.Dict)
	}
	if entry, ok := element.GetEntry(dictKey("children")); ok {
		if list, isList := entry.Value.(*runtime.List); isList {
			for _, child := range list.Elements {
				if dict, isDict := child.(runtime.Dict); isDict {
					children = append(children, dict)
				}
			}
		}
	}
	if entry, ok := element.GetEntry(dictKey("text")); ok {
		if s, isString := entry.Value.(runtime.String); isString {
			text = s.Value
		}
	}
	return attrs, children, text
}

func xmlElementName(element runtime.Dict) string {
	if entry, ok := element.GetEntry(dictKey("name")); ok {
		if s, isString := entry.Value.(runtime.String); isString {
			return s.Value
		}
	}
	return ""
}

// xmlElementFields maps an element onto class's fields: same-named child elements win over attributes, and text converts to each field's declared type.
func xmlElementFields(ctx ConversionContext, class runtime.Value, element runtime.Dict, depth int) (runtime.Dict, error) {
	if depth > maxXMLClassDepth {
		return runtime.Dict{}, fmt.Errorf("xml.parseAs: nesting exceeds %d levels", maxXMLClassDepth)
	}
	fields, err := ctx.ClassFields(class)
	if err != nil {
		return runtime.Dict{}, err
	}
	// The backends list fields in different orders; name order keeps errors and output identical.
	fields = append([]ClassFieldInfo(nil), fields...)
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Name < fields[j].Name })
	attrs, children, _ := xmlElementParts(element)
	byName := map[string][]runtime.Dict{}
	for _, child := range children {
		name := xmlElementName(child)
		byName[name] = append(byName[name], child)
	}
	out := runtime.NewDictHint(len(fields))
	for _, field := range fields {
		matches := byName[field.Name]
		var value runtime.Value
		var err error
		switch {
		case len(matches) > 0:
			value, err = xmlFieldFromElements(ctx, field, matches, depth)
		case attrs.Len() > 0:
			entry, ok := attrs.GetEntry(dictKey(field.Name))
			if !ok {
				continue
			}
			text, _ := entry.Value.(runtime.String)
			if members := unionMembers(field.Type); len(members) > 1 {
				value, _, err = xmlUnionOf(ctx, members, field.Declaring).text(ctx, text.Value, field.Name)
			} else {
				value, err = xmlScalar(ctx, text.Value, field.Type, field.Name)
			}
		default:
			continue
		}
		if err != nil {
			return runtime.Dict{}, err
		}
		key := runtime.String{Value: field.Name}
		out.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: value})
	}
	return out, nil
}

func xmlFieldFromElements(ctx ConversionContext, field ClassFieldInfo, elements []runtime.Dict, depth int) (runtime.Value, error) {
	return xmlTypedValue(ctx, field.Type, field.Declaring, elements, field.Name, depth)
}

// xmlClassAt resolves the class a declared type names in the declaring class's module; a generic class comes back bound to its type arguments.
func xmlClassAt(ctx ConversionContext, base string, declaring runtime.Value) runtime.Value {
	name, _ := SplitGenericTypeName(base)
	if ctx.ResolveType == nil || name == "" || builtinTypeNames[name] || strings.ContainsAny(name, "|[") {
		return nil
	}
	class, _ := ctx.ResolveType(declaring, base)
	return class
}

// xmlTypedValue reads the elements xml.stringify wrote for one value of the declared type, resolving class names in the declaring class's module.
func xmlTypedValue(ctx ConversionContext, declared string, declaring runtime.Value, elements []runtime.Dict, field string, depth int) (runtime.Value, error) {
	if depth > maxXMLClassDepth {
		return nil, fmt.Errorf("xml.parseAs: nesting exceeds %d levels", maxXMLClassDepth)
	}
	nullable := strings.HasPrefix(strings.TrimSpace(declared), "?")
	base := stripOptionalType(declared)
	if inner, ok := xmlListElementType(base); ok {
		return xmlTypedList(ctx, inner, declaring, elements, field, depth)
	}
	if strings.ContainsAny(base, "|(") {
		if members := unionMembers(declared); len(members) > 1 {
			return xmlUnionOf(ctx, members, declaring).value(ctx, declaring, elements, field, depth)
		}
	}
	untyped := base == "" || base == "any"
	if untyped && len(elements) > 1 {
		return xmlTypedList(ctx, base, declaring, elements, field, depth)
	}
	element := elements[len(elements)-1]
	_, children, text := xmlElementParts(element)
	if base == "dict" || (untyped && len(children) > 0) {
		return xmlTypedDict(ctx, "any", declaring, children, field, depth+1)
	}
	if args, ok := genericArgs(base, "dict"); ok && len(args) == 2 {
		return xmlTypedDict(ctx, strings.TrimSpace(args[1]), declaring, children, field, depth+1)
	}
	if class := xmlClassAt(ctx, base, declaring); class != nil {
		if nullable && len(children) == 0 && text == "" {
			return runtime.Null{}, nil
		}
		return xmlElementFields(ctx, class, element, depth+1)
	}
	return xmlScalar(ctx, text, declared, field)
}

// xmlUnion is the members of a union by the shape of the elements they are written as.
type xmlUnion struct {
	members, lists, dicts, classes, scalars []string
	enums                                   []*runtime.EnumDef
}

func xmlUnionOf(ctx ConversionContext, members []string, declaring runtime.Value) xmlUnion {
	u := xmlUnion{members: members}
	for _, member := range members {
		member = stripOptionalType(member)
		name, _ := SplitGenericTypeName(member)
		_, isList := xmlListElementType(member)
		switch {
		case isList:
			u.lists = append(u.lists, member)
		case member == "list":
			u.lists = append(u.lists, "list<any>")
		case name == "dict" || name == "any":
			u.dicts = append(u.dicts, member)
		case builtinTypeNames[name] || ctx.ResolveType == nil:
			u.scalars = append(u.scalars, member)
		default:
			class, enum := ctx.ResolveType(declaring, member)
			if enum != nil {
				u.enums = append(u.enums, enum)
			} else if class != nil {
				u.classes = append(u.classes, member)
			}
		}
	}
	return u
}

// value reads elements as the kind of member that their shape allows: a list, a class or dict, or text.
func (u xmlUnion) value(ctx ConversionContext, declaring runtime.Value, elements []runtime.Dict, field string, depth int) (runtime.Value, error) {
	as := func(member string) (runtime.Value, error) {
		return xmlTypedValue(ctx, member, declaring, elements, field, depth+1)
	}
	several := func(members ...string) error {
		return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("xml.parseAs: field %s could be %s", field, strings.Join(members, " or "))}
	}
	attrs, children, text := xmlElementParts(elements[len(elements)-1])
	if len(elements) > 1 && len(u.lists) > 0 {
		if len(u.lists) > 1 {
			return nil, several(u.lists...)
		}
		return as(u.lists[0])
	}
	if len(children) > 0 || attrs.Len() > 0 && text == "" {
		switch {
		case len(u.dicts) > 0 && (len(children) > 0 || len(u.classes) != 1):
			return as(u.dicts[0])
		case len(u.classes) == 1:
			for _, list := range u.lists {
				if item, _ := xmlListElementType(list); stripOptionalType(item) != u.classes[0] && xmlClassAt(ctx, stripOptionalType(item), declaring) != nil {
					return nil, several(u.classes[0], list)
				}
			}
			return as(u.classes[0])
		case len(u.classes) > 1:
			return as("any")
		case len(u.lists) == 1:
			return as(u.lists[0])
		}
	}
	value, found, err := u.text(ctx, text, field)
	if err == nil && !found && len(u.lists) == 1 {
		return as(u.lists[0])
	}
	return value, err
}

// text converts text to a scalar member, or reports false and returns it unchanged.
func (u xmlUnion) text(ctx ConversionContext, text, field string) (runtime.Value, bool, error) {
	if text == "" && u.members[0][0] == '?' {
		return runtime.Null{}, true, nil
	}
	unchanged := runtime.String{Value: text}
	if slices.Contains(u.scalars, "string") {
		return unchanged, true, nil
	}
	if text == "" && slices.ContainsFunc(u.members, func(member string) bool { return member[0] == '?' || member == "null" }) {
		return runtime.Null{}, true, nil
	}
	for _, scalar := range []string{"int", "decimal", "float", "bool"} {
		if slices.Contains(u.scalars, scalar) {
			if value, err := xmlScalar(ctx, text, scalar, field); err == nil || errors.Is(err, runtime.ErrExponentBudget) {
				return value, true, err
			}
		}
	}
	isCase := slices.ContainsFunc(u.enums, func(enum *runtime.EnumDef) bool {
		_, err := EnumFromData(enum, unchanged)
		return err == nil
	})
	return unchanged, isCase, nil
}

func xmlTypedList(ctx ConversionContext, element string, declaring runtime.Value, elements []runtime.Dict, field string, depth int) (runtime.Value, error) {
	items := make([]runtime.Value, 0, len(elements))
	for _, e := range elements {
		item, err := xmlTypedValue(ctx, element, declaring, []runtime.Dict{e}, field, depth)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return &runtime.List{Elements: items}, nil
}

// xmlTypedDict keys entries by child element name in document order; a repeated name is one list-valued entry.
func xmlTypedDict(ctx ConversionContext, valueType string, declaring runtime.Value, children []runtime.Dict, field string, depth int) (runtime.Value, error) {
	var order []string
	groups := map[string][]runtime.Dict{}
	for _, child := range children {
		name := xmlElementName(child)
		if _, seen := groups[name]; !seen {
			order = append(order, name)
		}
		groups[name] = append(groups[name], child)
	}
	out := runtime.NewDictHint(len(order))
	for _, name := range order {
		value, err := xmlTypedValue(ctx, valueType, declaring, groups[name], field, depth)
		if err != nil {
			return nil, err
		}
		key := runtime.String{Value: name}
		out.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: value})
	}
	return out, nil
}

func xmlListElementType(declared string) (string, bool) {
	if inner, ok := strings.CutSuffix(declared, "[]"); ok {
		return inner, true
	}
	for _, prefix := range []string{"list<", "set<"} {
		if strings.HasPrefix(declared, prefix) && strings.HasSuffix(declared, ">") {
			return declared[len(prefix) : len(declared)-1], true
		}
	}
	return "", false
}

func xmlScalar(ctx ConversionContext, text string, declared string, field string) (runtime.Value, error) {
	t := strings.TrimSpace(declared)
	nullable := strings.HasPrefix(t, "?")
	base := strings.TrimSpace(strings.TrimPrefix(t, "?"))
	if nullable && text == "" && base != "string" {
		return runtime.Null{}, nil
	}
	invalid := func() error {
		return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("xml.parseAs: field %s expects %s, got %q", field, base, text)}
	}
	switch base {
	case "int":
		if v, err := strconv.ParseInt(text, 10, 64); err == nil {
			return runtime.SmallInt{Value: v}, nil
		}
		v, err := runtime.ParseIntText(text)
		if err != nil {
			return nil, invalid()
		}
		return v, nil
	case "decimal":
		parse := runtime.ParseDecimalText
		if ctx.exponents != nil {
			parse = ctx.exponents.ParseDecimal
		}
		v, err := parse(text)
		if errors.Is(err, runtime.ErrExponentBudget) {
			return nil, err
		}
		if err != nil {
			return nil, invalid()
		}
		return v, nil
	case "float":
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, invalid()
		}
		return runtime.Float{Value: v}, nil
	case "bool":
		switch strings.ToLower(text) {
		case "true", "1":
			return runtime.Bool{Value: true}, nil
		case "false", "0":
			return runtime.Bool{Value: false}, nil
		}
		return nil, invalid()
	}
	return runtime.String{Value: text}, nil
}

func xmlElementDict(name string, text string, children []runtime.Value) runtime.Dict {
	return runtime.DictFromEntries(map[string]runtime.DictEntry{
		dictKey("name"):       {Key: runtime.String{Value: "name"}, Value: runtime.String{Value: name}},
		dictKey("attributes"): {Key: runtime.String{Value: "attributes"}, Value: runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)},
		dictKey("children"):   {Key: runtime.String{Value: "children"}, Value: &runtime.List{Elements: children}},
		dictKey("text"):       {Key: runtime.String{Value: "text"}, Value: runtime.String{Value: text}},
	}, nil)
}

func xmlInstanceElement(ctx ConversionContext, instance *runtime.Instance, name string, depth int) (runtime.Dict, error) {
	if depth > maxXMLClassDepth {
		return runtime.Dict{}, fmt.Errorf("xml.stringify: nesting exceeds %d levels", maxXMLClassDepth)
	}
	if value, called, err := invokeInstanceSerialize(ctx, instance); err != nil {
		return runtime.Dict{}, err
	} else if called {
		return xmlValueElement(ctx, name, value, depth)
	}
	fields := instance.SnapshotFields()
	names := make([]string, 0, len(fields))
	for fieldName := range fields {
		if !strings.HasPrefix(fieldName, "_") {
			names = append(names, fieldName)
		}
	}
	sort.Strings(names)
	var children []runtime.Value
	for _, fieldName := range names {
		elements, err := xmlFieldElements(ctx, fieldName, fields[fieldName], depth)
		if err != nil {
			return runtime.Dict{}, err
		}
		children = append(children, elements...)
	}
	return xmlElementDict(name, "", children), nil
}

func xmlFieldElements(ctx ConversionContext, name string, value runtime.Value, depth int) ([]runtime.Value, error) {
	var items []runtime.Value
	switch v := value.(type) {
	case runtime.Null:
		return nil, nil
	case *runtime.List:
		items = v.Elements
	case runtime.Set:
		items = setAsList(v).Elements
	default:
		element, err := xmlValueElement(ctx, name, value, depth)
		if err != nil {
			return nil, err
		}
		return []runtime.Value{element}, nil
	}
	out := make([]runtime.Value, 0, len(items))
	for _, item := range items {
		element, err := xmlValueElement(ctx, name, item, depth)
		if err != nil {
			return nil, err
		}
		out = append(out, element)
	}
	return out, nil
}

func xmlValueElement(ctx ConversionContext, name string, value runtime.Value, depth int) (runtime.Dict, error) {
	switch v := value.(type) {
	case *runtime.Instance:
		return xmlInstanceElement(ctx, v, name, depth+1)
	case runtime.Dict:
		var children []runtime.Value
		for _, entry := range v.ForEachEntry {
			keyName, ok := entry.Key.(runtime.String)
			if !ok {
				return runtime.Dict{}, fmt.Errorf("xml.stringify: dict keys must be strings")
			}
			elements, err := xmlFieldElements(ctx, keyName.Value, entry.Value, depth+1)
			if err != nil {
				return runtime.Dict{}, err
			}
			children = append(children, elements...)
		}
		return xmlElementDict(name, "", children), nil
	case runtime.String:
		return xmlElementDict(name, v.Value, nil), nil
	case runtime.Bool, runtime.SmallInt, runtime.Int, runtime.Decimal, runtime.Float:
		return xmlElementDict(name, value.Inspect(), nil), nil
	case runtime.Null:
		return xmlElementDict(name, "", nil), nil
	case runtime.EnumVariant:
		data, err := EnumVariantData("xml.stringify", v)
		if err != nil {
			return runtime.Dict{}, err
		}
		return xmlValueElement(ctx, name, data, depth)
	}
	return runtime.Dict{}, fmt.Errorf("xml.stringify does not support %s", value.TypeName())
}
