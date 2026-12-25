package manifest

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/sntns/nemo/next/internal/didyoumean"
	"github.com/sntns/nemo/next/pkg/errdefs"
)

const (
	emptyTLSMessage        = "set ca, or cert and key, or remove tls"
	invalidDeadlineMessage = "expected a duration such as 30m or 1h"
)

// documentChecker checks a document before it is decoded, and makes a string of
// each text that is decoded into one. It compares each node with the Go type that
// it is decoded into, by reflection, so a new field of a type needs no change
// here. Its errors tell where a mistake is and what to write, which those of the
// JSON decoder do not.
//
// The document has no alias and no merge key: see resolveAliases.
type documentChecker struct {
	diagnostics errdefs.Diagnostics
}

// documentPlace is the place of a node, for the errors. The place of the key
// version of installation api is "api: bundle.version".
type documentPlace struct {
	// installationName is empty for a node that is not in an installation, or
	// that is in an installation without a name.
	installationName string
	// keyPath has the keys that lead to the node, such as target.host. In an
	// installation, it starts at the installation. It is empty for the
	// installation itself, and for the root.
	keyPath string
}

// appendKey returns the place of a key of the mapping that is at this place.
func (p documentPlace) appendKey(key string) documentPlace {
	if p.keyPath != "" {
		key = p.keyPath + "." + key
	}
	return documentPlace{
		installationName: p.installationName,
		keyPath:          key,
	}
}

func (c *documentChecker) addError(place documentPlace, format string, args ...any) {
	subject := place.keyPath
	if place.installationName != "" {
		subject = place.installationName
	}
	if place.installationName != "" && place.keyPath != "" {
		subject = place.installationName + ": " + place.keyPath
	}
	c.diagnostics = append(c.diagnostics, errdefs.NewErrorDiagnostic(subject, errdefs.ErrInvalid, format, args...))
}

// checkNode checks the node at a place against the type that it is decoded into.
func (c *documentChecker) checkNode(place documentPlace, node *yaml.Node, expectedType reflect.Type) {
	if expectedType.Kind() == reflect.Pointer {
		expectedType = expectedType.Elem()
	}

	// An empty TLS or an empty Source is an error.
	if expectedType == reflect.TypeFor[TLS]() && len(node.Content) == 0 {
		c.addError(place, emptyTLSMessage)
		return
	}
	if expectedType == reflect.TypeFor[Source]() {
		c.checkSource(place, node)
		return
	}

	// For any other type, an empty value is the same as a missing key.
	if node.Tag == "!!null" {
		return
	}
	if expectedType == reflect.TypeFor[Value]() {
		c.checkValue(place, node)
		return
	}
	if expectedType == reflect.TypeFor[time.Duration]() {
		_, err := time.ParseDuration(node.Value)
		if node.Kind != yaml.ScalarNode || err != nil {
			c.addError(place, invalidDeadlineMessage)
		}
		return
	}

	switch expectedType.Kind() {
	case reflect.Struct:
		c.checkMapping(place, node, expectedType)

	case reflect.Map:
		if node.Kind != yaml.MappingNode {
			c.addError(place, "expected a mapping")
			return
		}
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			value := node.Content[i+1]
			c.checkNode(place.appendKey(key.Value), value, expectedType.Elem())
		}

	case reflect.Slice:
		if node.Kind != yaml.SequenceNode {
			c.addError(place, "expected a list")
			return
		}
		for index, item := range node.Content {
			c.checkNode(findItemPlace(place, index, item, expectedType.Elem()), item, expectedType.Elem())
		}

	case reflect.String:
		if node.Kind != yaml.ScalarNode {
			c.addError(place, "expected a string")
			return
		}
		keepWrittenText(node)

	case reflect.Int:
		// yaml also reads 0755 and 1_000 as numbers. JSON does not.
		if node.Tag != "!!int" || !json.Valid([]byte(node.Value)) {
			c.addError(place, "expected a whole number")
		}

	case reflect.Bool:
		if node.Tag != "!!bool" {
			c.addError(place, "expected true or false")
		}
	}
}

// checkMapping checks the keys of a mapping against the fields of a struct.
func (c *documentChecker) checkMapping(place documentPlace, node *yaml.Node, expectedType reflect.Type) {
	fieldTypes := map[string]reflect.Type{}
	for _, field := range reflect.VisibleFields(expectedType) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			fieldTypes[name] = field.Type
		}
	}
	// Target and Installer may also have the block of an orchestrator or of a
	// driver. This package does not know their names, so Validate checks these
	// keys.
	acceptsOtherKeys := expectedType == reflect.TypeFor[Target]() || expectedType == reflect.TypeFor[Installer]()

	fieldNames := slices.Sorted(maps.Keys(fieldTypes))
	if node.Kind != yaml.MappingNode {
		c.addError(place, "expected a mapping with these keys: %s", strings.Join(fieldNames, ", "))
		return
	}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		value := node.Content[i+1]

		// Decode checks the form {file: PATH}, and reads the file.
		if key.Value == "override" && value.Kind == yaml.MappingNode {
			continue
		}
		fieldType, ok := fieldTypes[key.Value]
		if ok {
			c.checkNode(place.appendKey(key.Value), value, fieldType)
			continue
		}
		if !acceptsOtherKeys {
			message := strings.TrimSpace("unknown key. " + didyoumean.FormatSuggestion(key.Value, fieldNames))
			c.addError(place.appendKey(key.Value), "%s", message)
		}
	}
}

// keepWrittenText makes a node a string, whatever YAML reads in its text. Without
// it, version: 1.40 would be the number 1.4.
func keepWrittenText(node *yaml.Node) {
	if node.Tag != "!!binary" {
		node.Tag = "!!str"
	}
}

// checkValue checks the value of a parameter.
func (c *documentChecker) checkValue(place documentPlace, node *yaml.Node) {
	switch node.Kind {
	case yaml.MappingNode:
		c.checkSource(place, node)
	case yaml.ScalarNode:
		keepWrittenText(node)
	default:
		c.addError(place, "expected a string, a number, a boolean or a source")
	}
}

// checkSource checks a source. Its messages do not show the content, which may
// be the secret itself.
func (c *documentChecker) checkSource(place documentPlace, node *yaml.Node) {
	if node.Kind != yaml.MappingNode {
		c.addError(place, "expected a source: {env: NAME}, {path: FILE}, {command: COMMAND} or {value: VALUE}")
		return
	}
	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		value := node.Content[i+1]
		if value.Kind != yaml.ScalarNode || value.Tag == "!!null" {
			c.addError(place.appendKey(key.Value), "expected a string")
			return
		}
		keepWrittenText(value)
	}
	// Each key is followed by its value in Content.
	if len(node.Content) > 2 {
		c.addError(place, "multiple key/value pairs specified for source but only one may be defined")
	}
}

// findItemPlace returns the place of an item of a list. It is credentials.token
// if the item has a name, and credentials[0] if not. The place of an
// installation is only its name.
func findItemPlace(place documentPlace, index int, item *yaml.Node, itemType reflect.Type) documentPlace {
	if item.Kind == yaml.MappingNode {
		for i := 0; i < len(item.Content); i += 2 {
			key := item.Content[i]
			value := item.Content[i+1]
			if key.Value != "name" || value.Value == "" {
				continue
			}
			if itemType == reflect.TypeFor[Installation]() {
				return documentPlace{installationName: value.Value}
			}
			return place.appendKey(value.Value)
		}
	}
	return documentPlace{
		installationName: place.installationName,
		keyPath:          fmt.Sprintf("%s[%d]", place.keyPath, index),
	}
}
