package builtins_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/sntns/nemo/next/pkg/builtins"
	"github.com/sntns/nemo/next/pkg/errdefs"
	"github.com/sntns/nemo/next/pkg/event"
	"github.com/sntns/nemo/next/pkg/plugin"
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
