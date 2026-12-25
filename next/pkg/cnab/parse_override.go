package cnab

import (
	"errors"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"
)

// parseOverride returns the mapping at the root of an override, or nil if the
// override is empty. A node, unlike a map, keeps the tags !reset and !override.
// Its aliases and its merge keys are replaced by what they name.
func parseOverride(override string) (*yaml.Node, error) {
	if strings.TrimSpace(override) == "" {
		return nil, nil
	}
	// Decoding into a value refuses an alias that contains itself. Decoding into a
	// node does not.
	var value any
	if err := yaml.Unmarshal([]byte(override), &value); err != nil {
		return nil, fmt.Errorf("override: %w", err)
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(override), &document); err != nil {
		return nil, fmt.Errorf("override: %w", err)
	}
	notComposeError := errors.New("override: not a compose document: expected a mapping with keys such as services, secrets or configs")
	if len(document.Content) == 0 {
		return nil, notComposeError
	}
	root := resolveAliases(document.Content[0])
	if root.Kind != yaml.MappingNode {
		return nil, notComposeError
	}
	return root, nil
}

// resolveAliases returns a copy of a node where the aliases and the merge keys
// are replaced by what they name.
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

	var mergedMappings []*yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		value := resolveAliases(node.Content[i+1])
		if key.Tag != "!!merge" {
			resolvedNode.Content = append(resolvedNode.Content, key, value)
			continue
		}
		if value.Kind == yaml.SequenceNode {
			mergedMappings = append(mergedMappings, value.Content...)
			continue
		}
		mergedMappings = append(mergedMappings, value)
	}
	// The keys of the mapping itself win over those that are merged into it.
	for _, mergedMapping := range mergedMappings {
		for _, entry := range listMappingEntries(mergedMapping) {
			if findMappingValue(&resolvedNode, entry.key) != nil {
				continue
			}
			keyNode := &yaml.Node{Kind: yaml.ScalarNode, Value: entry.key}
			resolvedNode.Content = append(resolvedNode.Content, keyNode, entry.value)
		}
	}
	return &resolvedNode
}

// mappingEntry is a key of a YAML mapping, with its value.
type mappingEntry struct {
	key   string
	value *yaml.Node
}

// listMappingEntries returns nil for a node that is not a mapping, and for no
// node.
func listMappingEntries(node *yaml.Node) []mappingEntry {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	// The keys and the values are one after the other in Content.
	var entries []mappingEntry
	for i := 0; i+1 < len(node.Content); i += 2 {
		entries = append(entries, mappingEntry{
			key:   node.Content[i].Value,
			value: node.Content[i+1],
		})
	}
	return entries
}

// findMappingValue returns nil if the node is not a mapping, or does not have the
// key.
func findMappingValue(node *yaml.Node, key string) *yaml.Node {
	for _, entry := range listMappingEntries(node) {
		if entry.key == key {
			return entry.value
		}
	}
	return nil
}
