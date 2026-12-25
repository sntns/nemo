package manifest

import (
	"encoding/json"
	"fmt"

	"github.com/cnabio/cnab-go/valuesource"
)

// Source tells where to read a value, as in a credential set of CNAB: {env:
// TOKEN}. The key is env, path, command or value, or another one that the
// secrets.Store of the engine supports.
type Source = valuesource.Source

// Credential is a credential: its name in the bundles, and its source.
type Credential struct {
	Name   string `json:"name"`
	Source Source `json:"source,omitempty"`
	// Version has the same meaning as in Value.
	Version string `json:"-"`
}

// Value is the value of a parameter. It is a text, or a source to read on the
// machine that nemo runs on.
type Value struct {
	Literal string
	Source  *Source
	// Version identifies the version of a secret, so that a plan can see a
	// change without the value. It comes from value_wo_version of Terraform. A
	// manifest has no version.
	Version string
}

// NewLiteralValue returns a value that is a text.
func NewLiteralValue(text string) Value {
	return Value{Literal: text}
}

// NewSourceValue returns a value to read from a source, for example
// NewSourceValue("env", "TOKEN").
func NewSourceValue(key, value string) Value {
	return Value{
		Source: &Source{
			Key:   key,
			Value: value,
		},
	}
}

// MarshalJSON writes a text, or a source as {env: TOKEN}.
func (v Value) MarshalJSON() ([]byte, error) {
	if v.Source != nil {
		return json.Marshal(v.Source)
	}
	return json.Marshal(v.Literal)
}

// UnmarshalJSON reads a text or a source. A number or a boolean becomes the
// text as it is written.
func (v *Value) UnmarshalJSON(data []byte) error {
	*v = Value{}
	var document any
	if err := json.Unmarshal(data, &document); err != nil {
		return err
	}
	switch document := document.(type) {
	case string:
		v.Literal = document
		return nil
	case float64, bool:
		v.Literal = string(data)
		return nil
	case nil, map[string]any:
		var source Source
		if err := source.UnmarshalJSON(data); err != nil {
			return err
		}
		v.Source = &source
		return nil
	default:
		return fmt.Errorf("expected a string, a number, a boolean or a source")
	}
}
