package cnab_test

import (
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/bundle"
	"github.com/cnabio/cnab-go/bundle/definition"

	"github.com/sntns/nemo/next/pkg/cnab"
)

// newMinimalBundle returns the smallest valid bundle that requires Docker.
func newMinimalBundle() bundle.Bundle {
	return bundle.Bundle{
		SchemaVersion: "1.2.0",
		Name:          "web",
		Version:       "1.0.0",
		InvocationImages: []bundle.InvocationImage{
			{BaseImage: bundle.BaseImage{ImageType: "docker", Image: "gill:dev"}},
		},
		RequiredExtensions: []string{"io.cnab.docker"},
		Custom:             map[string]any{"io.cnab.docker": map[string]any{}},
	}
}

// newParameterBundle returns a bundle with one parameter, domain, that has this
// definition.
func newParameterBundle(schema *definition.Schema) bundle.Bundle {
	cnabBundle := newMinimalBundle()
	cnabBundle.Definitions = definition.Definitions{"domain": schema}
	cnabBundle.Parameters = map[string]bundle.Parameter{
		"domain": {
			Definition:  "domain",
			Destination: &bundle.Location{EnvironmentVariable: "DOMAIN"},
		},
	}
	return cnabBundle
}

// newOutputSource returns the content of io.cnab.parameter-sources for a parameter
// that is read from the output of the same name.
func newOutputSource(parameterName string) map[string]any {
	return map[string]any{
		parameterName: map[string]any{
			"priority": []any{"output"},
			"sources":  map[string]any{"output": map[string]any{"name": parameterName}},
		},
	}
}

func mustNewBundle(t *testing.T, cnabBundle bundle.Bundle) cnab.ExtendedBundle {
	t.Helper()
	extendedBundle, err := cnab.NewBundle(cnabBundle)
	if err != nil {
		t.Fatal(err)
	}
	return extendedBundle
}

func checkErrorContains(t *testing.T, err error, expectedText string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected the error %q, got none", expectedText)
	}
	if !strings.Contains(err.Error(), expectedText) {
		t.Errorf("expected the error %q, got %q", expectedText, err)
	}
}
