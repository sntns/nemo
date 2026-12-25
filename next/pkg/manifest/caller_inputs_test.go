package manifest_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/manifest"
)

func newLevelParameters(level string) map[string]manifest.Value {
	return map[string]manifest.Value{
		"level": manifest.NewLiteralValue(level),
	}
}

func newTokenCredentials(token string) []manifest.Credential {
	return []manifest.Credential{{
		Name:   "token",
		Source: manifest.Source{Key: "value", Value: token},
	}}
}

// The closer to the command, the stronger. Each case has all the givers that
// are weaker than the one expected.
func TestMergeInstallationPrecedence(t *testing.T) {
	installationInputs := map[string]manifest.Inputs{
		"api": {
			Parameters:  newLevelParameters("caller"),
			Credentials: newTokenCredentials("caller"),
		},
	}
	allStacks := manifest.Inputs{
		Parameters:  newLevelParameters("all stacks"),
		Credentials: newTokenCredentials("all stacks"),
	}
	stackManifest := manifest.Manifest{
		Parameters:    newLevelParameters("stack"),
		Credentials:   newTokenCredentials("stack"),
		Installations: []manifest.Installation{{Name: "api"}, {Name: "web"}},
	}
	manifestWithInstallationInputs := manifest.Manifest{
		Parameters:  newLevelParameters("stack"),
		Credentials: newTokenCredentials("stack"),
		Installations: []manifest.Installation{
			{
				Name:        "api",
				Parameters:  newLevelParameters("installation"),
				Credentials: newTokenCredentials("installation"),
			},
			{Name: "web"},
		},
	}
	tests := []struct {
		name         string
		manifest     manifest.Manifest
		callerInputs manifest.CallerInputs
		expected     string
	}{
		{
			name:         "all stacks",
			manifest:     manifest.Manifest{Installations: []manifest.Installation{{Name: "api"}}},
			callerInputs: manifest.CallerInputs{AllStacks: allStacks},
			expected:     "all stacks",
		},
		{
			name:         "stack alone",
			manifest:     stackManifest,
			callerInputs: manifest.CallerInputs{},
			expected:     "stack",
		},
		{
			name:         "stack over all stacks",
			manifest:     stackManifest,
			callerInputs: manifest.CallerInputs{AllStacks: allStacks},
			expected:     "stack",
		},
		{
			name:         "caller over stack",
			manifest:     stackManifest,
			callerInputs: manifest.CallerInputs{Installations: installationInputs, AllStacks: allStacks},
			expected:     "caller",
		},
		{
			name:         "installation over caller",
			manifest:     manifestWithInstallationInputs,
			callerInputs: manifest.CallerInputs{Installations: installationInputs, AllStacks: allStacks},
			expected:     "installation",
		},
		{
			name:     "command over installation",
			manifest: manifestWithInstallationInputs,
			callerInputs: manifest.CallerInputs{
				Parameters:    newLevelParameters("command"),
				Credentials:   newTokenCredentials("command"),
				Installations: installationInputs,
				AllStacks:     allStacks,
			},
			expected: "command",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			installation := tc.callerInputs.MergeIntoInstallation(&tc.manifest, "api")

			if installation.Parameters["level"].Literal != tc.expected {
				t.Errorf("expected the parameter of %q, got %q", tc.expected, installation.Parameters["level"].Literal)
			}
			// The first credential of a name is the one that is used.
			if installation.Credentials[0].Source.Value != tc.expected {
				t.Errorf("expected the credential of %q, got %q", tc.expected, installation.Credentials[0].Source.Value)
			}
		})
	}
}

// What a caller gives is a secret, for the installation that it is given to.
func TestMergeInstallationSensitive(t *testing.T) {
	stackManifest := manifest.Manifest{
		Installations: []manifest.Installation{{Name: "api"}, {Name: "web"}},
	}

	t.Run("given to an installation", func(t *testing.T) {
		callerInputs := manifest.CallerInputs{
			Installations: map[string]manifest.Inputs{
				"api": {Parameters: newLevelParameters("caller")},
			},
		}
		apiInstallation := callerInputs.MergeIntoInstallation(&stackManifest, "api")
		webInstallation := callerInputs.MergeIntoInstallation(&stackManifest, "web")
		if !slices.Contains(apiInstallation.Sensitive, "level") {
			t.Errorf("expected level to be sensitive for api, got %v", apiInstallation.Sensitive)
		}
		if len(webInstallation.Sensitive) != 0 {
			t.Errorf("expected nothing sensitive for web, got %v", webInstallation.Sensitive)
		}
	})

	t.Run("given to all stacks", func(t *testing.T) {
		callerInputs := manifest.CallerInputs{
			AllStacks: manifest.Inputs{Parameters: newLevelParameters("all stacks")},
		}
		apiInstallation := callerInputs.MergeIntoInstallation(&stackManifest, "api")
		if !slices.Contains(apiInstallation.Sensitive, "level") {
			t.Errorf("expected level to be sensitive for api, got %v", apiInstallation.Sensitive)
		}
	})
}
