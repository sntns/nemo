package builtins_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compose-spec/compose-go/v2/types"

	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/installer"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records"
)

// Every plugin says what is wrong with its settings before it reaches anything.
func TestPluginSettings(t *testing.T) {
	plugins := builtins.Plugins()
	openPlugins := map[string]func(config plugin.Config) error{}
	for name, openDriver := range plugins.Drivers {
		openPlugins["driver "+name] = func(config plugin.Config) error {
			_, err := openDriver(config)
			return err
		}
	}
	for name, openOrchestrator := range plugins.Orchestrators {
		openPlugins["orchestrator "+name] = func(config plugin.Config) error {
			_, err := openOrchestrator(config)
			return err
		}
	}

	for name, openPlugin := range openPlugins {
		t.Run(name+" without settings", func(t *testing.T) {
			err := openPlugin(plugin.Config{
				Settings: plugin.Settings{Place: "block"},
				Events:   event.Discard,
			})
			if err != nil && !strings.HasSuffix(err.Error(), ": this setting is required") {
				t.Errorf("expected no error, or that a setting is missing, got %v", err)
			}
		})
		t.Run(name+" with an unknown setting", func(t *testing.T) {
			err := openPlugin(plugin.Config{
				Settings: plugin.Settings{
					Place: "block",
					JSON:  []byte(`{"nothing-of-it": 1}`),
				},
				Events: event.Discard,
			})
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected an invalid setting, got %v", err)
			}
			if !strings.Contains(err.Error(), "block.nothing-of-it: unknown key") {
				t.Errorf("expected the error to name the key, got %v", err)
			}
		})
	}
}

// nemo makes the checks of gill for each orchestrator that gill deploys on.
func TestProjectValidators(t *testing.T) {
	tests := map[string]struct {
		service       types.ServiceConfig
		expectedError string
	}{
		"compose": {
			service:       types.ServiceConfig{Name: "web", ContainerName: "mine", ContainerSpec: types.ContainerSpec{Image: "nginx"}},
			expectedError: "services.web.container_name: not supported",
		},
		"swarm": {
			service:       types.ServiceConfig{Name: "web", ContainerSpec: types.ContainerSpec{Image: "nginx", Privileged: true}},
			expectedError: "services.web.privileged: not supported by Swarm",
		},
	}
	validators := builtins.Plugins().ProjectValidators
	if len(validators) != len(tests) {
		t.Errorf("expected the checks of %d orchestrators, got %d", len(tests), len(validators))
	}
	for orchestratorName, tc := range tests {
		t.Run(orchestratorName, func(t *testing.T) {
			validateProject, ok := validators[orchestratorName]
			if !ok {
				t.Fatal("expected the checks of gill, got none")
			}
			err := validateProject(&installer.Project{
				Compose: &types.Project{
					Name:     "shop",
					Services: types.Services{"web": tc.service},
				},
			})
			if err == nil || !strings.Contains(err.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, err)
			}
		})
	}
}

// Opening a store connects to nothing.
func TestRecordsStores(t *testing.T) {
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "credentials"))
	t.Setenv("AWS_PROFILE", "")
	folder := t.TempDir()
	expectedDescriptions := map[string]string{
		folder: folder,
		"s3://example-state/nemo/shop?region=eu-west-3": "s3://example-state/nemo/shop",
	}
	for rawLocation, expectedDescription := range expectedDescriptions {
		location, err := records.ParseLocation(rawLocation)
		if err != nil {
			t.Fatal(err)
		}
		recordsStore, err := builtins.Plugins().Records.Open(location)
		if err != nil {
			t.Errorf("expected nemo to open %s, got %v", rawLocation, err)
			continue
		}
		if description := recordsStore.Describe(); !strings.Contains(description, expectedDescription) {
			t.Errorf("expected the store of %s, got %s", expectedDescription, description)
		}
	}
}
