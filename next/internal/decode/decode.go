// Package decode puts a parsed document, YAML or JSON, into a Go type.
package decode

import (
	"bytes"
	"encoding/json"
)

// Strict puts a parsed document into value, by the JSON names of its fields. It
// refuses a field that value does not have.
func Strict(document any, value any) error {
	encodedDocument, err := json.Marshal(document)
	if err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(encodedDocument))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}
