package records

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
)

// Inputs has the inputs of a run. The next plan upgrades the installation if
// its inputs are different from those of the last install or upgrade.
type Inputs struct {
	Parameters map[string]InputValue `json:"parameters,omitempty"`
	// Credentials have a version or a digest, never a value.
	Credentials map[string]InputValue `json:"credentials,omitempty"`
	// ObjectIDs has the networks and the volumes that the services were
	// attached to. The key is the node ID, such as network:shop_default, and
	// the value is the ID on the target. If an object has another ID now, it
	// was created again and the services are not attached to it any more.
	ObjectIDs map[string]string `json:"objectIds,omitempty"`
}

// InputValue is what the records have of an input. For an input that is not
// secret, it is the value. For a secret, it is the version that the caller
// gave, or a salted digest if there is no version.
type InputValue struct {
	Value   *Value `json:"value,omitempty"`
	Salt    string `json:"salt,omitempty"`
	Digest  string `json:"digest,omitempty"`
	Version string `json:"version,omitempty"`
}

// NewPlainInput returns the InputValue of an input that is not secret.
func NewPlainInput(value string) InputValue {
	recordedValue := Value(value)
	return InputValue{Value: &recordedValue}
}

// NewSensitiveInput returns the InputValue of a secret. The digest uses the
// salt of the previous input, so that the same secret has the same digest.
func NewSensitiveInput(value []byte, version string, previousInput InputValue) InputValue {
	if version != "" {
		return InputValue{Version: version}
	}
	salt := previousInput.Salt
	if salt == "" {
		salt = rand.Text()
	}
	saltedValue := append([]byte(salt), value...)
	digest := sha256.Sum256(saltedValue)
	return InputValue{
		Salt:   salt,
		Digest: "sha256:" + hex.EncodeToString(digest[:]),
	}
}

// Equal reports whether two recorded values are those of the same input.
func (v InputValue) Equal(other InputValue) bool {
	if v.Value != nil && other.Value != nil {
		return *v.Value == *other.Value
	}
	return v == other
}
