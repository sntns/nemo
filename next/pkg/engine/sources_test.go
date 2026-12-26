package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cnabio/cnab-go/secrets"
	"github.com/cnabio/cnab-go/valuesource"

	"github.com/sntns/nemo/next/pkg/driver"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/manifest"
	"github.com/sntns/nemo/next/pkg/orchestrator"
	"github.com/sntns/nemo/next/pkg/plugin"
	"github.com/sntns/nemo/next/pkg/records/memory"
	"github.com/sntns/nemo/next/pkg/source"
)

// vaultStore is the store of a program that uses the engine: it adds the source
// {vault: PATH} to those of nemo.
type vaultStore struct {
	secrets.Store
	secrets map[string]string
}

func (s vaultStore) Resolve(sourceKey, sourceValue string) (string, error) {
	if sourceKey != "vault" {
		return s.Store.Resolve(sourceKey, sourceValue)
	}
	secret, exists := s.secrets[sourceValue]
	if !exists {
		return "", errdefs.Errorf(errdefs.ErrNotFound, "vault: nothing at %s", sourceValue)
	}
	return secret, nil
}

// newManifestWithLogLevel returns shopManifest with the log level of api read from a
// source.
func newManifestWithLogLevel(source string) string {
	return strings.Replace(shopManifest, "log-level: info", "log-level: "+source, 1)
}

func TestUpParameterSources(t *testing.T) {
	t.Setenv("SHOP_LEVEL", "warn")
	tests := []struct {
		name            string
		source          string
		expectedLevel   string
		expectedMessage string
	}{
		{
			name:          "source of the program",
			source:        "{vault: shop/level}",
			expectedLevel: "debug",
		},
		{
			name:          "source of nemo",
			source:        "{env: SHOP_LEVEL}",
			expectedLevel: "warn",
		},
		{
			name:            "source of the program without a value",
			source:          "{vault: shop/other}",
			expectedMessage: "api: parameter log-level: vault: nothing at shop/other",
		},
		{
			name:            "source of nemo without a value",
			source:          "{env: SHOP_LEVLE}",
			expectedMessage: "api: parameter log-level: environment variable SHOP_LEVLE is not set",
		},
		{
			name:            "unknown source",
			source:          "{keychain: shop}",
			expectedMessage: "api: parameter log-level: invalid value source: keychain",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			world.engine.plugins.ValueStore = vaultStore{
				Store:   &source.HostStore{},
				secrets: map[string]string{"shop/level": "debug"},
			}
			installerLevel := ""
			world.driver.RegisterProgram("registry.example.com/shop/api:1.4.0-installer", func(_ context.Context, operation driver.Operation, _ event.Sink) driver.Exit {
				installerLevel = operation.Environment["LOG_LEVEL"]
				return driver.Exit{}
			})
			shop := Stack{
				Manifest:       decodeManifest(t, newManifestWithLogLevel(tc.source)),
				RecordsBackend: memory.New(nil),
			}

			_, err := world.engine.Up(t.Context(), shop, UpOptions{})
			if installerLevel != tc.expectedLevel {
				t.Errorf("expected the installer to get the level %q, got %q", tc.expectedLevel, installerLevel)
			}
			if tc.expectedMessage == "" {
				if err != nil {
					t.Errorf("expected the up to succeed, got %v", err)
				}
				return
			}
			if !errors.Is(err, errdefs.ErrInvalid) {
				t.Fatalf("expected ErrInvalid, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.expectedMessage) {
				t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
			}
		})
	}
}

func TestNewWithoutSources(t *testing.T) {
	plugins := newFakeWorld(t).engine.plugins
	plugins.ValueStore = nil
	_, err := New(WithPlugins(plugins))
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Errorf("expected ErrInvalid, got %v", err)
	}
}

// A plugin reads its sources through the engine, which may refuse some kinds.
func TestUpDriverSourceThatEngineRefuses(t *testing.T) {
	world := newFakeWorld(t)
	world.engine.plugins.ValueStore = newConstantSources("info")
	world.engine.plugins.Drivers = driver.Factories{
		"docker": func(config plugin.Config) (driver.Driver, error) {
			_, err := config.ValueStore.Resolve("command", "echo ran")
			return world.driver, err
		},
	}
	shop := Stack{
		Manifest:       decodeManifest(t, shopManifest),
		RecordsBackend: memory.New(nil),
	}

	_, err := world.engine.Up(t.Context(), shop, UpOptions{})
	if !errors.Is(err, errdefs.ErrInvalid) {
		t.Fatalf("expected ErrInvalid, got %v", err)
	}
	if !strings.Contains(err.Error(), "this version of nemo only supports env") {
		t.Errorf("expected the error of the store, got %v", err)
	}
}

