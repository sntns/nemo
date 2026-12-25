package plugin_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/cnabio/cnab-go/valuesource"

	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/plugin"
)

func TestDecodeSettings(t *testing.T) {
	type server struct {
		Address string `json:"address"`
	}
	type volume struct {
		Paths []string `json:"paths,omitempty"`
	}
	type nomadSettings struct {
		server
		Token   *valuesource.Source `json:"token,omitempty"`
		Retries int                 `json:"retries,omitempty"`
		Volumes []volume            `json:"volumes,omitempty"`
	}

	t.Run("a whole block", func(t *testing.T) {
		settings := plugin.Settings{JSON: json.RawMessage(`{"address": "a", "token": {"env": "NOMAD_TOKEN"}}`)}
		var decodedSettings nomadSettings
		if err := settings.Decode(&decodedSettings); err != nil {
			t.Fatal(err)
		}
		if decodedSettings.Address != "a" {
			t.Errorf("expected the address a, got %q", decodedSettings.Address)
		}
		if *decodedSettings.Token != (valuesource.Source{Key: "env", Value: "NOMAD_TOKEN"}) {
			t.Errorf("expected the source of the token, got %+v", decodedSettings.Token)
		}
	})

	t.Run("a zero and a false that are given", func(t *testing.T) {
		settings := plugin.Settings{JSON: json.RawMessage(`{"replicas": 0, "secure": false}`)}
		decodedSettings := struct {
			Replicas int    `json:"replicas"`
			Secure   bool   `json:"secure"`
			Cached   string `json:"-"`
		}{
			Replicas: 1,
			Secure:   true,
		}
		if err := settings.Decode(&decodedSettings); err != nil {
			t.Fatal(err)
		}
		if decodedSettings.Replicas != 0 || decodedSettings.Secure {
			t.Errorf("expected zero values, got %+v", decodedSettings)
		}
	})

	t.Run("no block, for a plugin that takes none", func(t *testing.T) {
		if err := (plugin.Settings{}).Decode(&struct{}{}); err != nil {
			t.Error(err)
		}
	})

	t.Run("a required key alone", func(t *testing.T) {
		settings := plugin.Settings{Place: "installer.nomad", JSON: json.RawMessage(`{"address": "a", "retries": 3}`)}
		if err := settings.Decode(&nomadSettings{}); err != nil {
			t.Error(err)
		}
	})

	// All that is wrong is said at once, each at its place.
	for name, test := range map[string]struct {
		block         string
		expectedError string
	}{
		"no block": {
			block:         ``,
			expectedError: "installer.nomad.address: this setting is required",
		},
		"a null block": {
			block:         `null`,
			expectedError: "installer.nomad.address: this setting is required",
		},
		"an empty address": {
			block:         `{"address": ""}`,
			expectedError: "installer.nomad.address: this setting is required",
		},
		"a token that is no source": {
			block:         `{"address": "a", "token": "s3cret"}`,
			expectedError: "installer.nomad.token: expected a source: {env: NAME}, {path: FILE}, {command: COMMAND} or {value: VALUE}",
		},
		"a wrong type and an unknown key": {
			block:         `{"address": 1, "adress": "a"}`,
			expectedError: "installer.nomad.address: expected a string\ninstaller.nomad.adress: unknown key",
		},
		"a list": {
			block:         `["a"]`,
			expectedError: "installer.nomad: expected a mapping",
		},
		"a text for a whole number": {
			block:         `{"address": "a", "retries": "3"}`,
			expectedError: "installer.nomad.retries: expected a whole number",
		},
		"a text for a list, inside a value": {
			block:         `{"address": "a", "volumes": [{"paths": "/data"}]}`,
			expectedError: "installer.nomad.volumes.paths: expected a list",
		},
		"an unknown key inside a value": {
			block:         `{"address": "a", "volumes": [{"path": "/data"}]}`,
			expectedError: "installer.nomad.volumes: unknown key path",
		},
	} {
		t.Run(name, func(t *testing.T) {
			settings := plugin.Settings{Place: "installer.nomad", JSON: json.RawMessage(test.block)}
			err := settings.Decode(&nomadSettings{})
			if !errors.Is(err, errdefs.ErrInvalid) || err.Error() != test.expectedError {
				t.Errorf("expected the error %q, got %v", test.expectedError, err)
			}
		})
	}
}

func TestOpenPlugin(t *testing.T) {
	factories := plugin.Factories[string]{
		"swarm": func(config plugin.Config) (string, error) {
			return "swarm of " + config.Stack, nil
		},
		"compose": func(plugin.Config) (string, error) {
			return "", errdefs.ErrInvalid
		},
	}

	t.Run("a known name", func(t *testing.T) {
		openedPlugin, err := factories.Open("orchestrator", "swarm", plugin.Config{Stack: "shop"})
		if err != nil {
			t.Fatal(err)
		}
		if openedPlugin != "swarm of shop" {
			t.Errorf("expected swarm of shop, got %q", openedPlugin)
		}
	})

	t.Run("an unknown name", func(t *testing.T) {
		_, err := factories.Open("orchestrator", "swam", plugin.Config{})
		if !errors.Is(err, errdefs.ErrUnsupported) || err.Error() != "unknown orchestrator swam: this version of nemo has compose, swarm" {
			t.Errorf("expected an error with the known names, got %v", err)
		}
	})

	t.Run("a plugin that refuses its configuration", func(t *testing.T) {
		_, err := factories.Open("orchestrator", "compose", plugin.Config{})
		if !errors.Is(err, errdefs.ErrInvalid) {
			t.Errorf("expected errdefs.ErrInvalid, got %v", err)
		}
	})
}
