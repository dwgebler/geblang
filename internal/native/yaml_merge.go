package native

import (
	"fmt"
	"slices"

	yamllib "gopkg.in/yaml.v3"
)

// YAMLPair is one entry of a mapping after its << merge keys are applied.
type YAMLPair struct {
	Key     string
	Line    int
	Value   *yamllib.Node
	Merged  bool
	Aliased bool
}

// yamlKeyText returns a key's written text; an alias stands for the scalar it names, and its text is charged as every use copies it.
func yamlKeyText(key *yamllib.Node, budget *YAMLAliasBudget) (string, error) {
	node := key
	for node.Kind == yamllib.AliasNode && node.Alias != nil {
		node = node.Alias
	}
	if node.Kind != yamllib.ScalarNode {
		return "", fmt.Errorf("yaml: line %d: a mapping key must be a scalar", key.Line)
	}
	if node != key {
		if err := budget.SpendText(len(node.Value)); err != nil {
			return "", err
		}
	}
	return node.Value, nil
}

func yamlIsMergeKey(node *yamllib.Node) bool {
	return node.Kind == yamllib.ScalarNode && node.Value == "<<" && node.ShortTag() == "!!merge"
}

// YAMLMappingPairs lists a mapping's entries with its << merge key expanded in place (YAML 1.1 merge precedence).
func YAMLMappingPairs(node *yamllib.Node, allowDuplicateKeys bool, budget *YAMLAliasBudget) ([]YAMLPair, error) {
	return yamlMappingPairs(node, allowDuplicateKeys, budget, map[*yamllib.Node]bool{})
}

// mergePath holds the mappings being merged on the current path, so a mapping that merges itself fails instead of recursing forever.
func yamlMappingPairs(node *yamllib.Node, allowDuplicateKeys bool, budget *YAMLAliasBudget, mergePath map[*yamllib.Node]bool) ([]YAMLPair, error) {
	mergePath[node] = true
	defer delete(mergePath, node)
	pairs := make([]YAMLPair, 0, len(node.Content)/2)
	mergeAt, mergeSlot := -1, 0
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if !yamlIsMergeKey(key) {
			text, err := yamlKeyText(key, budget)
			if err != nil {
				return nil, err
			}
			pairs = append(pairs, YAMLPair{Key: text, Line: key.Line, Value: node.Content[i+1]})
			continue
		}
		if mergeAt >= 0 && !allowDuplicateKeys {
			return nil, YAMLDuplicateKeyError(key.Value, key.Line)
		}
		mergeAt, mergeSlot = i, len(pairs)
	}
	if mergeAt < 0 {
		return pairs, nil
	}
	merged, err := yamlMergeSources(node.Content[mergeAt], node.Content[mergeAt+1], allowDuplicateKeys, budget, mergePath)
	if err != nil {
		return nil, err
	}
	taken := make(map[string]bool, len(pairs)+len(merged))
	for _, pair := range pairs {
		taken[pair.Key] = true
	}
	added := make([]YAMLPair, 0, len(merged))
	for _, pair := range merged {
		if taken[pair.Key] {
			continue
		}
		taken[pair.Key] = true
		pair.Merged = true
		added = append(added, pair)
	}
	return slices.Insert(pairs, mergeSlot, added...), nil
}

// yamlMergeSources returns the entries of every mapping a merge value names, in precedence order.
func yamlMergeSources(key, value *yamllib.Node, allowDuplicateKeys bool, budget *YAMLAliasBudget, mergePath map[*yamllib.Node]bool) ([]YAMLPair, error) {
	sources := []*yamllib.Node{value}
	resolved := value
	for resolved.Kind == yamllib.AliasNode && resolved.Alias != nil {
		resolved = resolved.Alias
	}
	sequenceAliased := false
	if resolved.Kind == yamllib.SequenceNode {
		sources = resolved.Content
		sequenceAliased = resolved != value
		if sequenceAliased {
			if err := budget.Spend(); err != nil {
				return nil, err
			}
		}
	}
	var out []YAMLPair
	for _, source := range sources {
		aliased := sequenceAliased
		for source.Kind == yamllib.AliasNode && source.Alias != nil {
			source, aliased = source.Alias, true
		}
		if source.Kind != yamllib.MappingNode {
			return nil, fmt.Errorf("yaml: line %d: a merge key needs a mapping or a sequence of mappings", key.Line)
		}
		if mergePath[source] {
			return nil, fmt.Errorf("yaml: line %d: a merge key refers to a mapping that contains it", key.Line)
		}
		if aliased {
			if err := budget.Spend(); err != nil {
				return nil, err
			}
		}
		pairs, err := yamlMappingPairs(source, allowDuplicateKeys, budget, mergePath)
		if err != nil {
			return nil, err
		}
		at := map[string]int{}
		for _, pair := range pairs {
			if _, seen := at[pair.Key]; seen && !pair.Merged && !allowDuplicateKeys {
				return nil, YAMLDuplicateKeyError(pair.Key, pair.Line)
			}
			if aliased || pair.Aliased {
				if err := budget.Spend(); err != nil {
					return nil, err
				}
				if err := budget.SpendText(len(pair.Key)); err != nil {
					return nil, err
				}
				pair.Aliased = true
			}
			if i, seen := at[pair.Key]; seen {
				out[i] = pair
				continue
			}
			at[pair.Key] = len(out)
			out = append(out, pair)
		}
	}
	return out, nil
}
