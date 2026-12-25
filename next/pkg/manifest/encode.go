package manifest

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// Encode returns the manifest in YAML. The result means the same in any folder:
// its paths are absolute, and it has the text of the overrides and not their
// files.
func (m *Manifest) Encode() ([]byte, error) {
	encodedManifest := *m
	encodedManifest.SchemaVersion = SchemaVersion
	encodedManifest.Records = m.RecordsLocation()
	return encodedManifest.marshalYAML()
}

// marshalYAML returns the manifest in YAML. It goes through JSON, because the
// types of the manifest only have MarshalJSON.
func (m *Manifest) marshalYAML() ([]byte, error) {
	data, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return yaml.Marshal(setYAMLStyles(document))
}

// setYAMLStyles replaces the numbers and the texts that yaml.Marshal would write
// wrong with a node that has the right style.
func setYAMLStyles(value any) any {
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			value[key] = setYAMLStyles(child)
		}

	case []any:
		for index, child := range value {
			value[index] = setYAMLStyles(child)
		}

	case json.Number:
		// Without a style, the number is written as it is: 1.10, and not 1.1.
		return &yaml.Node{
			Kind:  yaml.ScalarNode,
			Value: value.String(),
		}

	case string:
		// yaml writes a text of several lines as a block. If the text starts with
		// a space or an empty line, it writes an indentation that it cannot read
		// back.
		isBlock := strings.Contains(value, "\n")
		startsWithSpace := strings.IndexFunc(value, unicode.IsSpace) == 0
		if isBlock && startsWithSpace {
			return &yaml.Node{
				Kind:  yaml.ScalarNode,
				Tag:   "!!str",
				Style: yaml.DoubleQuotedStyle,
				Value: value,
			}
		}
	}
	return value
}
