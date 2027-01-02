package native

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"geblang/internal/runtime"
)

// RowMapField is one target field of a row mapping, read from reflect.fields metadata.
type RowMapField struct {
	Name       string
	Type       string
	Nullable   bool
	HasDefault bool
	Column     string
	Class      runtime.Value
	Element    runtime.Value
	Enum       *runtime.EnumDef
}

// RowMapper maps result rows (column-keyed dicts) onto instances of one class.
type RowMapper struct {
	class     runtime.Value
	className string
	fields    []RowMapField
	columns   []string
}

// RowMapFieldsFromReflect reads the reflect.fields(class, inherited: true) list; resolveEnum maps a field type to its enum, given the declaring class.
func RowMapFieldsFromReflect(list runtime.Value, resolveEnum func(typeName string, declaring runtime.Value) *runtime.EnumDef) []RowMapField {
	entries, ok := list.(*runtime.List)
	if !ok {
		return nil
	}
	fields := make([]RowMapField, 0, len(entries.Elements))
	for _, entry := range entries.Elements {
		dict, ok := entry.(runtime.Dict)
		if !ok {
			continue
		}
		get := func(key string) runtime.Value { return dict.EntryValue(DictKey(runtime.String{Value: key})) }
		name, _ := get("name").(runtime.String)
		typ, _ := get("type").(runtime.String)
		nullable, _ := get("nullable").(runtime.Bool)
		hasDefault, _ := get("hasDefault").(runtime.Bool)
		field := RowMapField{
			Name:       name.Value,
			Type:       typ.Value,
			Nullable:   nullable.Value || strings.HasPrefix(strings.TrimSpace(typ.Value), "?"),
			HasDefault: hasDefault.Value,
			Column:     columnDecoratorName(get("decorators")),
			Class:      nonNullRowValue(get("class")),
			Element:    nonNullRowValue(get("elementClass")),
		}
		if field.Class == nil && field.Element == nil && resolveEnum != nil {
			if base := rowMapBaseType(field.Type); base != "" && !builtinTypeNames[strings.ToLower(base)] && !isInstantType(base) {
				field.Enum = resolveEnum(base, get("declaringClass"))
			}
		}
		fields = append(fields, field)
	}
	return fields
}

// BindRowMapFields retypes the fields whose type parameters conversion replaced in infos.
func BindRowMapFields(fields []RowMapField, infos []ClassFieldInfo, resolve TypeResolver) {
	for _, info := range infos {
		i := slices.IndexFunc(fields, func(f RowMapField) bool { return f.Name == info.Name })
		if !info.Bound || i < 0 {
			continue
		}
		field := &fields[i]
		field.Type = info.Type
		field.Nullable = field.Nullable || strings.HasPrefix(strings.TrimSpace(info.Type), "?")
		className, elementName := runtime.ParameterClassNames(info.Type)
		field.Class, field.Element, field.Enum = nil, nil, nil
		if className != "" {
			field.Class, field.Enum = resolve(info.Declaring, className)
		}
		if elementName != "" {
			field.Element, _ = resolve(info.Declaring, elementName)
		}
	}
}

// MarkConstructorDefaults applies a constructor's parameter list (name -> required): only required parameters need a column, since construction ignores every other field.
func MarkConstructorDefaults(fields []RowMapField, params map[string]bool) {
	if params == nil {
		return
	}
	for i := range fields {
		if !params[fields[i].Name] {
			fields[i].HasDefault = true
		}
	}
}

func nonNullRowValue(v runtime.Value) runtime.Value {
	if v == nil {
		return nil
	}
	if _, isNull := v.(runtime.Null); isNull {
		return nil
	}
	return v
}

func columnDecoratorName(decorators runtime.Value) string {
	list, ok := decorators.(*runtime.List)
	if !ok {
		return ""
	}
	for _, item := range list.Elements {
		dict, ok := item.(runtime.Dict)
		if !ok {
			continue
		}
		name, _ := dict.EntryValue(DictKey(runtime.String{Value: "name"})).(runtime.String)
		if name.Value != "Column" {
			continue
		}
		if args, ok := dict.EntryValue(DictKey(runtime.String{Value: "args"})).(*runtime.List); ok && len(args.Elements) > 0 {
			if s, ok := args.Elements[0].(runtime.String); ok {
				return s.Value
			}
		}
		if named, ok := dict.EntryValue(DictKey(runtime.String{Value: "namedArgs"})).(runtime.Dict); ok {
			if s, ok := named.EntryValue(DictKey(runtime.String{Value: "name"})).(runtime.String); ok {
				return s.Value
			}
		}
	}
	return ""
}

