package cnab

import (
	"encoding/json"
	"fmt"

	"github.com/cnabio/cnab-go/bundle"
)

// Extension is an entry of the custom section of a bundle.json. T is the type
// of its content.
type Extension[T any] struct {
	// Key is the key of the entry.
	Key string
	// Shorthand is another name by which some bundles require the extension. See
	// https://github.com/cnabio/cnab-spec/issues/403.
	Shorthand string
	// Schema is the file of schemas/ that has the JSON schema of the content.
	Schema string
}

// Matches reports whether a name in requiredExtensions is that of the extension.
func (extension Extension[T]) Matches(requiredName string) bool {
	if requiredName == "" {
		return false
	}
	return requiredName == extension.Key || requiredName == extension.Shorthand
}

// RequiredBy reports whether the bundle has the extension in
// requiredExtensions.
func (extension Extension[T]) RequiredBy(cnabBundle bundle.Bundle) bool {
	for _, requiredName := range cnabBundle.RequiredExtensions {
		if extension.Matches(requiredName) {
			return true
		}
	}
	return false
}

// Write checks the content against its schema, and puts it in the bundle.
func (extension Extension[T]) Write(cnabBundle *bundle.Bundle, content T) error {
	contentJSON, err := json.Marshal(content)
	if err != nil {
		return fmt.Errorf("%s: %w", extension.Key, err)
	}
	if err := validateExtension(extension.Schema, contentJSON); err != nil {
		return fmt.Errorf("%s: %w", extension.Key, err)
	}

	if cnabBundle.Custom == nil {
		cnabBundle.Custom = map[string]any{}
	}
	cnabBundle.Custom[extension.Key] = json.RawMessage(contentJSON)
	return nil
}

// read returns the content of the extension in a bundle, after a check against
// its schema. It returns nil if the bundle does not have the extension.
func (extension Extension[T]) read(cnabBundle bundle.Bundle) (*T, error) {
	customEntry, ok := cnabBundle.Custom[extension.Key]
	if !ok {
		return nil, nil
	}

	contentJSON, err := json.Marshal(customEntry)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", extension.Key, err)
	}
	if string(contentJSON) == "null" {
		// Porter writes null for an extension without a configuration.
		contentJSON = []byte("{}")
	}
	if err := validateExtension(extension.Schema, contentJSON); err != nil {
		return nil, fmt.Errorf("%s: %w", extension.Key, err)
	}

	var content T
	if err := json.Unmarshal(contentJSON, &content); err != nil {
		return nil, fmt.Errorf("%s: %w", extension.Key, err)
	}
	return &content, nil
}
