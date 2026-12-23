package native

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// EnumFromData maps a serialized value to its variant: the backing value of a backed enum (an int-backed enum also takes the number as text), or the case name of an unbacked one.
func EnumFromData(enum *runtime.EnumDef, value runtime.Value) (runtime.Value, error) {
	switch v := value.(type) {
	case runtime.Null:
		return value, nil
	case runtime.EnumVariant:
		if v.Enum != nil && v.Enum.Name == enum.Name && v.Enum.Module == enum.Module {
			return value, nil
		}
		return nil, fmt.Errorf("expected %s, got %s", enum.Name, v.Inspect())
	}
	lookup := "fromName"
	switch enum.BackingType {
	case "int":
		lookup = "tryFrom"
		n, ok := rowInt(value)
		if !ok {
			return nil, fmt.Errorf("%s expects an int backing value, got %s", enum.Name, enumDataText(value))
		}
		value = n
	case "string":
		lookup = "tryFrom"
	}
	if _, isString := value.(runtime.String); !isString && enum.BackingType != "int" {
		return nil, fmt.Errorf("%s expects a %s, got %s", enum.Name, enumDataKind(enum), enumDataText(value))
	}
	found, _, err := runtime.EnumStaticMethod(enum, lookup, []runtime.Value{value})
	if err != nil {
		return nil, err
	}
	if _, isNull := found.(runtime.Null); isNull {
		return nil, fmt.Errorf("%s has no case for %s", enum.Name, enumDataText(value))
	}
	return found, nil
}

func enumDataText(value runtime.Value) string {
	if text, ok := value.(runtime.String); ok {
		return strconv.Quote(text.Value)
	}
	return value.Inspect()
}

func enumDataKind(enum *runtime.EnumDef) string {
	if enum.BackingType == "" {
		return "case name string"
	}
	return enum.BackingType + " backing value"
}

// builtinTypeNames are lowercase engine type names; a single field of one
// of these never recurses, so the deserializer skips a class lookup. User
// classes are case-sensitive, so a class named `Set` is unaffected.
var builtinTypeNames = map[string]bool{
	"string": true, "int": true, "smallint": true, "float": true,
	"decimal": true, "bool": true, "bytes": true, "any": true,
	"void": true, "null": true, "never": true, "callable": true,
	"function": true, "set": true, "list": true, "dict": true, "range": true,
}

func stripOptionalType(t string) string {
	t = strings.TrimSpace(t)
	t = strings.TrimPrefix(t, "?")
	return strings.TrimSpace(t)
}

// SimpleTypeName drops a module qualifier (`addr.Address` -> `Address`);
// the class registries on both backends key by the simple name.
func SimpleTypeName(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i+1:]
	}
	return name
}

// genericArgs returns the top-level type arguments of `name<...>`.
func genericArgs(t, name string) ([]string, bool) {
	prefix := name + "<"
	if !strings.HasPrefix(t, prefix) || !strings.HasSuffix(t, ">") {
		return nil, false
	}
	return splitTopLevelCommas(t[len(prefix) : len(t)-1]), true
}

// SplitGenericTypeName splits `Name<A, B>` into its name and trimmed type arguments; a non-generic name has none.
func SplitGenericTypeName(t string) (string, []string) {
	open := strings.IndexByte(t, '<')
	if open <= 0 {
		return t, nil
	}
	args, ok := genericArgs(t, t[:open])
	if !ok {
		return t, nil
	}
	for i := range args {
		args[i] = strings.TrimSpace(args[i])
	}
	return t[:open], args
}

