package inputs

import "fmt"

const redactedText = "[redacted]"

// Secret is a secret value. Only Bytes gives the value: printed or marshaled, it is
// redacted.
type Secret struct {
	value []byte
}

// NewSecret returns a secret with a copy of this value.
func NewSecret(value []byte) Secret {
	return Secret{value: append([]byte(nil), value...)}
}

// Bytes returns the value of the secret.
func (s Secret) Bytes() []byte {
	return s.value
}

func (Secret) String() string {
	return redactedText
}

func (Secret) GoString() string {
	return redactedText
}

// Format redacts every verb: without it, %x and %d print the bytes.
func (Secret) Format(state fmt.State, _ rune) {
	fmt.Fprint(state, redactedText)
}

func (Secret) MarshalJSON() ([]byte, error) {
	return []byte(`"` + redactedText + `"`), nil
}

func (Secret) MarshalText() ([]byte, error) {
	return []byte(redactedText), nil
}
