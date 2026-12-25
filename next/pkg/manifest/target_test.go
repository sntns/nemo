package manifest_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func TestTargetSettings(t *testing.T) {
	const document = `{
  "schemaVersion": 1,
  "name": "shop",
  "target": {"orchestrator": "kubernetes", "kubernetes": {"context":"staging","namespace":"shop"}},
  "installations": [{
    "name": "api",
    "bundle": {"repository": "registry.example.com/shop/api", "version": "1.4.0"},
    "parameters": {"token": {"env": "API_TOKEN"}}
  }]
}`
	var stackManifest manifest.Manifest
	if err := json.Unmarshal([]byte(document), &stackManifest); err != nil {
		t.Fatal(err)
	}

	settings := string(stackManifest.Target.Settings["kubernetes"])
	if settings != `{"context":"staging","namespace":"shop"}` {
		t.Errorf("expected the block of kubernetes as it is written, got %s", settings)
	}
	token := stackManifest.Installations[0].Parameters["token"]
	expectedSource := manifest.Source{Key: "env", Value: "API_TOKEN"}
	if token.Source == nil || *token.Source != expectedSource {
		t.Errorf("expected the source %+v, got %+v", expectedSource, token)
	}
	if err := stackManifest.Validate(); err != nil {
		t.Errorf("expected a valid manifest, got %v", err)
	}
}

func TestTargetSettingsInvalid(t *testing.T) {
	tests := []struct {
		name     string
		target   string
		expected string
	}{
		{
			name:     "block of another orchestrator",
			target:   `{"orchestrator":"kubernetes","kubernetes":{"namespace":"shop"},"swarm":{}}`,
			expected: "target.swarm: unknown key",
		},
		{
			name:     "misspelt key",
			target:   `{"orchestrator":"swarm","hots":"tcp://x"}`,
			expected: "target.hots: unknown key",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stackManifest := manifest.Manifest{Name: "shop"}
			if err := json.Unmarshal([]byte(tc.target), &stackManifest.Target); err != nil {
				t.Fatal(err)
			}
			err := stackManifest.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.expected) {
				t.Errorf("expected %q in the error, got %v", tc.expected, err)
			}
		})
	}
}
