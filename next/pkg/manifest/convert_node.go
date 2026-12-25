package manifest

import (
	"encoding/json"
	"strings"

	"go.yaml.in/yaml/v3"
)

// convertNode converts a node to the types that json.Marshal writes. The node
// has no alias: see resolveAliases.
//
// yaml reads 0755 as 493, 1.10 as 1.1 and 2026-01-01 as a time. convertNode
// keeps each of them as it is written. It is a number if JSON has the same form
// for it, and a text if not.
func convertNode(node *yaml.Node) (any, error) {
	switch node.Kind {
	case yaml.MappingNode:
		mapping := map[string]any{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			value, err := convertNode(node.Content[i+1])
			if err != nil {
				return nil, err
			}
			mapping[node.Content[i].Value] = value
		}
		return mapping, nil

	case yaml.SequenceNode:
		items := []any{}
		for _, itemNode := range node.Content {
			item, err := convertNode(itemNode)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	}

	switch node.Tag {
	case "!!null":
		return nil, nil
	case "!!bool":
		return strings.EqualFold(node.Value, "true"), nil
	case "!!int", "!!float":
		if json.Valid([]byte(node.Value)) {
			return json.Number(node.Value), nil
		}
		return node.Value, nil
	case "!!timestamp":
		return node.Value, nil
	}
	var text string
	if err := node.Decode(&text); err != nil {
		return nil, err
	}
	return text, nil
}
