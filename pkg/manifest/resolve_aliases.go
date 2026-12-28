package manifest

import (
	"go.yaml.in/yaml/v3"
)

// resolveAliases returns a copy of a node where the aliases (*name) and the
// merge keys (<<) are replaced by what they name.
func resolveAliases(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return resolveAliases(node.Alias)
	}

	resolvedNode := *node
	resolvedNode.Content = nil
	if node.Kind != yaml.MappingNode {
		for _, child := range node.Content {
			resolvedNode.Content = append(resolvedNode.Content, resolveAliases(child))
		}
		return &resolvedNode
	}

	keyNames := map[string]bool{}
	var mergedMappings []*yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := resolveAliases(node.Content[i])
		value := resolveAliases(node.Content[i+1])
		if key.Tag != "!!merge" {
			keyNames[key.Value] = true
			resolvedNode.Content = append(resolvedNode.Content, key, value)
			continue
		}
		if value.Kind == yaml.SequenceNode {
			mergedMappings = append(mergedMappings, value.Content...)
			continue
		}
		mergedMappings = append(mergedMappings, value)
	}
	// The keys of the mapping itself win over those that are merged into it, and
	// the first merged mapping wins over the next ones.
	for _, mergedMapping := range mergedMappings {
		for i := 0; i+1 < len(mergedMapping.Content); i += 2 {
			key := mergedMapping.Content[i]
			value := mergedMapping.Content[i+1]
			if keyNames[key.Value] {
				continue
			}
			keyNames[key.Value] = true
			resolvedNode.Content = append(resolvedNode.Content, key, value)
		}
	}
	return &resolvedNode
}
