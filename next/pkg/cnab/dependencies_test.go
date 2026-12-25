package cnab_test

import (
	"slices"
	"testing"

	"github.com/sntns/nemo/next/pkg/cnab"
)

func TestListBySequence(t *testing.T) {
	requiredBundles := map[string]cnab.Dependency{
		"storage": {Bundle: "somecloud/blob-storage"},
		"mysql":   {Bundle: "somecloud/mysql"},
	}
	tests := []struct {
		name          string
		sequence      []string
		expectedNames []string
	}{
		{
			name:          "sequence",
			sequence:      []string{"storage", "mysql"},
			expectedNames: []string{"storage", "mysql"},
		},
		{
			name:          "no sequence",
			expectedNames: []string{"mysql", "storage"},
		},
		{
			name:          "sequence that lacks a dependency",
			sequence:      []string{"storage"},
			expectedNames: []string{"mysql", "storage"},
		},
		{
			name:          "sequence with an unknown dependency",
			sequence:      []string{"storage", "cache"},
			expectedNames: []string{"mysql", "storage"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dependencies := cnab.Dependencies{
				Sequence: tc.sequence,
				Requires: requiredBundles,
			}

			var names []string
			for _, dependency := range dependencies.ListBySequence() {
				names = append(names, dependency.Name)
				if dependency.Bundle != requiredBundles[dependency.Name].Bundle {
					t.Errorf("%s: expected the bundle %s, got %s", dependency.Name, requiredBundles[dependency.Name].Bundle, dependency.Bundle)
				}
			}
			if !slices.Equal(names, tc.expectedNames) {
				t.Errorf("expected %v, got %v", tc.expectedNames, names)
			}
		})
	}
}

func TestDependencyCheckVersion(t *testing.T) {
	tests := []struct {
		name              string
		dependencyVersion *cnab.DependencyVersion
		version           string
		expectedError     string
	}{
		{
			name:    "any version",
			version: "not a version",
		},
		{
			name:              "no range",
			dependencyVersion: &cnab.DependencyVersion{AllowPrereleases: true},
			version:           "1.0.0",
		},
		{
			name:              "in the second range",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"5.7.x", "8 - 9"}},
			version:           "8.1.0",
		},
		{
			name:              "tag",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"5.7.x"}},
			version:           "v5.7.1",
		},
		{
			name:              "tag with build metadata",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"5.7.x"}},
			version:           "v5.7.1_build4",
		},
		{
			name:              "in no range",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"5.7.x", "8 - 9"}},
			version:           "6.0.0",
			expectedError:     "version 6.0.0 is not in the allowed ranges 5.7.x, 8 - 9",
		},
		{
			name:              "prerelease that is not accepted",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{">=5.7.0-0"}},
			version:           "5.8.0-beta1",
			expectedError:     "version 5.8.0-beta1 is a prerelease, which the dependency does not allow",
		},
		{
			name: "prerelease that is accepted",
			dependencyVersion: &cnab.DependencyVersion{
				Ranges:           []string{">=5.7.0-0"},
				AllowPrereleases: true,
			},
			version: "5.8.0-beta1",
		},
		{
			name:              "not a version",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"5.7.x"}},
			version:           "latest",
			expectedError:     "version latest is not a semantic version",
		},
		{
			name:              "not a range",
			dependencyVersion: &cnab.DependencyVersion{Ranges: []string{"recent"}},
			version:           "5.7.1",
			expectedError:     "ranges recent: ",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dependency := cnab.Dependency{
				Bundle:  "somecloud/mysql",
				Version: tc.dependencyVersion,
			}

			err := dependency.CheckVersion(tc.version)
			if tc.expectedError != "" {
				checkErrorContains(t, err, tc.expectedError)
				return
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
}
