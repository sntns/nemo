package planner_test

import (
	"testing"

	"github.com/sntns/nemo/next/internal/planner"
	"github.com/sntns/nemo/next/pkg/records"
)

// The records and the plans have this digest: another one would upgrade every
// installation.
func TestDigestParametersValue(t *testing.T) {
	parameters := map[string]records.InputValue{
		"region":   records.NewPlainInput("gra"),
		"password": {Version: "2"},
	}
	dependencySources := map[string]string{"db-url": "database"}

	digest := planner.DigestParameters(parameters, dependencySources)

	expectedDigest := "sha256:e1243a6242cd64cb4b2bd77094719dd3ad34dd0319af68b787658334e9fe69e6"
	if digest != expectedDigest {
		t.Errorf("expected %s, got %s", expectedDigest, digest)
	}
}

func TestDigestParametersChanges(t *testing.T) {
	newParameters := func(password records.InputValue) map[string]records.InputValue {
		return map[string]records.InputValue{
			"log-level": records.NewPlainInput("info"),
			"password":  password,
		}
	}
	dependencySources := map[string]string{"db-url": "database"}
	digest := planner.DigestParameters(newParameters(records.InputValue{Version: "1"}), dependencySources)

	changedDigests := map[string]string{
		"plain value":       planner.DigestParameters(newParameters(records.NewPlainInput("1")), dependencySources),
		"secret version":    planner.DigestParameters(newParameters(records.InputValue{Version: "2"}), dependencySources),
		"dependency source": planner.DigestParameters(newParameters(records.InputValue{Version: "1"}), nil),
	}
	for name, changedDigest := range changedDigests {
		if changedDigest == digest {
			t.Errorf("%s: expected another digest", name)
		}
	}
}

// A plan file must not tell when the value of a secret changes.
func TestDigestParametersHidesSecretDigest(t *testing.T) {
	firstDigest := planner.DigestParameters(map[string]records.InputValue{"password": newSecretInput("01")}, nil)
	secondDigest := planner.DigestParameters(map[string]records.InputValue{"password": newSecretInput("02")}, nil)

	if firstDigest != secondDigest {
		t.Errorf("expected the same digest, got %s and %s", firstDigest, secondDigest)
	}
}
