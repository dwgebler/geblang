package runtime

import "strings"

// BuiltinModule is the module identity of the built-in error classes; no source module can have this name.
const BuiltinModule = "<builtin>"

// entryQualifier spells an entry-script type named like a built-in one, whose bare name is the built-in type.
const entryQualifier = "__entry__"

// DisplayTypeText drops the entry-script qualifier from canonical type text shown to a user.
func DisplayTypeText(text string) string {
	return strings.ReplaceAll(text, entryQualifier+".", "")
}

// EntryTypeName marks the bare name of a type argument, which the entry script wrote, for use in another module's types.
func EntryTypeName(name string) string {
	if strings.Contains(name, ".") || languageTypeNames[name] || IsBuiltinErrorClass(name) {
		return name
	}
	return entryQualifier + "." + name
}

// CutEntryTypeName is the inverse of EntryTypeName.
func CutEntryTypeName(name string) (bare string, entry bool) {
	return strings.CutPrefix(name, entryQualifier+".")
}

// QualifiedTypeName is the canonical spelling of a type's identity.
func QualifiedTypeName(module, name string) string {
	if module == BuiltinModule {
		return name
	}
	if module == "" {
		if !IsBuiltinErrorClass(name) && !languageTypeNames[name] {
			return name
		}
		module = entryQualifier
	}
	return module + "." + name
}

// ReifiedTypeName preserves nominal identity when inference stores a type argument.
func ReifiedTypeName(value Value) string {
	switch v := value.(type) {
	case *Instance:
		if v.Class == nil {
			return value.TypeName()
		}
		name := QualifiedTypeName(v.Class.IdentityModule(), v.Class.Name)
		if len(v.Class.TypeParameters) > 0 {
			args := make([]string, 0, len(v.Class.TypeParameters))
			for _, param := range v.Class.TypeParameters {
				bound, ok := v.TypeBindings[param]
				if !ok {
					return name
				}
				args = append(args, bound)
			}
			name += "<" + strings.Join(args, ",") + ">"
		}
		return name
	case EnumVariant:
		return QualifiedTypeName(v.Enum.Module, v.Enum.Name)
	}
	return value.TypeName()
}

// BoundTypeDisplay spells a declared type that mentions type parameters as written, followed by its bound form: `T (Q)`.
func BoundTypeDisplay(declared, bound string) string {
	if bound == "" || strings.EqualFold(declared, bound) {
		return declared
	}
	return declared + " (" + bound + ")"
}
