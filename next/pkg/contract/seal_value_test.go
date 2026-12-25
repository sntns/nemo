package contract_test

import (
	"crypto/rand"
	"testing"

	"github.com/sntns/nemo/next/pkg/contract"
)

func newRunKey(t *testing.T) []byte {
	t.Helper()
	runKey := make([]byte, 32)
	if _, err := rand.Read(runKey); err != nil {
		t.Fatal(err)
	}
	return runKey
}

func TestOpenValue(t *testing.T) {
	key := newRunKey(t)
	sealedValue, err := contract.SealValue(key, []byte("secret"), []byte("database/url"))
	if err != nil {
		t.Fatal(err)
	}

	openedValue, err := contract.OpenValue(key, sealedValue, []byte("database/url"))

	if err != nil {
		t.Fatal(err)
	}
	if string(openedValue) != "secret" {
		t.Errorf("expected %q, got %q", "secret", openedValue)
	}
}

func TestOpenValueInvalid(t *testing.T) {
	key := newRunKey(t)
	sealedValue, err := contract.SealValue(key, []byte("secret"), []byte("database/url"))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name           string
		key            []byte
		sealedValue    string
		associatedData []byte
	}{
		{name: "another key", key: newRunKey(t), sealedValue: sealedValue, associatedData: []byte("database/url")},
		{name: "other associated data", key: key, sealedValue: sealedValue, associatedData: []byte("api/url")},
		{name: "not base64", key: key, sealedValue: "%%"},
		{name: "shorter than its nonce", key: key, sealedValue: "AAAA"},
		{name: "key of the wrong size", key: key[:7], sealedValue: sealedValue, associatedData: []byte("database/url")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			openedValue, err := contract.OpenValue(tc.key, tc.sealedValue, tc.associatedData)
			if err == nil {
				t.Errorf("expected an error, got %q", openedValue)
			}
		})
	}
}

// A later nemo opens what this one sealed: the format does not change.
func TestOpenValueOfAnEarlierNemo(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	const sealed = "yfPdEayFHxO7DdYF08U6nUltLa7tR5tj3aWNOBOSpE1teHs="

	openedValue, err := contract.OpenValue(key, sealed, []byte("database/url"))

	if err != nil {
		t.Fatal(err)
	}
	if string(openedValue) != "hunter2" {
		t.Errorf("expected %q, got %q", "hunter2", openedValue)
	}
}
