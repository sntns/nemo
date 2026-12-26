package inputs_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/inputs"
)

func TestSecretIsRedacted(t *testing.T) {
	const value = "hunter2"
	secret := inputs.NewSecret([]byte(value))

	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		printedSecret := fmt.Sprintf(verb, secret)
		if strings.Contains(printedSecret, value) || strings.Contains(printedSecret, fmt.Sprintf("%x", value)) {
			t.Errorf("%s: expected no secret, got %s", verb, printedSecret)
		}
	}
	secretsJSON, err := json.Marshal(map[string]inputs.Secret{"password": secret})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(secretsJSON), value) {
		t.Errorf("expected no secret in the JSON, got %s", secretsJSON)
	}
}
