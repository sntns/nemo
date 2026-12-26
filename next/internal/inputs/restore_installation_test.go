package inputs_test

import (
	"maps"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/records"
)

// The values are those of the last install. The manifest gives the secrets, and what
// only the uninstall takes.
func TestRestoreInstallation(t *testing.T) {
	f := newFixture()
	f.stackRecords.Installations["api"].Inputs.Parameters = map[string]records.InputValue{
		"log-level": records.NewPlainInput("debug"),
		"size":      records.NewPlainInput("3"),
		"password":  {Version: "1"},
	}
	f.api.Parameters["keep-data"] = manifest.NewLiteralValue("yes")
	f.api.Parameters["region"] = manifest.NewLiteralValue("north")
	f.resolver.CallerInputs.Parameters = newLiteralValues(map[string]string{"size": "5"})

	installation, err := f.resolver.RestoreInstallation(f.stackRecords, "api", decodeBundle(t, apiBundleJSON))
	if err != nil {
		t.Fatal(err)
	}

	parameters := map[string]string{}
	for parameterName, value := range installation.ManifestInstallation.Parameters {
		parameters[parameterName] = value.Literal
	}
	expectedParameters := map[string]string{
		"log-level":   "debug",
		"size":        "5",
		"password":    "hunter2",
		"keep-data":   "yes",
		"certificate": "PEM",
	}
	if !maps.Equal(parameters, expectedParameters) {
		t.Errorf("expected the parameters %v, got %v", expectedParameters, parameters)
	}
}
