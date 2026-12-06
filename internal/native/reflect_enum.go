package native

import (
	"fmt"

	"geblang/internal/runtime"
)

// ReflectEnumTarget is the enum a reflect enum call answers for: the enum itself or a variant's enum.
func ReflectEnumTarget(fn string, args []runtime.Value) (*runtime.EnumDef, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("reflect.%s expects enum", fn)
	}
	switch v := args[0].(type) {
	case *runtime.EnumDef:
		return v, nil
	case runtime.EnumVariant:
		if v.Enum != nil {
			return v.Enum, nil
		}
	}
	return nil, fmt.Errorf("reflect.%s expects enum, got %s", fn, args[0].TypeName())
}

// ReflectEnumCases lists an enum's variants in declared order as {name, value, fields} dicts.
func ReflectEnumCases(enum *runtime.EnumDef) *runtime.List {
	out := make([]runtime.Value, 0, len(enum.Variants))
	for _, variant := range enum.Variants {
		var value runtime.Value = runtime.Null{}
		if variant.BackingValue != nil {
			value = variant.BackingValue
		}
		fields := make([]runtime.Value, len(variant.FieldTypes))
		for i, typ := range variant.FieldTypes {
			fields[i] = runtime.String{Value: typ}
		}
		entries := make(map[string]runtime.DictEntry, 3)
		for _, entry := range []runtime.DictEntry{
			{Key: runtime.String{Value: "name"}, Value: runtime.String{Value: variant.Name}},
			{Key: runtime.String{Value: "value"}, Value: value},
			{Key: runtime.String{Value: "fields"}, Value: &runtime.List{Elements: fields}},
		} {
			entries[DictKey(entry.Key)] = entry
		}
		out = append(out, runtime.DictFromEntries(entries, nil))
	}
	return &runtime.List{Elements: out}
}

// ReflectEnumBacking is the declared backing type of an enum, or null.
func ReflectEnumBacking(enum *runtime.EnumDef) runtime.Value {
	if enum.BackingType == "" {
		return runtime.Null{}
	}
	return runtime.String{Value: enum.BackingType}
}