// The settings of an orchestrator reach it with their sources as they are written. Only
// a relative path changes: it is made absolute.
func TestUpOrchestratorSettingsSources(t *testing.T) {
	manifestFolder := t.TempDir()
	kubeconfigFile := filepath.Join(manifestFolder, "kube.yaml")
	err := os.WriteFile(kubeconfigFile, []byte("from the file"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name               string
		source             string
		expectedSettings   string
		expectedKubeconfig string
		expectedMessage    string
	}{
		{
			name:               "source of the program",
			source:             "{vault: secret/kube}",
			expectedSettings:   `{"kubeconfig":{"vault":"secret/kube"}}`,
			expectedKubeconfig: "from the vault",
		},
		{
			name:               "relative path",
			source:             "{path: ./kube.yaml}",
			expectedSettings:   `{"kubeconfig":{"path":"` + kubeconfigFile + `"}}`,
			expectedKubeconfig: "from the file",
		},
		{
			name:            "unknown source",
			source:          "{keychain: shop}",
			expectedMessage: "invalid value source: keychain",
		},
	}
	for _, tc := range tests {
		// A manifest that nemo stores is decoded in another folder than its own.
		writtenManifest, err := manifest.Decode([]byte(strings.Replace(shopManifest, "  orchestrator: swarm\n", `
  orchestrator: swarm
  swarm:
    kubeconfig: `+tc.source+"\n", 1)), manifestFolder)
		if err != nil {
			t.Fatal(err)
		}
		encodedManifest, err := writtenManifest.Encode()
		if err != nil {
			t.Fatal(err)
		}
		storedManifest, err := manifest.Decode(encodedManifest, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}

		manifests := map[string]*manifest.Manifest{
			"written manifest": writtenManifest,
			"stored manifest":  storedManifest,
		}
		for manifestName, shopManifest := range manifests {
			t.Run(tc.name+"/"+manifestName, func(t *testing.T) {
				world := newFakeWorld(t)
				world.engine.plugins.ValueStore = vaultStore{
					Store:   &source.HostStore{},
					secrets: map[string]string{"secret/kube": "from the vault"},
				}
				settingsJSON := ""
				kubeconfig := ""
				world.engine.plugins.Orchestrators["swarm"] = func(config plugin.Config) (orchestrator.Orchestrator, error) {
					settingsJSON = string(config.Settings.JSON)
					var settings struct {
						Kubeconfig valuesource.Source `json:"kubeconfig"`
					}
					err := config.Settings.Decode(&settings)
					if err != nil {
						return nil, err
					}
					kubeconfig, err = config.ValueStore.Resolve(settings.Kubeconfig.Key, settings.Kubeconfig.Value)
					if err != nil {
						return nil, err
					}
					return world.target.Open(config)
				}
				shop := Stack{
					Manifest:       shopManifest,
					RecordsBackend: memory.New(nil),
				}

				_, err := world.engine.Up(t.Context(), shop, UpOptions{})
				if tc.expectedMessage != "" {
					if err == nil || !strings.Contains(err.Error(), tc.expectedMessage) {
						t.Errorf("expected the message %q, got %v", tc.expectedMessage, err)
					}
					return
				}
				if err != nil {
					t.Errorf("expected the up to succeed, got %v", err)
				}
				if settingsJSON != tc.expectedSettings {
					t.Errorf("expected the settings %s, got %s", tc.expectedSettings, settingsJSON)
				}
				if kubeconfig != tc.expectedKubeconfig {
					t.Errorf("expected the kubeconfig %q, got %q", tc.expectedKubeconfig, kubeconfig)
				}
			})
		}
	}
}

// Without the refusal, the target would be reached without TLS.
func TestEmptyTLSSource(t *testing.T) {
	manifestFolder := t.TempDir()
	err := os.WriteFile(filepath.Join(manifestFolder, "key.pem"), []byte("\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHOP_CA", "")
	t.Setenv("SHOP_CERT", "PEM")
	tests := []struct {
		name            string
		tls             string
		expectedMessage string
	}{
		{
			name:            "empty variable",
			tls:             "{ca: {env: SHOP_CA}}",
			expectedMessage: "target.tls.ca: value is empty",
		},
		{
			name:            "empty file",
			tls:             "{cert: {env: SHOP_CERT}, key: {path: ./key.pem}}",
			expectedMessage: "target.tls.key: value is empty",
		},
		{
			name:            "missing file",
			tls:             "{cert: {env: SHOP_CERT}, key: {path: ./none.pem}}",
			expectedMessage: "target.tls.key: ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			world := newFakeWorld(t)
			isTargetOpened := false
			world.engine.plugins.Orchestrators = orchestrator.Factories{
				"swarm": func(config plugin.Config) (orchestrator.Orchestrator, error) {
					isTargetOpened = true
					return world.target.Open(config)
				},
			}
			manifestWithTLS, err := manifest.Decode([]byte(strings.Replace(shopManifest, "  orchestrator: swarm\n", `
  orchestrator: swarm
  host: tcp://vm1:2376
  tls: `+tc.tls+"\n", 1)), manifestFolder)
			if err != nil {
				t.Fatal(err)
			}
			shop := Stack{Manifest: manifestWithTLS}

			_, upError := world.engine.Up(t.Context(), shop, UpOptions{})
			_, statusError := world.engine.GetStatus(t.Context(), shop, StatusOptions{})

			if !errors.Is(upError, errdefs.ErrInvalid) {
				t.Fatalf("Up: expected ErrInvalid, got %v", upError)
			}
			if !strings.HasPrefix(upError.Error(), tc.expectedMessage) {
				t.Errorf("Up: expected the message %q, got %v", tc.expectedMessage, upError)
			}
			if !errors.Is(statusError, errdefs.ErrInvalid) {
				t.Fatalf("GetStatus: expected ErrInvalid, got %v", statusError)
			}
			if !strings.HasPrefix(statusError.Error(), tc.expectedMessage) {
				t.Errorf("GetStatus: expected the message %q, got %v", tc.expectedMessage, statusError)
			}
			if isTargetOpened {
				t.Error("expected the target not to be opened")
			}
		})
	}
}
