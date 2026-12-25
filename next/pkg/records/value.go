package records

import (
	"encoding/json"
	"unicode/utf8"
)

// Value is the value of a parameter or of an output. In JSON, it is a string.
// If it is not valid UTF-8, a JSON string would change it, so it is {"base64":
// "..."}.
type Value string

type base64Value struct {
	Base64 []byte `json:"base64"`
}

func (v Value) MarshalJSON() ([]byte, error) {
	if utf8.ValidString(string(v)) {
		return json.Marshal(string(v))
	}
	return json.Marshal(base64Value{Base64: []byte(v)})
}

func (v *Value) UnmarshalJSON(data []byte) error {
	if data[0] == '"' {
		return json.Unmarshal(data, (*string)(v))
	}
	var encodedValue base64Value
	if err := json.Unmarshal(data, &encodedValue); err != nil {
		return err
	}
	*v = Value(encodedValue.Base64)
	return nil
}
