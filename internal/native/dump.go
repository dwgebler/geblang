package native

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"geblang/internal/runtime"
)

// DumpValue renders value with its type at every level; a container met again inside itself prints as list[...], dict{...} or Class{...}.
func DumpValue(value runtime.Value) string {
	var path runtime.ValuePath
	return dumpValue(value, &path)
}

func dumpValue(value runtime.Value, path *runtime.ValuePath) string {
	switch value := value.(type) {
	case runtime.String:
		return "string(" + strconv.Quote(value.Value) + ")"
	case runtime.Bytes:
		return fmt.Sprintf("bytes(%q)", value.Value)
	case *runtime.List:
		if !path.Enter(value) {
			return "list[...]"
		}
		defer path.Leave()
		parts := make([]string, 0, len(value.Elements))
		for _, element := range value.Elements {
			parts = append(parts, dumpValue(element, path))
		}
		return "list[" + strings.Join(parts, ", ") + "]"
	case runtime.Dict:
		if !path.Enter(value) {
			return "dict{...}"
		}
		defer path.Leave()
		parts := make([]string, 0, value.Len())
		for _, dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(dk)
			parts = append(parts, dumpValue(entry.Key, path)+": "+dumpValue(entry.Value, path))
		}
		sort.Strings(parts)
		return "dict{" + strings.Join(parts, ", ") + "}"
	case runtime.Error:
		return value.Class + "(" + strconv.Quote(value.Message) + ")"
	case *runtime.Instance:
		if value.Err != nil {
			return dumpValue(*value.Err, path)
		}
		if !path.Enter(value) {
			return value.Class.Name + "{...}"
		}
		defer path.Leave()
		parts := make([]string, 0, value.FieldCount())
		for name, field := range value.Fields() {
			parts = append(parts, name+": "+dumpValue(field, path))
		}
		sort.Strings(parts)
		return value.Class.Name + "{" + strings.Join(parts, ", ") + "}"
	default:
		return value.TypeName() + "(" + value.Inspect() + ")"
	}
}
