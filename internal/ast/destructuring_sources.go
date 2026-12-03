package ast

// DestructuringSources returns, per target, the literal element it receives (nil for a missing dict key); ok is false unless value is a spread-free list literal or a dict literal with distinct string keys.
func DestructuringSources(names []*Identifier, keys []string, isList bool, value Expression) ([]Expression, bool) {
	sources := make([]Expression, len(names))
	if isList {
		list, ok := value.(*ListLiteral)
		if !ok {
			return nil, false
		}
		for _, element := range list.Elements {
			if _, spread := element.(*SpreadExpression); spread {
				return nil, false
			}
		}
		for i := range names {
			if i < len(list.Elements) {
				sources[i] = list.Elements[i]
			}
		}
		return sources, true
	}
	dict, ok := value.(*DictLiteral)
	if !ok {
		return nil, false
	}
	entries := make(map[string]Expression, len(dict.Entries))
	for _, entry := range dict.Entries {
		key, ok := entry.Key.(*StringLiteral)
		if entry.Spread || !ok {
			return nil, false
		}
		if _, dup := entries[key.Value]; dup {
			return nil, false
		}
		entries[key.Value] = entry.Value
	}
	for i, name := range names {
		if name == nil {
			continue
		}
		key := name.Value
		if i < len(keys) && keys[i] != "" {
			key = keys[i]
		}
		sources[i] = entries[key]
	}
	return sources, true
}

// DestructuringTargetsByElement maps each literal element a destructuring target receives to that target.
func DestructuringTargetsByElement(names []*Identifier, keys []string, isList bool, value Expression) map[Expression]*Identifier {
	sources, ok := DestructuringSources(names, keys, isList, value)
	if !ok {
		return nil
	}
	targets := make(map[Expression]*Identifier, len(sources))
	for i, source := range sources {
		if source != nil && names[i] != nil {
			targets[source] = names[i]
		}
	}
	return targets
}
