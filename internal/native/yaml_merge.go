package native

import (
	"fmt"

	yamllib "gopkg.in/yaml.v3"
)

// YAMLPair is one entry of a mapping after its << merge keys are applied.
type YAMLPair struct {
	Key, Value *yamllib.Node
	Merged     bool
	Aliased    bool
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
	explicit := map[string]bool{}
	mergeAt := -1
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if !yamlIsMergeKey(key) {
			if key.Kind == yamllib.ScalarNode {
				explicit[key.Value] = true
			}
			continue
		}
		if mergeAt >= 0 && !allowDuplicateKeys {
			return nil, YAMLDuplicateKeyError(key.Value, key.Line)
		}
		mergeAt = i
	}
	pairs := make([]YAMLPair, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		if !yamlIsMergeKey(node.Content[i]) {
			pairs = append(pairs, YAMLPair{Key: node.Content[i], Value: node.Content[i+1]})
			continue
		}
		if i != mergeAt {
			continue
		}
		merged, err := yamlMergeSources(node.Content[i], node.Content[i+1], allowDuplicateKeys, budget, mergePath)
		if err != nil {
			return nil, err
		}
		taken := map[string]bool{}
		for _, pair := range merged {
			text := pair.Key.Value
			if pair.Key.Kind == yamllib.ScalarNode && (explicit[text] || taken[text]) {
				continue
			}
			taken[text] = true
			pair.Merged = true
			pairs = append(pairs, pair)
		}
	}
	return pairs, nil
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
			if _, seen := at[pair.Key.Value]; seen && !pair.Merged && !allowDuplicateKeys && pair.Key.Kind == yamllib.ScalarNode {
				return nil, YAMLDuplicateKeyError(pair.Key.Value, pair.Key.Line)
			}
			if aliased || pair.Aliased {
				if err := budget.Spend(); err != nil {
					return nil, err
				}
				pair.Aliased = true
			}
			if i, seen := at[pair.Key.Value]; seen && pair.Key.Kind == yamllib.ScalarNode {
				out[i] = pair
				continue
			}
			at[pair.Key.Value] = len(out)
			out = append(out, pair)
		}
	}
	return out, nil
}
