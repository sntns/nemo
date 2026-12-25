// Package composefile reads the compose files of a bundle and the override of an
// installation, to check them before the installer runs. nemo does not know the
// value of every variable then, so some mistakes are only found by the installer.
//
// The files are read as YAML nodes, because a node keeps the tags !reset and
// !override of compose. A Go map does not.
package composefile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"go.yaml.in/yaml/v3"
)

// Parse returns the mapping at the root of a file, or nil if the file is empty.
// The aliases (*name) and the merge keys (<<) are replaced by what they name. The
// file must have only one YAML document.
func Parse(text []byte) (*yaml.Node, error) {
	// Decoding into a value refuses an alias that contains itself. Decoding into a
	// node does not.
	var value any
	if err := yaml.Unmarshal(text, &value); err != nil {
		return nil, err
	}

	decoder := yaml.NewDecoder(bytes.NewReader(text))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	var secondDocument yaml.Node
	if err := decoder.Decode(&secondDocument); !errors.Is(err, io.EOF) {
		return nil, errors.New("only one YAML document is allowed, but there is another one after ---")
	}
	if value == nil {
		return nil, nil
	}

	root := copyNodeForWriting(document.Content[0])
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("not a compose document: expected a mapping with keys such as services, secrets or configs")
	}
	return root, nil
}

// ParseMap returns the same as Parse for a file that is already decoded. For an
// empty map, it returns an empty mapping.
func ParseMap(config map[string]any) (*yaml.Node, error) {
	text, err := json.Marshal(config)
	if err != nil {
		return nil, err
	}
	document, err := Parse(text)
	if err != nil {
		return nil, err
	}
	if document == nil {
		return &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}, nil
	}
	return document, nil
}

// copyNodeForWriting returns a copy of a node that yaml.Marshal writes without a
// mistake. The aliases and the merge keys are replaced by what they name.
func copyNodeForWriting(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return copyNodeForWriting(node.Alias)
	}

	copiedNode := *node
	copiedNode.Anchor = ""
	copiedNode.Content = nil
	if copiedNode.Tag == "!!null" {
		// yaml.Marshal writes the null of {a: } as '', which is a text.
		copiedNode.Value = "null"
	}
	// yaml.Marshal writes a block (| or >) that starts with a space or an empty
	// line with an indentation that it cannot read back. So every block becomes a
	// text in double quotes. A tag such as !reset is kept.
	isBlock := copiedNode.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0
	if isBlock {
		copiedNode.Style &^= yaml.LiteralStyle | yaml.FoldedStyle
		copiedNode.Style |= yaml.DoubleQuotedStyle
	}

	if node.Kind != yaml.MappingNode {
		for _, child := range node.Content {
			copiedNode.Content = append(copiedNode.Content, copyNodeForWriting(child))
		}
		return &copiedNode
	}

	var mergedMappings []*yaml.Node
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := copyNodeForWriting(node.Content[i])
		value := copyNodeForWriting(node.Content[i+1])
		if key.Tag != "!!merge" {
			copiedNode.Content = append(copiedNode.Content, key, value)
			continue
		}
		if value.Kind == yaml.SequenceNode {
			mergedMappings = append(mergedMappings, value.Content...)
		} else {
			mergedMappings = append(mergedMappings, value)
		}
	}
	// The keys of the mapping itself win over those that are merged into it, and
	// the first merged mapping wins over the next ones.
	for _, mergedMapping := range mergedMappings {
		for i := 0; i+1 < len(mergedMapping.Content); i += 2 {
			key := mergedMapping.Content[i]
			value := mergedMapping.Content[i+1]
			if FindValue(&copiedNode, key.Value) == nil {
				copiedNode.Content = append(copiedNode.Content, key, value)
			}
		}
	}
	return &copiedNode
}