var typeNamePattern = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*`)
})

// QualifyTypeNames rewrites every non-builtin type name in typ through qualify, which spells it as a binding made in the declaring module would.
func QualifyTypeNames(typ string, qualify func(string) string) string {
	return typeNamePattern().ReplaceAllStringFunc(typ, func(name string) string {
		if builtinTypeNames[name] {
			return name
		}
		return qualify(name)
	})
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i, r := range s {
		switch r {
		case '<', '[':
			depth++
		case '>', ']':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// BindFieldTypes substitutes a bound generic class's type arguments into its declared field types so T-typed fields hydrate as the concrete class.
func BindFieldTypes(fields []ClassFieldInfo, bindings map[string]string, parse func(string) *ast.TypeRef) []ClassFieldInfo {
	if len(bindings) == 0 {
		return fields
	}
	out := make([]ClassFieldInfo, len(fields))
	for i, f := range fields {
		out[i] = f
		if f.Type == "" {
			continue
		}
		ref := parse(f.Type)
		if ref == nil {
			continue
		}
		if bound, changed := runtime.SubstituteTypeBindings(ref, bindings, parse); changed {
			out[i].Type = bound.String()
		}
	}
	return out
}

// HydrateNestedClassFields rebuilds each entry by its field's declared type, to any depth: dicts at class positions become instances, enum data becomes variants and lists at set positions become sets.
func HydrateNestedClassFields(
	className string,
	fields []ClassFieldInfo,
	value runtime.Dict,
	resolve TypeResolver,
	deserialize ClassDeserializerFunc,
	budget *runtime.ExponentBudget,
) (runtime.Dict, error) {
	var out runtime.Dict
	copied := false
	for _, f := range fields {
		if !typeNeedsHydration(f.Type) {
			continue
		}
		key := DictKey(runtime.String{Value: f.Name})
		entry, ok := value.GetEntry(key)
		if !ok {
			continue
		}
		h := typedHydrator{className: className, field: f.Name, declaring: f.Declaring, resolve: resolve, deserialize: deserialize, budget: budget}
		converted, err := h.value(f.Type, entry.Value)
		if err != nil {
			return runtime.Dict{}, err
		}
		if !copied {
			out = runtime.NewDictHint(value.Len())
			for _, k := range value.OrderedKeys() {
				e, _ := value.GetEntry(k)
				out.PutEntry(k, e)
			}
			copied = true
		}
		out.PutEntry(key, runtime.DictEntry{Key: entry.Key, Value: converted})
	}
	if !copied {
		return value, nil
	}
	return out, nil
}

// typeNeedsHydration reports whether a declared type names a class, enum, type parameter or set anywhere; other values only need number conversion.
func typeNeedsHydration(t string) bool {
	if t == "" {
		return false
	}
	if strings.Contains(t, "set<") {
		return true
	}
	for _, name := range strings.FieldsFunc(t, func(r rune) bool {
		return strings.ContainsRune("<>[]?|, ", r)
	}) {
		if !builtinTypeNames[SimpleTypeName(name)] {
			return true
		}
	}
	return false
}

type resolvedTypeName struct {
	class runtime.Value
	enum  *runtime.EnumDef
}

type typedHydrator struct {
	className   string
	field       string
	declaring   runtime.Value
	resolve     TypeResolver
	deserialize ClassDeserializerFunc
	budget      *runtime.ExponentBudget
	cache       map[string]resolvedTypeName
}

func (h *typedHydrator) lookup(name string) resolvedTypeName {
	if found, ok := h.cache[name]; ok {
		return found
	}
	var found resolvedTypeName
	if h.resolve != nil {
		found.class, found.enum = h.resolve(h.declaring, name)
	}
	if h.cache == nil {
		h.cache = map[string]resolvedTypeName{}
	}
	h.cache[name] = found
	return found
}

func (h *typedHydrator) value(declared string, val runtime.Value) (runtime.Value, error) {
	t := strings.TrimSpace(declared)
	if strings.HasPrefix(t, "?") {
		if _, isNull := val.(runtime.Null); isNull {
			return val, nil
		}
		t = stripOptionalType(t)
	}
	if strings.Contains(t, "|") {
		return val, nil
	}
	if element, ok := strings.CutSuffix(t, "[]"); ok {
		return h.list(element, val)
	}
	name, args := SplitGenericTypeName(t)
	switch {
	case len(args) == 0:
		return h.named(t, val)
	case name == "list" && len(args) == 1:
		return h.list(args[0], val)
	case name == "set" && len(args) == 1:
		return h.set(args[0], val)
	case name == "dict" && len(args) == 2:
		return h.dict(args[1], val)
	case builtinTypeNames[name]:
		return val, nil
	}
	if dict, isDict := val.(runtime.Dict); isDict {
		if found := h.lookup(t); found.class != nil {
			return h.deserialize(found.class, dict, h.budget)
		}
	}
	return val, nil
}

func (h *typedHydrator) named(name string, val runtime.Value) (runtime.Value, error) {
	if builtinTypeNames[name] {
		return ConvertParsedNumbers(val, name, h.budget)
	}
	found := h.lookup(name)
	switch {
	case found.enum != nil:
		converted, err := EnumFromData(found.enum, val)
		if err != nil {
			return nil, fmt.Errorf("deserialize %s: field %q: %s", h.className, h.field, err.Error())
		}
		return converted, nil
	case found.class != nil:
		if dict, isDict := val.(runtime.Dict); isDict {
			return h.deserialize(found.class, dict, h.budget)
		}
	}
	return ConvertParsedNumbers(val, name, h.budget)
}

func (h *typedHydrator) list(element string, val runtime.Value) (runtime.Value, error) {
	lst, ok := val.(*runtime.List)
	if !ok {
		return val, nil
	}
	elems := make([]runtime.Value, len(lst.Elements))
	for i, el := range lst.Elements {
		converted, err := h.value(element, el)
		if err != nil {
			return nil, err
		}
		elems[i] = converted
	}
	return &runtime.List{Elements: elems, ElementTypes: lst.ElementTypes}, nil
}

func (h *typedHydrator) set(element string, val runtime.Value) (runtime.Value, error) {
	var items []runtime.Value
	switch v := val.(type) {
	case *runtime.List:
		items = v.Elements
	case runtime.Set:
		for _, key := range sortedSetKeys(v) {
			items = append(items, v.Entry(key).Value)
		}
	default:
		return val, nil
	}
	elements := make(map[string]runtime.SetEntry, len(items))
	for _, item := range items {
		converted, err := h.value(element, item)
		if err != nil {
			return nil, err
		}
		key, err := DictKeyChecked(converted)
		if err != nil {
			return nil, err
		}
		elements[key] = runtime.SetEntry{Value: converted}
	}
	return runtime.NewSet(elements), nil
}

func (h *typedHydrator) dict(valueType string, val runtime.Value) (runtime.Value, error) {
	dv, ok := val.(runtime.Dict)
	if !ok {
		return val, nil
	}
	out := runtime.NewDictHint(dv.Len())
	for _, k := range dv.OrderedKeys() {
		e, _ := dv.GetEntry(k)
		converted, err := h.value(valueType, e.Value)
		if err != nil {
			return nil, err
		}
		out.PutEntry(k, runtime.DictEntry{Key: e.Key, Value: converted})
	}
	return out, nil
}

// DeserializeVariadicArgs spreads a variadic constructor parameter's list value into positional arguments.
func DeserializeVariadicArgs(className, paramName, elementType string, value runtime.Value, budget *runtime.ExponentBudget) ([]runtime.Value, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("deserialize %s: variadic field %q expects a list, got %s", className, paramName, value.TypeName())
	}
	out := make([]runtime.Value, len(list.Elements))
	for i, element := range list.Elements {
		converted, err := ConvertParsedNumbers(element, elementType, budget)
		if err != nil {
			return nil, err
		}
		out[i] = converted
	}
	return out, nil
}
