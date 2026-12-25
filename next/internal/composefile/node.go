package composefile

import (
	"go.yaml.in/yaml/v3"
)

// FindValue follows the keys from a mapping, and returns the value of the last
// one: FindValue(document, "services", "web", "image"). It returns nil if one of
// the keys is missing.
func FindValue(node *yaml.Node, keys ...string) *yaml.Node {
	currentNode := node
	for _, key := range keys {
		var foundValue *yaml.Node
		for name, value := range IterateKeys(currentNode) {
			if name == key {
				foundValue = value
			}
		}
		currentNode = foundValue
	}
	return currentNode
}

// IterateKeys iterates over the keys of a mapping and their values, in the order
// of the file. It has nothing to iterate over if the node is nil or is not a
// mapping.
func IterateKeys(node *yaml.Node) func(func(string, *yaml.Node) bool) {
	return func(yield func(string, *yaml.Node) bool) {
		if node == nil || node.Kind != yaml.MappingNode {
			return
		}
		// The keys and the values are one after the other in Content.
		for i := 0; i+1 < len(node.Content); i += 2 {
			if !yield(node.Content[i].Value, node.Content[i+1]) {
				return
			}
		}
	}
}

// MapValues returns a copy of a mapping where change gives the new value of each
// key. A key is removed if its new value is nil. If the node is not a mapping,
// the copy is empty.
func MapValues(node *yaml.Node, change func(key string, value *yaml.Node) *yaml.Node) *yaml.Node {
	copiedNode := *node
	copiedNode.Content = nil
	if node.Kind != yaml.MappingNode {
		return &copiedNode
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		newValue := change(key.Value, node.Content[i+1])
		if newValue != nil {
			copiedNode.Content = append(copiedNode.Content, key, newValue)
		}
	}
	return &copiedNode
}
