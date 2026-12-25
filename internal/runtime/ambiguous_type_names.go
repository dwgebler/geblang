package runtime

import (
	"regexp"
	"strings"
)

var typeNameToken = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*`)

type nominalRef struct {
	name   string
	module string
}

// QualifyAmbiguousTypeNames module-qualifies each bare type name that denotes one declaration in declared and a different one in value.
func QualifyAmbiguousTypeNames(declared string, resolve func(written string) (string, bool), value Value, got []string) (string, []string) {
	held := map[string][]nominalRef{}
	visits := 0
	collectNominalRefs(value, held, 0, &visits)
	if len(held) == 0 {
		return DisplayTypeText(declared), got
	}
	declaredModules := map[string]string{}
	valueModules := map[string]string{}
	for _, token := range typeNameToken.FindAllString(declared, -1) {
		if IsBuiltinTypeName(token) {
			continue
		}
		bare := strings.ToLower(bareTypeName(token))
		refs, ok := held[bare]
		if !ok {
			continue
		}
		qualified := strings.Contains(token, ".")
		module, ok := resolve(token)
		if !ok && qualified {
			module, _ = SplitCanonicalTypeName(token)
			ok = true
		}
		if !ok {
			continue
		}
		for _, ref := range refs {
			if !moduleIdentityEqual(ref.module, module) {
				if !qualified {
					declaredModules[bare] = module
				}
				valueModules[ref.name] = ref.module
				break
			}
		}
	}
	if len(valueModules) == 0 {
		return DisplayTypeText(declared), got
	}
	declared = typeNameToken.ReplaceAllStringFunc(declared, func(token string) string {
		if module, ok := declaredModules[strings.ToLower(token)]; ok {
			return ambiguousTypeName(module, token)
		}
		return token
	})
	out := make([]string, len(got))
	for i, text := range got {
		out[i] = typeNameToken.ReplaceAllStringFunc(text, func(token string) string {
			if module, ok := valueModules[token]; ok && !strings.Contains(text, ambiguousTypeName(module, token)) {
				return ambiguousTypeName(module, token)
			}
			return token
		})
	}
	return DisplayTypeText(declared), out
}

// ambiguousTypeName tells apart, in a message, types that share a bare name.
func ambiguousTypeName(module, name string) string {
	if module == BuiltinModule {
		return "built-in " + name
	}
	return DisplayTypeText(QualifiedTypeName(module, name))
}

// collectNominalRefs bounds its walk since it only feeds an error message.
func collectNominalRefs(value Value, held map[string][]nominalRef, depth int, visits *int) {
	if depth > 3 || *visits > 4096 {
		return
	}
	*visits++
	add := func(name, module string) {
		key := strings.ToLower(bareTypeName(name))
		for _, ref := range held[key] {
			if ref.name == name && moduleIdentityEqual(ref.module, module) {
				return
			}
		}
		held[key] = append(held[key], nominalRef{name: name, module: module})
	}
	switch v := value.(type) {
	case *Instance:
		if v.Class != nil {
			add(v.Class.Name, v.Class.IdentityModule())
		}
	case Error:
		if class := ErrorClassOf(v); class != nil {
			add(class.Name, class.IdentityModule())
		}
	case EnumVariant:
		if v.Enum != nil {
			add(v.Enum.Name, v.Enum.Module)
		}
	case *List:
		for _, element := range v.Items() {
			collectNominalRefs(element, held, depth+1, visits)
		}
	case Set:
		for _, entry := range v.All() {
			collectNominalRefs(entry.Value, held, depth+1, visits)
		}
	case Dict:
		v.ForEachEntry(func(_ string, entry DictEntry) bool {
			collectNominalRefs(entry.Key, held, depth+1, visits)
			collectNominalRefs(entry.Value, held, depth+1, visits)
			return true
		})
	}
}
