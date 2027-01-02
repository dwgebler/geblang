package native

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"geblang/internal/runtime"
)

type missingField struct {
	class string
	field string
	path  string
}

// missingRequiredFields walks a parseAs result beside its source JSON for non-nullable, default-less fields the JSON omitted.
func missingRequiredFields(result runtime.Value, source runtime.Value, path string, arguments map[*runtime.Instance]map[string]runtime.Value, missing []missingField) []missingField {
	switch r := result.(type) {
	case *runtime.Instance:
		dict, ok := source.(runtime.Dict)
		if !ok || r.Class == nil || runtime.IsBuiltinClass(r.Class) {
			return missing
		}
		given := arguments[r]
		seen := map[string]bool{}
		for c := r.Class; c != nil; c = c.Parent {
			for _, field := range c.Fields {
				if seen[field.Name] {
					continue
				}
				seen[field.Name] = true
				entry, present := LookupDictEntry(dict, runtime.String{Value: field.Name})
				fieldPath := joinFieldPath(path, field.Name)
				if !present {
					if fieldUnset(r, field.Name) && fieldRequired(field, r.BindingsIn(c), r) {
						missing = append(missing, missingField{class: r.Class.Name, field: field.Name, path: fieldPath})
					}
					continue
				}
				if given != nil && given[field.Name] != nil {
					continue
				}
				if value, ok := r.GetField(field.Name); ok {
					missing = missingRequiredFields(value, entry.Value, fieldPath, arguments, missing)
				}
			}
		}
		if given != nil {
			for _, name := range slices.Sorted(maps.Keys(given)) {
				if entry, present := LookupDictEntry(dict, runtime.String{Value: name}); present {
					missing = missingRequiredFields(given[name], entry.Value, joinFieldPath(path, name), arguments, missing)
				}
			}
		}
	case *runtime.List:
		src, ok := source.(*runtime.List)
		if !ok || len(src.Elements) != len(r.Elements) {
			return missing
		}
		for i, element := range r.Elements {
			missing = missingRequiredFields(element, src.Elements[i], path+"["+strconv.Itoa(i)+"]", arguments, missing)
		}
	case runtime.Dict:
		src, ok := source.(runtime.Dict)
		if !ok {
			return missing
		}
		r.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			if srcEntry, found := LookupDictEntry(src, entry.Key); found {
				key, _ := entry.Key.(runtime.String)
				missing = missingRequiredFields(entry.Value, srcEntry.Value, joinFieldPath(path, key.Value), arguments, missing)
			}
			return true
		})
	}
	return missing
}

func fieldUnset(instance *runtime.Instance, name string) bool {
	value, ok := instance.GetField(name)
	if !ok {
		return true
	}
	_, isNull := value.(runtime.Null)
	return isNull
}

func fieldRequired(field runtime.Field, bindings map[string]string, instance *runtime.Instance) bool {
	if field.Default != nil || field.DefaultValue != nil || field.DefaultFunc != nil {
		return false
	}
	typ := field.TypeName
	if field.CheckType != nil {
		typ = field.CheckType.String()
	} else if field.Type != nil {
		typ = field.Type.String()
	}
	return !typeStringAcceptsNull(typ, bindings, instance, 0)
}

// typeStringAcceptsNull treats untyped, any, mixed and unbound type-parameter fields as nullable.
func typeStringAcceptsNull(typ string, bindings map[string]string, instance *runtime.Instance, depth int) bool {
	typ = strings.TrimSpace(typ)
	if typ == "" || strings.HasPrefix(typ, "?") || depth > 8 {
		return true
	}
	parts := splitTopLevelUnion(typ)
	if len(parts) > 1 {
		for _, part := range parts {
			if typeStringAcceptsNull(part, bindings, instance, depth+1) {
				return true
			}
		}
		return false
	}
	switch strings.TrimSuffix(strings.TrimPrefix(typ, "("), ")") {
	case "any", "mixed", "null":
		return true
	}
	if bound, ok := bindings[typ]; ok {
		return typeStringAcceptsNull(bound, bindings, instance, depth+1)
	}
	for c := instance.Class; c != nil; c = c.Parent {
		for _, param := range c.TypeParameters {
			if param == typ {
				return true
			}
		}
	}
	return false
}

func splitTopLevelUnion(typ string) []string {
	var parts []string
	depth, start := 0, 0
	for i := 0; i < len(typ); i++ {
		switch typ[i] {
		case '<', '(':
			depth++
		case '>', ')':
			depth--
		case '|':
			if depth == 0 {
				parts = append(parts, typ[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, typ[start:])
}

func joinFieldPath(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func missingFieldsError(missing []missingField) error {
	messages := make([]string, len(missing))
	paths := make([]runtime.Value, len(missing))
	for i, m := range missing {
		className := m.class
		if dot := strings.LastIndexByte(className, '.'); dot >= 0 {
			className = className[dot+1:]
		}
		messages[i] = className + "." + m.field + " is required"
		if m.path != m.field {
			messages[i] += " (at " + m.path + ")"
		}
		paths[i] = runtime.String{Value: m.path}
	}
	return &runtime.ClassifiedFieldsError{
		Class:   "MissingFieldError",
		Message: strings.Join(messages, "; "),
		Fields:  map[string]runtime.Value{"fields": &runtime.List{Elements: paths}},
	}
}
