package load_test

import (
	"strings"
	"testing"

	"github.com/sntns/nemo/next/internal/load"
	"github.com/sntns/nemo/next/pkg/records"
)

func TestCheckDependencyVersions(t *testing.T) {
	tests := []struct {
		name            string
		allowedVersions string
		// loadedVersion is that of the bundle read for this command.
		loadedVersion    string
		installedVersion string
		expectedError    string
	}{
		{
			name:            "any version",
			allowedVersions: `{"prereleases": true}`,
			loadedVersion:   "15.1.0",
		},
		{
			name:            "in a range",
			allowedVersions: `{"ranges": ["15.x", "16.x"]}`,
			loadedVersion:   "16.2.0",
		},
		{
			name:            "in no range",
			allowedVersions: `{"ranges": ["14.x", "15.x"]}`,
			loadedVersion:   "16.2.0",
			expectedError:   "api: dependency db (shop/database) cannot be provided by database: version 16.2.0 is not in the allowed ranges 14.x, 15.x",
		},
		{
			name:            "a prerelease",
			allowedVersions: `{"ranges": ["16.x"]}`,
			loadedVersion:   "16.2.0-rc.1",
			expectedError:   "version 16.2.0-rc.1 is a prerelease",
		},
		{
			name:            "an allowed prerelease",
			allowedVersions: `{"ranges": [">=16.0.0-0"], "prereleases": true}`,
			loadedVersion:   "16.2.0-rc.1",
		},
		{
			name:             "the loaded version wins over the installed one",
			allowedVersions:  `{"ranges": ["16.x"]}`,
			loadedVersion:    "16.2.0",
			installedVersion: "15.1.0",
		},
		{
			name:             "the installed version, for an installation that the command does not name",
			allowedVersions:  `{"ranges": ["16.x"]}`,
			installedVersion: "15.1.0",
			expectedError:    "version 15.1.0 is not in the allowed ranges 16.x",
		},
		{
			name:            "an external installation, which has no version",
			allowedVersions: `{"ranges": ["16.x"]}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			manifestBundles := load.ManifestBundles{
				Bundles: map[string]load.RenderedBundle{},
				Installations: map[string]load.Installation{
					"api": {
						Bundle:       newDependentBundle(t, `{"bundle": "shop/database", "version": `+tc.allowedVersions+`}`),
						Dependencies: map[string]string{"db": "database"},
					},
				},
			}
			if tc.loadedVersion != "" {
				manifestBundles.Bundles["database"] = load.RenderedBundle{
					Bundle: load.Bundle{Version: tc.loadedVersion},
				}
			}
			stackRecords := &records.StackRecords{Installations: map[string]*records.Installation{}}
			if tc.installedVersion != "" {
				stackRecords.Installations["database"] = &records.Installation{
					Bundle: records.BundleRef{Version: tc.installedVersion},
				}
			}

			problems := manifestBundles.CheckDependencyVersions(stackRecords)

			if tc.expectedError == "" {
				if len(problems) > 0 {
					t.Errorf("expected no error, got %v", problems)
				}
				return
			}
			if !strings.Contains(problems.Error(), tc.expectedError) {
				t.Errorf("expected the error %q, got %v", tc.expectedError, problems)
			}
		})
	}
}