// SnakeCase converts a field name such as createdAt or userID to created_at / user_id.
func SnakeCase(name string) string {
	runes := []rune(name)
	var out strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := runes[i-1]
				nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
					out.WriteByte('_')
				}
			}
			out.WriteRune(unicode.ToLower(r))
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// NewRowMapper binds a class's fields to a result's columns, failing when a required field has no column.
func NewRowMapper(class runtime.Value, className string, fields []RowMapField, columns []string) (*RowMapper, error) {
	present := make(map[string]bool, len(columns))
	for _, column := range columns {
		present[column] = true
	}
	bound := make([]RowMapField, len(fields))
	resolved := make([]string, len(fields))
	for i, field := range fields {
		bound[i] = field
		candidates := field.candidateColumns()
		for _, candidate := range candidates {
			if present[candidate] {
				resolved[i] = candidate
				break
			}
		}
		if resolved[i] == "" && !field.Nullable && !field.HasDefault {
			quoted := make([]string, len(candidates))
			for j, c := range candidates {
				quoted[j] = strconv.Quote(c)
			}
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("db: cannot map rows to %s: field %s has no column (expected %s)", className, field.Name, strings.Join(quoted, " or "))}
		}
	}
	return &RowMapper{class: class, className: className, fields: bound, columns: resolved}, nil
}

func (f RowMapField) candidateColumns() []string {
	if f.Column != "" {
		return []string{f.Column}
	}
	if snake := SnakeCase(f.Name); snake != f.Name {
		return []string{f.Name, snake}
	}
	return []string{f.Name}
}

// Map converts one row to an instance of the mapper's class, built by deserialize.
func (m *RowMapper) Map(row runtime.Value, deserialize ClassDeserializerFunc) (runtime.Value, error) {
	dict, ok := row.(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("db: cannot map %s to %s", row.TypeName(), m.className)
	}
	out := runtime.NewDictHint(len(m.fields))
	for i, field := range m.fields {
		key := runtime.String{Value: field.Name}
		column := m.columns[i]
		if column == "" {
			if !field.HasDefault {
				out.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: runtime.Null{}})
			}
			continue
		}
		raw := dict.EntryValue(DictKey(runtime.String{Value: column}))
		if raw == nil {
			raw = runtime.Null{}
		}
		value, err := m.convert(field, column, raw)
		if err != nil {
			return nil, err
		}
		out.PutEntry(DictKey(key), runtime.DictEntry{Key: key, Value: value})
	}
	if deserialize == nil {
		return nil, fmt.Errorf("db: class mapping is unavailable: no active interpreter")
	}
	return deserialize(m.class, out, nil)
}

func (m *RowMapper) convert(field RowMapField, column string, value runtime.Value) (runtime.Value, error) {
	base := rowMapBaseType(field.Type)
	if _, isNull := value.(runtime.Null); isNull {
		if field.Nullable || base == "" || base == "any" {
			return value, nil
		}
		return nil, m.typeError(field, column, "column is NULL but the field is not nullable")
	}
	converted, ok := convertRowValue(field, base, value)
	if !ok {
		return nil, m.typeError(field, column, fmt.Sprintf("cannot convert %s %s to %s", value.TypeName(), rowValueText(value), runtime.DisplayTypeText(field.Type)))
	}
	return converted, nil
}

func (m *RowMapper) typeError(field RowMapField, column, detail string) error {
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("db: cannot map column %q to %s.%s: %s", column, m.className, field.Name, detail)}
}

func rowValueText(value runtime.Value) string {
	text := value.Inspect()
	if s, ok := value.(runtime.String); ok {
		text = strconv.Quote(s.Value)
	}
	if len(text) > 60 {
		text = text[:57] + "..."
	}
	return text
}

func rowMapBaseType(typ string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(typ), "?"))
}

func isInstantType(base string) bool {
	return base == "Instant" || strings.HasSuffix(base, ".Instant")
}

func convertRowValue(field RowMapField, base string, value runtime.Value) (runtime.Value, bool) {
	if field.Enum != nil {
		return rowEnumValue(field.Enum, value)
	}
	switch {
	case base == "" || base == "any":
		return value, true
	case base == "int":
		return rowInt(value)
	case base == "float":
		return rowFloat(value)
	case base == "decimal":
		return rowDecimal(value)
	case base == "bool":
		return rowBool(value)
	case base == "string":
		return rowString(value)
	case base == "bytes":
		switch v := value.(type) {
		case runtime.Bytes:
			return v, true
		case runtime.String:
			return runtime.Bytes{Value: []byte(v.Value)}, true
		}
		return nil, false
	case isInstantType(base):
		return rowInstant(value)
	}
	if want := rowJSONShape(field, base); want != "" {
		return rowJSON(value, want, field.Nullable)
	}
	return value, true
}

// rowJSONShape reports the container a JSON text column must decode to: "dict", "list", or "" when the field is not structured.
func rowJSONShape(field RowMapField, base string) string {
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(base, "[]"), lower == "list", strings.HasPrefix(lower, "list<"), lower == "set", strings.HasPrefix(lower, "set<"):
		return "list"
	case lower == "dict", strings.HasPrefix(lower, "dict<"):
		return "dict"
	case field.Class != nil:
		return "dict"
	}
	return ""
}

func rowJSON(value runtime.Value, want string, nullable bool) (runtime.Value, bool) {
	var text string
	switch v := value.(type) {
	case runtime.String:
		text = v.Value
	case runtime.Bytes:
		text = string(v.Value)
	case runtime.Dict:
		return v, want == "dict"
	case *runtime.List:
		return v, want == "list"
	default:
		return nil, false
	}
	parsed, err := ParseJSONText(text)
	if err != nil {
		return nil, false
	}
	switch parsed.(type) {
	case runtime.Null:
		return parsed, nullable
	case runtime.Dict:
		return parsed, want == "dict"
	case *runtime.List:
		return parsed, want == "list"
	}
	return nil, false
}

func rowInt(value runtime.Value) (runtime.Value, bool) {
	switch v := value.(type) {
	case runtime.SmallInt, runtime.Int:
		return v, true
	case runtime.String:
		n, ok := new(big.Int).SetString(strings.TrimSpace(v.Value), 10)
		if !ok {
			return nil, false
		}
		return bigIntValue(n), true
	}
	if rat, ok := parsedNumberRat(value); ok && rat.IsInt() {
		return bigIntValue(new(big.Int).Set(rat.Num())), true
	}
	return nil, false
}

func rowFloat(value runtime.Value) (runtime.Value, bool) {
	if s, ok := value.(runtime.String); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(s.Value), 64)
		if err != nil {
			return nil, false
		}
		return runtime.Float{Value: f}, true
	}
	if _, isFloat := value.(runtime.Float); isFloat {
		return value, true
	}
	rat, ok := parsedNumberRat(value)
	if !ok {
		return nil, false
	}
	f, _ := rat.Float64()
	return runtime.Float{Value: f}, true
}

func rowDecimal(value runtime.Value) (runtime.Value, bool) {
	if s, ok := value.(runtime.String); ok {
		text := strings.TrimSpace(s.Value)
		if text == "" || strings.ContainsRune(text, '/') {
			return nil, false
		}
		rat, ok := new(big.Rat).SetString(text)
		if !ok {
			return nil, false
		}
		return runtime.Decimal{Value: rat}, true
	}
	rat, ok := parsedNumberRat(value)
	if !ok {
		return nil, false
	}
	return runtime.Decimal{Value: rat}, true
}

func rowBool(value runtime.Value) (runtime.Value, bool) {
	switch v := value.(type) {
	case runtime.Bool:
		return v, true
	case runtime.String:
		switch strings.ToLower(strings.TrimSpace(v.Value)) {
		case "true", "t", "1":
			return runtime.Bool{Value: true}, true
		case "false", "f", "0":
			return runtime.Bool{Value: false}, true
		}
		return nil, false
	}
	if n, ok := AsInt64(value); ok && (n == 0 || n == 1) {
		return runtime.Bool{Value: n == 1}, true
	}
	return nil, false
}

func rowString(value runtime.Value) (runtime.Value, bool) {
	switch v := value.(type) {
	case runtime.String:
		return v, true
	case runtime.Bytes:
		if utf8.Valid(v.Value) {
			return runtime.String{Value: string(v.Value)}, true
		}
	case runtime.SmallInt, runtime.Int, runtime.Decimal:
		return runtime.String{Value: v.Inspect()}, true
	}
	return nil, false
}

var rowInstantLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02",
}

func rowInstant(value runtime.Value) (runtime.Value, bool) {
	switch v := value.(type) {
	case runtime.DateTimeInstant:
		return v, true
	case runtime.SmallInt, runtime.Int:
		if seconds, ok := AsInt64(v); ok {
			return runtime.DateTimeInstant{Unix: seconds}, true
		}
	case runtime.String:
		text := strings.TrimSpace(v.Value)
		if seconds, err := strconv.ParseInt(text, 10, 64); err == nil {
			return runtime.DateTimeInstant{Unix: seconds}, true
		}
		for _, layout := range rowInstantLayouts {
			if t, err := time.ParseInLocation(layout, text, time.UTC); err == nil {
				return instantFromTime(t), true
			}
		}
	}
	return nil, false
}

func rowEnumValue(enum *runtime.EnumDef, value runtime.Value) (runtime.Value, bool) {
	if variant, ok := value.(runtime.EnumVariant); ok {
		return variant, variant.Enum != nil && variant.Enum.Name == enum.Name && variant.Enum.Module == enum.Module
	}
	lookup := "fromName"
	switch enum.BackingType {
	case "int":
		lookup = "tryFrom"
		n, ok := rowInt(value)
		if !ok {
			return nil, false
		}
		value = n
	case "string":
		lookup = "tryFrom"
	}
	if _, ok := value.(runtime.String); !ok && lookup == "fromName" {
		return nil, false
	}
	found, _, err := runtime.EnumStaticMethod(enum, lookup, []runtime.Value{value})
	if err != nil {
		return nil, false
	}
	if _, isNull := found.(runtime.Null); isNull {
		return nil, false
	}
	return found, true
}
